package service

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
)

// 订阅与同步（B4）。
//
// 语义边界，先说清楚免得后面被误解：
//   - 订阅是**云端的一行开关**，不是把内容推到本地。内容仍由插件按需拉取
//     （`GET /skills/packs/:id` → 本地 buildSkillPack → importSkillPack）。
//   - 同步**只回答"你订的包现在是什么版本、内容指纹变了没"**，不做推送、不存
//     本地版本。判断"要不要重新导入"由插件拿 fingerprint 与自己记的比。
//   - 订阅对象是包，不是单条目：包有版本，升级时比对包版本；单条目取舍由包装配决定。
//
// 为什么不在同步里塞包内容：907 条官方技能一次全量下发会让插件每次打开面板都
// 拉十几 MB。清单只有几十字节，够判断了；要内容再单独取那一份包。

// SkillSubscription 是"我订阅了哪个包"。
type SkillSubscription struct {
	ID       string
	UserID   int64
	PackSlug string
	// PackID 是订阅当时包的行 id，仅作参考（包重建会换 id，slug 不变）。
	PackID string
	// Version 是订阅时锁定的版本；空串表示跟随最新。
	Version   string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// SkillBundleCounts 是包内三类条目的数量（同步清单里给插件显示"这个包有什么"）。
type SkillBundleCounts struct {
	Skills    int
	Prompts   int
	Workflows int
}

// SkillSubscriptionState 是同步清单的一条：订阅记录 + 云端现状。
//
// Available=false 表示包已删除或对我不可见。记录**保留**而不是静默删掉：
// 用户得知道"我订的东西没了"，而不是发现它悄悄消失。
type SkillSubscriptionState struct {
	Subscription *SkillSubscription
	// Pack 为 nil 时 Available 必为 false。
	Pack *SkillPack
	// Fingerprint 是包内容的指纹（成员 type:slug:contentSha256 排序后 hash），
	// 覆盖的是**我实际能导入的条目**（已按可见性过滤），换团队或改可见性也会变。
	Fingerprint string
	Counts      SkillBundleCounts
	// Outdated 表示订阅时锁定的版本已不是云端当前版本；跟随最新时恒为 false。
	Outdated  bool
	Available bool
}

// SkillSyncResult 是一次同步的结果。
type SkillSyncResult struct {
	Items []*SkillSubscriptionState
	// Unavailable 是已不可见/已删除的订阅数（清单里仍有对应条目，只是没有内容）。
	Unavailable int
}

// SubscribeInput 是订阅 / 取消订阅的入参。
type SubscribeInput struct {
	PackSlug string `json:"packSlug"`
	Version  string `json:"version"`
	// Subscribed 省略时按 true 处理（POST 一次就是订阅）。
	Subscribed *bool `json:"subscribed"`
}

// Subscribe 订阅或取消订阅一个包。
//
// 幂等：同一用户对同一个包重复订阅不产生第二行，内容没变也不产生 UPDATE。
// 取消一个本来就没订阅的包返回成功（调用方重试不该报错）。
func (s *SkillLibraryService) Subscribe(ctx context.Context, viewer SkillViewer, in *SubscribeInput) (*SkillSubscriptionState, error) {
	if viewer.UserID <= 0 {
		return nil, ErrSkillForbidden("需要先登录 www.threevideo.com")
	}
	if in == nil {
		return nil, fmt.Errorf("缺少订阅参数")
	}
	slug := strings.TrimSpace(in.PackSlug)
	if err := domain.ValidateSkillSlug(slug); err != nil {
		return nil, err
	}
	version := strings.TrimSpace(in.Version)
	if version != "" {
		if err := domain.ValidateSkillVersion(version); err != nil {
			return nil, err
		}
	}
	if in.Subscribed != nil && !*in.Subscribed {
		if err := s.repo.DeleteSubscription(ctx, viewer.UserID, slug); err != nil {
			return nil, err
		}
		return &SkillSubscriptionState{
			Subscription: &SkillSubscription{UserID: viewer.UserID, PackSlug: slug},
		}, nil
	}

	// 解析包：指定版本就校验那一版存在且可见，否则取当前版本。
	var (
		pack *SkillPack
		err  error
	)
	if version != "" {
		pack, err = s.repo.GetPackBySlugVersion(ctx, slug, version)
	} else {
		pack, err = s.repo.LatestPackBySlug(ctx, slug)
	}
	if err != nil {
		return nil, err
	}
	// 订阅前必须能读：跨团队订阅别人的包一律 404，不给"订阅成功但内容为空"的错觉。
	if !viewer.CanRead(pack.Visibility, pack.TeamID, pack.AuthorUserID) {
		return nil, ErrSkillPackNotFound
	}

	existing, err := s.repo.GetSubscription(ctx, viewer.UserID, slug)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		count, err := s.repo.CountSubscriptions(ctx, viewer.UserID)
		if err != nil {
			return nil, err
		}
		if count >= domain.MaxSkillSubscriptions {
			return nil, fmt.Errorf("最多订阅 %d 个技能包，请先取消不用的", domain.MaxSkillSubscriptions)
		}
		created := &SkillSubscription{
			ID:       domain.NewSkillSubscriptionID(),
			UserID:   viewer.UserID,
			PackSlug: slug,
			PackID:   pack.ID,
			Version:  version,
		}
		if err := s.repo.CreateSubscription(ctx, created); err != nil {
			return nil, err
		}
		existing = created
	} else if existing.PackID != pack.ID || existing.Version != version {
		// 只有真正变了才 UPDATE：重复订阅同一版本不该刷新 updated_at，
		// 否则"同步清单是否变化"就失去了判断依据。
		if err := s.repo.UpdateSubscription(ctx, existing.ID, pack.ID, version); err != nil {
			return nil, err
		}
		existing.PackID = pack.ID
		existing.Version = version
	}

	bundle, err := s.bundleFor(ctx, viewer, pack)
	if err != nil {
		return nil, err
	}
	return &SkillSubscriptionState{
		Subscription: existing,
		Pack:         pack,
		Fingerprint:  bundleFingerprint(bundle),
		Counts: SkillBundleCounts{
			Skills: len(bundle.Skills), Prompts: len(bundle.Presets), Workflows: len(bundle.Workflows),
		},
		Available: true,
		Outdated:  existing.Version != "" && existing.Version != pack.Version,
	}, nil
}

// Unsubscribe 取消订阅（幂等：没订阅过也算成功）。
func (s *SkillLibraryService) Unsubscribe(ctx context.Context, viewer SkillViewer, packSlug string) error {
	if viewer.UserID <= 0 {
		return ErrSkillForbidden("需要先登录 www.threevideo.com")
	}
	slug := strings.TrimSpace(packSlug)
	if err := domain.ValidateSkillSlug(slug); err != nil {
		return err
	}
	return s.repo.DeleteSubscription(ctx, viewer.UserID, slug)
}

// Sync 返回我的订阅清单 + 云端当前版本与内容指纹。
//
// 不可见的订阅不报错、不下发内容，只在清单里留一条 available=false：
// 越权读要 404，但"我订的包现在看不到了"这件事本身是用户自己的数据，得告诉他。
func (s *SkillLibraryService) Sync(ctx context.Context, viewer SkillViewer) (*SkillSyncResult, error) {
	if viewer.UserID <= 0 {
		return nil, ErrSkillForbidden("需要先登录 www.threevideo.com")
	}
	subs, err := s.repo.ListSubscriptions(ctx, viewer.UserID)
	if err != nil {
		return nil, err
	}
	result := &SkillSyncResult{Items: make([]*SkillSubscriptionState, 0, len(subs))}
	for _, sub := range subs {
		pack, err := s.repo.LatestPackBySlug(ctx, sub.PackSlug)
		if err != nil {
			if errors.Is(err, ErrSkillPackNotFound) {
				result.Unavailable++
				result.Items = append(result.Items, &SkillSubscriptionState{Subscription: sub})
				continue
			}
			return nil, err
		}
		if !viewer.CanRead(pack.Visibility, pack.TeamID, pack.AuthorUserID) {
			result.Unavailable++
			result.Items = append(result.Items, &SkillSubscriptionState{Subscription: sub})
			continue
		}
		bundle, err := s.bundleFor(ctx, viewer, pack)
		if err != nil {
			return nil, err
		}
		result.Items = append(result.Items, &SkillSubscriptionState{
			Subscription: sub,
			Pack:         pack,
			Fingerprint:  bundleFingerprint(bundle),
			Counts: SkillBundleCounts{
				Skills: len(bundle.Skills), Prompts: len(bundle.Presets), Workflows: len(bundle.Workflows),
			},
			Outdated:  sub.Version != "" && sub.Version != pack.Version,
			Available: true,
		})
	}
	return result, nil
}

// bundleFingerprint 把包里"我实际能导入的条目"折成一个指纹。
//
// 覆盖 (类型, slug, 内容哈希) 并排序：顺序不影响指纹（包内顺序变了但内容没变时
// 不该让用户以为要更新），内容变一条就变。不含版本号——版本升了但内容没动，
// 重新导入没有意义。
func bundleFingerprint(bundle *SkillPackBundle) string {
	if bundle == nil {
		return ""
	}
	lines := make([]string, 0, len(bundle.Skills)+len(bundle.Presets)+len(bundle.Workflows))
	for _, entry := range bundle.Skills {
		lines = append(lines, "skill:"+entry.Slug+":"+entry.ContentSHA256)
	}
	for _, entry := range bundle.Presets {
		lines = append(lines, "preset:"+entry.Slug+":"+entry.ContentSHA256)
	}
	for _, entry := range bundle.Workflows {
		lines = append(lines, "workflow:"+entry.Slug+":"+entry.ContentSHA256)
	}
	sort.Strings(lines)
	return domain.SkillContentHash(lines...)
}
