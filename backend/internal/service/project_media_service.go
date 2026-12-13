package service

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
)

// P2-4 L3-A 云端成片库：项目的成片 / 封面 / 字幕。
//
// 与审片（ReviewService）的分工：
// - 审片是 90 天 TTL 的临时评审链接，链接即凭证，匿名可看；
// - 成片库是项目成员的长期资产，必须登录且是项目成员才能看。
// 两者共用同一份 S3 配置（ReviewBlobStore），但表、前缀、生命周期各自独立。

// ProjectMedia 是一行成片台账（字节在对象存储）。
type ProjectMedia struct {
	ID          string
	ProjectID   string
	Kind        string
	ObjectKey   string
	FileName    string
	Bytes       int64
	DurationMs  int64
	Width       int
	Height      int
	Revision    int64
	AccountName string
	CreatedAt   time.Time
}

// ProjectMediaView 是对外的条目：多一个现签下载地址。
type ProjectMediaView struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	FileName    string `json:"fileName"`
	Bytes       int64  `json:"bytes"`
	DurationMs  int64  `json:"durationMs"`
	Width       int    `json:"width"`
	Height      int    `json:"height"`
	Revision    int64  `json:"revision"`
	AccountName string `json:"accountName"`
	CreatedAt   string `json:"createdAt"`
	URL         string `json:"url,omitempty"`
}

// ProjectMediaUploadInput 是申请直传地址的请求体。
type ProjectMediaUploadInput struct {
	Kind       string
	FileName   string
	Bytes      int64
	DurationMs int64
	Width      int
	Height     int
	Revision   int64
}

// ProjectMediaUploadResult 是直传地址回包。
type ProjectMediaUploadResult struct {
	MediaID   string `json:"mediaId"`
	UploadURL string `json:"uploadUrl"`
	ExpiresAt string `json:"expiresAt"`
}

// ProjectMediaUsage 是账号级用量的只读视图（网页 /projects 顶部展示）。
// 口径与 checkAccountQuota 完全一致：按 userID（也就是 owner）汇总，不按上传者。
type ProjectMediaUsage struct {
	UsedBytes  int64 `json:"usedBytes"`
	LimitBytes int64 `json:"limitBytes"`
}

// ProjectMediaRepository 是成片台账的持久化边界。
type ProjectMediaRepository interface {
	Create(ctx context.Context, media *ProjectMedia) error
	Get(ctx context.Context, projectID, mediaID string) (*ProjectMedia, error)
	ListByProject(ctx context.Context, projectID string) ([]*ProjectMedia, error)
	// SetUploaded 回填真实字节数与上传者（bytes=0 的待确认态 → 已确认）。
	SetUploaded(ctx context.Context, projectID, mediaID string, bytes int64, accountName string) error
	Delete(ctx context.Context, projectID, mediaID string) error
	// PruneVideos 把项目内超出 keep 的最老成片行删掉，返回它们的 object_key 供对象清理。
	PruneVideos(ctx context.Context, projectID string, keep int) ([]string, error)
	// DeleteStalePending 清掉 before 之前仍 bytes=0 的待确认行，返回 object_key 供对象清理。
	DeleteStalePending(ctx context.Context, projectID string, before time.Time) ([]string, error)
	// SumBytesByOwner 汇总某账号（项目 owner）名下所有项目的成片占用字节，用于账号级配额。
	SumBytesByOwner(ctx context.Context, ownerUserID int64) (int64, error)
}

// ProjectMediaService 编排申请地址、确认上传、列表与删除。
//
// 复用 ProjectSyncRepository 只为取角色（成员判定与 L2 完全一致：
// 非成员一律按"不存在"处理，不泄露项目存在性），不重造一套权限模型。
type ProjectMediaService struct {
	repo       ProjectMediaRepository
	projects   ProjectSyncRepository
	users      ProjectSyncUserLookup
	blob       ReviewBlobStore
	putExpiry  time.Duration
	getExpiry  time.Duration
	maxBytes   int64
	videoKeep  int
	pendingTTL time.Duration
	// accountBytes 是账号级配额（owner 名下所有项目的成片总额）。与 videoKeep 同口径：
	// 常量化在 domain，service 留字段只为让用例注入小额度。
	accountBytes int64
	siteBaseURL  string

	// 成片按 created_at 排"最老"决定裁剪谁。Windows 时钟粒度可达毫秒级，
	// 连续上传很容易拿到相同时间戳；不在这里钉死单调递增，裁剪就会变成随机删。
	clockMu   sync.Mutex
	lastStamp time.Time
}

// NewProjectMediaService 构造。putExpiry 与审片一致（慢网传大文件要留足时间）。
func NewProjectMediaService(
	repo ProjectMediaRepository,
	projects ProjectSyncRepository,
	users ProjectSyncUserLookup,
	blob ReviewBlobStore,
	putExpiry, getExpiry time.Duration,
	maxBytes int64,
	videoKeep int,
	siteBaseURL string,
) *ProjectMediaService {
	if putExpiry <= 0 {
		putExpiry = 2 * time.Hour
	}
	if getExpiry <= 0 {
		getExpiry = 12 * time.Hour
	}
	if maxBytes <= 0 {
		maxBytes = domain.MaxProjectMediaBytes
	}
	if videoKeep <= 0 {
		videoKeep = domain.ProjectMediaVideoKeep
	}
	return &ProjectMediaService{
		repo:         repo,
		projects:     projects,
		users:        users,
		blob:         blob,
		putExpiry:    putExpiry,
		getExpiry:    getExpiry,
		maxBytes:     maxBytes,
		videoKeep:    videoKeep,
		pendingTTL:   domain.ProjectMediaPendingTTL,
		accountBytes: domain.MaxProjectMediaAccountBytes,
		siteBaseURL:  strings.TrimRight(siteBaseURL, "/"),
	}
}

// CreateUpload 校验 → 落一张待确认行 → 签直传地址。
//
// key 必须与行同时产生并落库：确认接口靠它 HEAD，漏写就会每次确认都 409
// （审片 Create 踩过同一个坑，注释见 review_service.go）。
func (s *ProjectMediaService) CreateUpload(ctx context.Context, userID int64, projectID string, in *ProjectMediaUploadInput) (*ProjectMediaUploadResult, error) {
	if _, err := s.requireRole(ctx, userID, projectID, false); err != nil {
		return nil, err
	}
	// 上传前也清一次：用户可能一直不看列表，只在传新片时回到这个页面。
	s.sweepStalePending(ctx, projectID)
	if in == nil {
		return nil, projectSyncFail(http.StatusUnprocessableEntity, "MISSING_FIELD", "请求体不能为空")
	}
	kind := strings.TrimSpace(in.Kind)
	if !domain.ValidProjectMediaKind(kind) {
		return nil, projectSyncFail(http.StatusUnprocessableEntity, "MISSING_FIELD", "kind 必须是 video / cover / subtitle")
	}
	if in.Bytes <= 0 {
		return nil, projectSyncFail(http.StatusUnprocessableEntity, "MISSING_FIELD", "bytes 必须大于 0")
	}
	if in.Bytes > s.maxBytes {
		return nil, projectSyncFail(http.StatusRequestEntityTooLarge, "MEDIA_TOO_LARGE",
			fmt.Sprintf("单个文件不能超过 %d MB；成片过大请先导出 720p 代理再上传", s.maxBytes/(1<<20)))
	}
	fileName := domain.SanitizeProjectMediaFileName(in.FileName)
	ext := domain.ProjectMediaExtFor(kind, fileName)
	if ext == "" {
		return nil, projectSyncFail(http.StatusUnprocessableEntity, "MEDIA_BAD_NAME",
			fmt.Sprintf("扩展名不支持，%s 只收 %s", kind, domain.ProjectMediaSupportedExts(kind)))
	}
	mediaID := domain.NewProjectMediaID()
	objectKey := domain.ProjectMediaObjectKey(projectID, mediaID, ext)
	if objectKey == "" {
		// 走到这里说明 projectID 里出现了非法字符（正常是 pj_<uuid>）：
		// 宁可拒绝，也不能让对象落到桶根或别的项目前缀下。
		return nil, projectSyncFail(http.StatusUnprocessableEntity, "MEDIA_BAD_NAME", "项目或成片 id 不合法")
	}
	// 账号级配额：单项目只限 5 个视频，但项目数不封顶、封面/字幕也不受 videoKeep 约束，
	// 不设总额度等于不设上限（一个账号可以把桶塞满）。
	if err := s.checkAccountQuota(ctx, userID, projectID, in.Bytes); err != nil {
		return nil, err
	}

	row := &ProjectMedia{
		ID:         mediaID,
		ProjectID:  projectID,
		Kind:       kind,
		ObjectKey:  objectKey,
		FileName:   fileName,
		Bytes:      0, // 待确认：HEAD 通过后回填
		DurationMs: mediaAtLeast64(in.DurationMs, 0),
		Width:      mediaAtLeast(in.Width, 0),
		Height:     mediaAtLeast(in.Height, 0),
		Revision:   mediaAtLeast64(in.Revision, 0),
		CreatedAt:  s.stamp(),
	}
	if err := s.repo.Create(ctx, row); err != nil {
		return nil, projectSyncInternal()
	}

	uploadURL, err := s.blob.PresignProxyUpload(ctx, objectKey, s.putExpiry)
	if err != nil {
		// 签不出来就把刚才那行收掉，不留一条永远确认不了的僵尸记录。
		_ = s.repo.Delete(ctx, projectID, mediaID)
		return nil, projectSyncFail(http.StatusServiceUnavailable, "MEDIA_STORAGE_UNAVAILABLE",
			"对象存储未配置或不可用，暂时无法上传成片")
	}
	return &ProjectMediaUploadResult{
		MediaID:   mediaID,
		UploadURL: uploadURL,
		ExpiresAt: time.Now().Add(s.putExpiry).UTC().Format(time.RFC3339),
	}, nil
}

// Confirm 客户端 PUT 完成后登记：HEAD 校验 → 回填字节 → 裁剪保留策略。
func (s *ProjectMediaService) Confirm(ctx context.Context, userID int64, projectID, mediaID string) (*ProjectMediaView, error) {
	if _, err := s.requireRole(ctx, userID, projectID, false); err != nil {
		return nil, err
	}
	row, err := s.repo.Get(ctx, projectID, mediaID)
	if err != nil {
		return nil, projectSyncInternal()
	}
	if row == nil {
		return nil, projectSyncFail(http.StatusNotFound, "NOT_FOUND", "成片记录不存在")
	}
	size, statErr := s.blob.StatObject(ctx, row.ObjectKey)
	if statErr != nil || size <= 0 {
		return nil, projectSyncFail(http.StatusConflict, "MEDIA_NOT_UPLOADED",
			"对象存储里还没有这个文件：请先完成直传再确认")
	}
	if size > s.maxBytes {
		// 客户端报的上限可能不实（自己改请求体）：以对象实际大小为准，超了删掉。
		_ = s.blob.Delete(ctx, row.ObjectKey)
		_ = s.repo.Delete(ctx, projectID, mediaID)
		return nil, projectSyncFail(http.StatusRequestEntityTooLarge, "MEDIA_TOO_LARGE",
			fmt.Sprintf("文件实际大小超过 %d MB，已丢弃", s.maxBytes/(1<<20)))
	}
	// 申请时按客户端自报字节预检过一次，这里按对象实际大小再判一次：自报可以撒谎，
	// 也可以是"刚好卡线 + 并发"，只有 HEAD 到的字节算数。超了就删对象删行。
	if err := s.checkAccountQuota(ctx, userID, projectID, size); err != nil {
		_ = s.blob.Delete(ctx, row.ObjectKey)
		_ = s.repo.Delete(ctx, projectID, mediaID)
		return nil, err
	}
	account := s.accountName(ctx, userID)
	if err := s.repo.SetUploaded(ctx, projectID, mediaID, size, account); err != nil {
		return nil, projectSyncInternal()
	}

	// 保留策略只在确认成功后裁：签了没传的行不算占用。
	if row.Kind == domain.ProjectMediaKindVideo {
		pruned, pruneErr := s.repo.PruneVideos(ctx, projectID, s.videoKeep)
		if pruneErr == nil {
			for _, key := range pruned {
				_ = s.blob.Delete(ctx, key)
			}
		}
	}

	view := mediaView(row, size, account)
	if url, signErr := s.blob.PresignProxyDownload(ctx, row.ObjectKey, s.getExpiry); signErr == nil {
		view.URL = url
	}
	return view, nil
}

// List 列出项目成片（新→旧），每个条目现签一次下载地址。
func (s *ProjectMediaService) List(ctx context.Context, userID int64, projectID string) ([]*ProjectMediaView, error) {
	if _, err := s.requireRole(ctx, userID, projectID, true); err != nil {
		return nil, err
	}
	// 读取时顺带清理超期未确认的残留（设计 §8 风险表的口径）：
	// 这类行 List 本来就跳过，不主动清就永远没人删，行与孤儿对象一起堆着。
	s.sweepStalePending(ctx, projectID)
	rows, err := s.repo.ListByProject(ctx, projectID)
	if err != nil {
		return nil, projectSyncInternal()
	}
	views := make([]*ProjectMediaView, 0, len(rows))
	for _, row := range rows {
		// bytes=0 是"签了地址没传完"的残留，不展示（否则列表里会出现 0 字节的幽灵条目）。
		if row.Bytes <= 0 {
			continue
		}
		view := mediaView(row, row.Bytes, row.AccountName)
		if url, signErr := s.blob.PresignProxyDownload(ctx, row.ObjectKey, s.getExpiry); signErr == nil {
			view.URL = url
		}
		views = append(views, view)
	}
	return views, nil
}

// Delete 删对象 + 删行。对象删失败也删行：留一行指向已不存在的对象更糟。
func (s *ProjectMediaService) Delete(ctx context.Context, userID int64, projectID, mediaID string) error {
	if _, err := s.requireRole(ctx, userID, projectID, false); err != nil {
		return err
	}
	row, err := s.repo.Get(ctx, projectID, mediaID)
	if err != nil {
		return projectSyncInternal()
	}
	if row == nil {
		return projectSyncFail(http.StatusNotFound, "NOT_FOUND", "成片记录不存在")
	}
	_ = s.blob.Delete(ctx, row.ObjectKey)
	if err := s.repo.Delete(ctx, projectID, mediaID); err != nil {
		return projectSyncInternal()
	}
	return nil
}

// checkAccountQuota 判断「再放 extra 字节」会不会越过项目 owner 的账号配额。
//
// 为什么按 owner 而不是上传者：存储成本与项目归属一致；而且 project_media 里只有
// account_name（展示名，可改、会撞名），没有 uploader_user_id——拿展示名当身份
// 会被改名直接绕过。代价是「编辑者往别人的项目里传」占的是 owner 的额度，
// 这正是想要的语义：一个项目能占多少空间由它主人承担。
//
// 已知取舍：不做「这次确认会裁掉最老成片」的预估冲抵。额度满时，即使项目已有
// 5 个视频（确认后 PruneVideos 会删最老那个），也会先被拒；用户删一部旧片即可继续。
// 要冲抵就得再加一次"最老成片字节"查询，并保证它与 PruneVideos 的规则永远同源，
// 收益只落在"刚好卡满"这一刻，不值。
func (s *ProjectMediaService) checkAccountQuota(ctx context.Context, userID int64, projectID string, extra int64) error {
	limit := s.accountBytes
	if limit <= 0 {
		return nil
	}
	project, err := s.projects.GetProject(ctx, projectID, userID)
	if err != nil {
		return projectSyncInternal()
	}
	if project == nil || project.Project == nil {
		return projectSyncFail(http.StatusNotFound, "NOT_FOUND", "项目不存在")
	}
	used, err := s.repo.SumBytesByOwner(ctx, project.Project.OwnerUserID)
	if err != nil {
		return projectSyncInternal()
	}
	if extra <= 0 || used+extra <= limit {
		return nil
	}
	return projectSyncFail(http.StatusRequestEntityTooLarge, "MEDIA_QUOTA_EXCEEDED",
		fmt.Sprintf("这个账号的云端成片已用 %.1f GB，上限 %.1f GB；先删掉旧成片，或导出 720p 代理再传",
			float64(used)/(1<<30), float64(limit)/(1<<30)))
}

// Usage 返回当前账号（作为 owner）名下所有项目的成片占用与上限。
//
// 这是只读展示，不触发残留清理——网页打开列表不该顺带改数据；清理仍只挂在
// List / CreateUpload 这两个「用户真的在管成片」的入口。汇总失败按内部错误
// 返回（与配额判定 fail closed 同口径），网页侧失败时只隐藏用量条，不影响项目列表。
func (s *ProjectMediaService) Usage(ctx context.Context, userID int64) (*ProjectMediaUsage, error) {
	used, err := s.repo.SumBytesByOwner(ctx, userID)
	if err != nil {
		return nil, projectSyncInternal()
	}
	return &ProjectMediaUsage{UsedBytes: used, LimitBytes: s.accountBytes}, nil
}

// sweepStalePending 清掉超期未确认的残留行，并顺手删掉它们可能残留的对象。
//
// 清理是卫生不是正确性：任何失败都吞掉，绝不让它把一次列表 / 上传变成错误
// （用户要的是"看到成片"，不是"清理成功"）。下次请求还会再试一次。
func (s *ProjectMediaService) sweepStalePending(ctx context.Context, projectID string) {
	ttl := s.pendingTTL
	if ttl <= 0 {
		ttl = domain.ProjectMediaPendingTTL
	}
	keys, err := s.repo.DeleteStalePending(ctx, projectID, time.Now().Add(-ttl))
	if err != nil {
		return
	}
	for _, key := range keys {
		if key == "" {
			continue
		}
		_ = s.blob.Delete(ctx, key)
	}
}

// requireRole 判定成员与角色。readonly=true 时 viewer 也可读；否则只放 owner/editor。
func (s *ProjectMediaService) requireRole(ctx context.Context, userID int64, projectID string, readonly bool) (string, error) {
	if !domain.ValidProjectMediaID(projectID) {
		return "", projectSyncFail(http.StatusNotFound, "NOT_FOUND", "项目不存在")
	}
	role, err := s.projects.GetRole(ctx, projectID, userID)
	if err != nil {
		return "", projectSyncInternal()
	}
	if role == "" {
		// 与 L2 一致：非成员一律 404，不泄露项目是否存在。
		return "", projectSyncFail(http.StatusNotFound, "NOT_FOUND", "项目不存在")
	}
	if readonly {
		return role, nil
	}
	if !domain.ProjectRoleCanSubmit(role) {
		return "", projectSyncFail(http.StatusForbidden, "FORBIDDEN_ROLE", "只读成员不能上传或删除成片")
	}
	return role, nil
}

func mediaView(row *ProjectMedia, bytes int64, accountName string) *ProjectMediaView {
	return &ProjectMediaView{
		ID:          row.ID,
		Kind:        row.Kind,
		FileName:    row.FileName,
		Bytes:       bytes,
		DurationMs:  row.DurationMs,
		Width:       row.Width,
		Height:      row.Height,
		Revision:    row.Revision,
		AccountName: accountName,
		CreatedAt:   row.CreatedAt.UTC().Format(time.RFC3339),
	}
}

// accountName 与 L2 提交者展示名同规则：先 username，空则 email，再退 user-<id>。
func (s *ProjectMediaService) accountName(ctx context.Context, userID int64) string {
	if s.users != nil {
		if user, err := s.users.GetByID(ctx, userID); err == nil && user != nil {
			if name := strings.TrimSpace(user.Username); name != "" {
				return name
			}
			if name := strings.TrimSpace(user.Email); name != "" {
				return name
			}
		}
	}
	return fmt.Sprintf("user-%d", userID)
}

// stamp 返回严格单调递增的时间戳（相同则 +1ms）。
func (s *ProjectMediaService) stamp() time.Time {
	s.clockMu.Lock()
	defer s.clockMu.Unlock()
	now := time.Now()
	if !now.After(s.lastStamp) {
		now = s.lastStamp.Add(time.Millisecond)
	}
	s.lastStamp = now
	return now
}

// SiteURL 是网页端项目页地址，供插件侧回显可点链接。
func (s *ProjectMediaService) SiteURL(projectID string) string {
	if s.siteBaseURL == "" {
		return ""
	}
	return s.siteBaseURL + "/projects/" + projectID
}

func mediaAtLeast(v, floor int) int {
	if v < floor {
		return floor
	}
	return v
}

func mediaAtLeast64(v, floor int64) int64 {
	if v < floor {
		return floor
	}
	return v
}
