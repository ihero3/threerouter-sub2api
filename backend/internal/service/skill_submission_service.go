package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
)

// 云端技能库投稿与审核（B5）。设计口径见 docs/实施方案-审片并入www与云端双库-2026-12-08.md §3.5。
//
// 状态机只有三条边，刻意不做工作流引擎：
//
//	submit  → pending（visibility=private，只有作者看得到）
//	review  → approved（visibility 翻成 team，条目跟着翻） / rejected（正文留着，仍是 private）
//	promote → 管理员把 approved 的团队包翻成 official（条目一起翻）
//
// 三条硬约束：
//  1. **待审包不进公开列表**：靠可见性（private）而不是靠列表接口记着过滤。任何忘记
//     过滤的新查询最多把"作者自己的投稿"多给作者看一次，不会把别人的私货漏出去。
//  2. **投稿条目做命名空间**：条目的唯一键是 (kind, slug, version)，不同用户的本地技能
//     id 撞车是常态，投稿时统一加 `sub-<包短id>-` 前缀，互不干扰。
//  3. **权限每次现查**：审核人是不是团队成员、什么角色，都在 service 里查一次；
//     不信任 handler 传进来的"我是成员"标记（那种标记迟早会被别的入口伪造）。

// 技能库错误（B5 追加）。handler 统一映射成 {error:{code,message}}。
var (
	// ErrSkillSubmissionNotPending 表示这个包不在待审状态（已审过 / 没投过稿）。
	ErrSkillSubmissionNotPending = errors.New("该投稿不在待审状态")
	// ErrSkillSubmissionNotTeamPack 表示包不是团队投稿包，走不了审核路径。
	ErrSkillSubmissionNotTeamPack = errors.New("该包不属于任何团队，无法审核")
)

// SkillTeamRoles 提供"某人在某团队的角色"，空串表示不是成员。
//
// 只声明这一个方法而不是整个 TeamService：技能库只需要这一条信息，
// 依赖面越小越不容易被团队模块的改动波及。
type SkillTeamRoles interface {
	TeamRole(ctx context.Context, teamID, userID int64) (string, error)
}

// 团队角色取值（与 team_service.go 的 validRoles 一致）。
const (
	skillRoleOwner   = "owner"
	skillRoleAdmin   = "admin"
	skillRoleManager = "manager"
	skillRoleMember  = "member"
	skillRoleViewer  = "viewer"
)

// teamRole 现查用户在团队里的角色；查询失败按"不是成员"处理（宁可拒审也不误放）。
func (s *SkillLibraryService) teamRole(ctx context.Context, teamID, userID int64) string {
	if s.teams == nil || teamID <= 0 || userID <= 0 {
		return ""
	}
	role, err := s.teams.TeamRole(ctx, teamID, userID)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(role)
}

// requireTeamMember 要求是团队成员（含 viewer：观察者可以看待审区，但不能决定）。
func (s *SkillLibraryService) requireTeamMember(ctx context.Context, teamID, userID int64) error {
	if teamID <= 0 {
		return ErrSkillForbidden("投稿必须指定 teamId")
	}
	if s.teamRole(ctx, teamID, userID) == "" {
		return ErrSkillForbidden("你不是该团队成员")
	}
	return nil
}

// requireReviewer 要求是团队成员且角色在 member 及以上（viewer 只能看不能审）。
func (s *SkillLibraryService) requireReviewer(ctx context.Context, teamID, userID int64) error {
	if teamID <= 0 {
		return ErrSkillForbidden("该包不属于任何团队，无法审核")
	}
	switch s.teamRole(ctx, teamID, userID) {
	case skillRoleOwner, skillRoleAdmin, skillRoleManager, skillRoleMember:
		return nil
	case skillRoleViewer:
		return ErrSkillForbidden("观察者可以看待审区，但不能审核")
	default:
		return ErrSkillForbidden("你不是该团队成员")
	}
}

// SubmitSkillInput 是投稿里的一条技能。字段与本地 SkillPackSkillEntry 一致。
type SubmitSkillInput struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Prompt      string `json:"prompt"`
}

// SubmitPresetInput 是投稿里的一条提示词（本地叫 prompt，云端表叫 preset）。
type SubmitPresetInput struct {
	ID       string            `json:"id"`
	Name     string            `json:"name"`
	Text     string            `json:"text"`
	Category string            `json:"category"`
	Fields   map[string]string `json:"fields"`
}

// SubmitWorkflowInput 是投稿里的一条工作流模板。
type SubmitWorkflowInput struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Nodes       []any  `json:"nodes"`
	Edges       []any  `json:"edges"`
}

// SubmitPackInput 是一次投稿的入参：形状对齐插件的 skill-pack（少 formatVersion/checksum）。
//
// 为什么不收 checksum：云端不拼包、不校验包字节，收了也无从比对；真正要比对时
// 插件拿云端返回的条目自己 buildSkillPack 算，口径只有一份。
type SubmitPackInput struct {
	TeamID      int64    `json:"teamId"`
	Slug        string   `json:"slug"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Version     string   `json:"version"`
	Labels      []string `json:"labels"`

	Skills    []SubmitSkillInput    `json:"skills"`
	Presets   []SubmitPresetInput   `json:"prompts"`
	Workflows []SubmitWorkflowInput `json:"workflows"`
}

// Submit 把一份包写进团队待审区。
//
// 顺序：先校验整份入参（条数、长度、枚举），再建包，再逐条建条目，最后装配成员。
// 中途失败会把已经建出来的条目删掉——仓库层没有跨表事务，只能靠补偿清理；
// 残留几条私有条目比残留一个"半份包"危害小得多。
func (s *SkillLibraryService) Submit(ctx context.Context, viewer SkillViewer, in *SubmitPackInput) (*SkillPack, error) {
	if viewer.UserID <= 0 {
		return nil, ErrSkillForbidden("需要先登录")
	}
	if err := s.requireTeamMember(ctx, in.TeamID, viewer.UserID); err != nil {
		return nil, err
	}
	if err := domain.ValidateSkillVersion(in.Version); err != nil {
		return nil, err
	}
	name, err := requireText("name", in.Name, domain.MaxSkillPackNameLength, false)
	if err != nil {
		return nil, err
	}
	description, err := requireText("description", in.Description, domain.MaxSkillPackDescriptionLength, true)
	if err != nil {
		return nil, err
	}
	if len(in.Skills) == 0 && len(in.Presets) == 0 && len(in.Workflows) == 0 {
		return nil, fmt.Errorf("投稿里至少要有一条技能、提示词或工作流")
	}
	if len(in.Skills) > MaxPackSkills {
		return nil, fmt.Errorf("一次最多投 %d 条技能（收到 %d）", MaxPackSkills, len(in.Skills))
	}
	if len(in.Presets) > MaxPackPrompts {
		return nil, fmt.Errorf("一次最多投 %d 条提示词（收到 %d）", MaxPackPrompts, len(in.Presets))
	}
	if len(in.Workflows) > MaxPackWorkflows {
		return nil, fmt.Errorf("一次最多投 %d 条工作流（收到 %d）", MaxPackWorkflows, len(in.Workflows))
	}
	totalBytes := 0
	for _, entry := range in.Skills {
		totalBytes += len(entry.Prompt) + len(entry.Description)
	}
	for _, entry := range in.Presets {
		totalBytes += len(entry.Text)
	}
	if totalBytes > domain.MaxSkillSubmitBytes {
		return nil, fmt.Errorf("投稿正文合计超过 %d 字节上限", domain.MaxSkillSubmitBytes)
	}

	pending, err := s.repo.CountPacksByTeamStatus(ctx, in.TeamID, domain.SkillPackStatusPending)
	if err != nil {
		return nil, err
	}
	if pending >= domain.MaxSkillPendingPerTeam {
		return nil, fmt.Errorf("该团队待审投稿已达 %d 条上限，请先审完再投", domain.MaxSkillPendingPerTeam)
	}

	labels, err := domain.NormalizeSkillLabels(in.Labels)
	if err != nil {
		return nil, err
	}
	packSlug, err := resolveSubmissionSlug(in.Slug, name)
	if err != nil {
		return nil, err
	}

	packID := domain.NewSkillPackID()
	namespace := domain.SkillSubmitNamespace(packID)
	teamID := in.TeamID

	pack := &SkillPack{
		ID:          packID,
		Slug:        domain.NamespacedSkillSlug(namespace, packSlug),
		Name:        name,
		Description: description,
		Version:     in.Version,
		// 待审 = 仅作者可见。团队可见要等审核通过，别让"投了就等于进了团队库"。
		Visibility:   domain.SkillVisibilityPrivate,
		TeamID:       &teamID,
		AuthorUserID: viewer.UserID,
		Origin:       domain.SkillOriginUser,
		Labels:       labels,
		Status:       domain.SkillPackStatusPending,
	}
	if err := s.repo.CreatePack(ctx, pack); err != nil {
		return nil, err
	}

	items := make([]*SkillPackItem, 0, len(in.Skills)+len(in.Presets)+len(in.Workflows))
	createdSkills := make([]string, 0, len(in.Skills))
	createdPresets := make([]string, 0, len(in.Presets))
	createdWorkflows := make([]string, 0, len(in.Workflows))
	cleanup := func() {
		for _, id := range createdSkills {
			_ = s.repo.DeleteDefinition(ctx, id)
		}
		for _, id := range createdPresets {
			_ = s.repo.DeletePreset(ctx, id)
		}
		for _, id := range createdWorkflows {
			_ = s.repo.DeleteWorkflow(ctx, id)
		}
		_ = s.repo.DeletePack(ctx, packID)
	}

	order := 0
	for _, entry := range in.Skills {
		entrySlug, err := submissionEntrySlug(namespace, entry.ID, entry.Name)
		if err != nil {
			cleanup()
			return nil, fmt.Errorf("技能 %q: %w", entry.Name, err)
		}
		saved, err := s.SaveDefinition(ctx, viewer, &SaveDefinitionInput{
			Slug:        entrySlug,
			Kind:        entry.Kind,
			Name:        entry.Name,
			Description: entry.Description,
			Prompt:      entry.Prompt,
			Version:     in.Version,
			Visibility:  domain.SkillVisibilityPrivate,
			Origin:      domain.SkillOriginUser,
		})
		if err != nil {
			cleanup()
			return nil, fmt.Errorf("技能 %q: %w", entry.Name, err)
		}
		createdSkills = append(createdSkills, saved.ID)
		items = append(items, &SkillPackItem{ItemType: domain.SkillPackItemSkill, ItemID: saved.ID, SortOrder: order})
		order++
	}
	for _, entry := range in.Presets {
		entrySlug, err := submissionEntrySlug(namespace, entry.ID, entry.Name)
		if err != nil {
			cleanup()
			return nil, fmt.Errorf("提示词 %q: %w", entry.Name, err)
		}
		saved, err := s.SavePreset(ctx, viewer, &SavePresetInput{
			Slug:       entrySlug,
			Name:       entry.Name,
			Text:       entry.Text,
			Category:   entry.Category,
			Fields:     entry.Fields,
			Version:    in.Version,
			Visibility: domain.SkillVisibilityPrivate,
			Origin:     domain.SkillOriginUser,
		})
		if err != nil {
			cleanup()
			return nil, fmt.Errorf("提示词 %q: %w", entry.Name, err)
		}
		createdPresets = append(createdPresets, saved.ID)
		items = append(items, &SkillPackItem{ItemType: domain.SkillPackItemPreset, ItemID: saved.ID, SortOrder: order})
		order++
	}
	for _, entry := range in.Workflows {
		entrySlug, err := submissionEntrySlug(namespace, entry.ID, entry.Name)
		if err != nil {
			cleanup()
			return nil, fmt.Errorf("工作流 %q: %w", entry.Name, err)
		}
		saved, err := s.SaveWorkflow(ctx, viewer, &SaveWorkflowInput{
			Slug:        entrySlug,
			Name:        entry.Name,
			Description: entry.Description,
			Nodes:       entry.Nodes,
			Edges:       entry.Edges,
			Version:     in.Version,
			Visibility:  domain.SkillVisibilityPrivate,
			Origin:      domain.SkillOriginUser,
		})
		if err != nil {
			cleanup()
			return nil, fmt.Errorf("工作流 %q: %w", entry.Name, err)
		}
		createdWorkflows = append(createdWorkflows, saved.ID)
		items = append(items, &SkillPackItem{ItemType: domain.SkillPackItemWorkflow, ItemID: saved.ID, SortOrder: order})
		order++
	}

	if err := s.repo.ReplacePackItems(ctx, packID, items); err != nil {
		cleanup()
		return nil, err
	}
	return pack, nil
}

// resolveSubmissionSlug 取包 slug：优先用调用方给的，否则从包名派生。
//
// 中文包名派不出 slug（SkillSlugFromName 只保留 ASCII），这时用名称的短哈希兜底：
// 要求用户"给包起个英文名才能投稿"是没必要的门槛，slug 只要稳定且唯一即可。
func resolveSubmissionSlug(raw, name string) (string, error) {
	slug := strings.TrimSpace(raw)
	if slug == "" {
		slug = domain.SkillSlugFromName(name)
	}
	if slug == "" {
		slug = hashSlugBase("pack", name)
	}
	if err := domain.ValidateSkillSlug(slug); err != nil {
		return "", err
	}
	return slug, nil
}

// hashSlugBase 用内容哈希生成一个稳定、可读性一般的 slug 基名。
func hashSlugBase(prefix, seed string) string {
	hash := domain.SkillContentHash(prefix, seed)
	if len(hash) > 8 {
		hash = hash[:8]
	}
	return prefix + "-" + hash
}

// submissionEntrySlug 给投稿内的一条内容生成命名空间化的 slug。
//
// 优先用条目自己的 id（本地技能 id 就是它，可读性最好），没有就退回名称派生，
// 名称也是纯中文时再用名称哈希兜底——中文名是常态，不能因此拒收整份投稿。
func submissionEntrySlug(namespace, id, name string) (string, error) {
	base := strings.TrimSpace(id)
	if base == "" {
		base = domain.SkillSlugFromName(name)
	}
	if base == "" {
		base = hashSlugBase("entry", name)
	}
	// 本地 id 可能带点号等非法字符（历史数据），先规整一次再进命名空间。
	if err := domain.ValidateSkillSlug(base); err != nil {
		base = domain.SkillSlugFromName(base)
		if base == "" {
			base = hashSlugBase("entry", id)
		}
	}
	return domain.NamespacedSkillSlug(namespace, base), nil
}

// ReviewSubmissionInput 是审核入参。decision 只有 approve / reject 两个值。
type ReviewSubmissionInput struct {
	PackID   string `json:"packId"`
	Decision string `json:"decision"`
	Note     string `json:"note"`
}

// Review 审核一份投稿。
//
// 通过：包状态 approved + 可见性翻 team + 条目一起翻 team（团队成员随后就能在
// 技能列表里看到，也能在云端库页签里订阅）。驳回：只记状态与意见，正文留私有，
// 作者改完可以重新投（会生成新的包，旧的留着做审计）。
//
// 幂等：对已通过的包再调 approve 会把可见性补齐（补救上一次半途失败），不算冲突；
// 对已驳回的包 approve 则拒绝——那需要作者重新投稿，不能靠审核人"复活"旧稿。
func (s *SkillLibraryService) Review(ctx context.Context, viewer SkillViewer, in *ReviewSubmissionInput) (*SkillPack, error) {
	decision := strings.TrimSpace(in.Decision)
	if decision != "approve" && decision != "reject" {
		return nil, fmt.Errorf("decision 只能是 approve / reject")
	}
	note, err := requireText("note", in.Note, domain.MaxSkillReviewNoteLength, true)
	if err != nil {
		return nil, err
	}
	pack, err := s.repo.GetPackByID(ctx, strings.TrimSpace(in.PackID))
	if err != nil {
		return nil, err
	}
	if pack.TeamID == nil {
		return nil, ErrSkillSubmissionNotTeamPack
	}
	if err := s.requireReviewer(ctx, *pack.TeamID, viewer.UserID); err != nil {
		return nil, err
	}

	now := time.Now()
	switch decision {
	case "approve":
		if pack.Status == domain.SkillPackStatusRejected {
			return nil, ErrSkillSubmissionNotPending
		}
		if pack.Status != domain.SkillPackStatusPending && pack.Status != domain.SkillPackStatusApproved {
			return nil, ErrSkillSubmissionNotPending
		}
		if err := s.repo.UpdatePackStatus(ctx, pack.ID, domain.SkillPackStatusApproved, note, viewer.UserID, now); err != nil {
			return nil, err
		}
		if err := s.repo.UpdatePackVisibility(ctx, pack.ID, domain.SkillVisibilityTeam, pack.TeamID); err != nil {
			return nil, err
		}
		if err := s.repo.UpdatePackEntryVisibility(ctx, pack.ID, domain.SkillVisibilityTeam, pack.TeamID); err != nil {
			return nil, err
		}
	default: // reject
		if pack.Status != domain.SkillPackStatusPending {
			return nil, ErrSkillSubmissionNotPending
		}
		if note == "" {
			return nil, fmt.Errorf("驳回需要写明原因（note）")
		}
		if err := s.repo.UpdatePackStatus(ctx, pack.ID, domain.SkillPackStatusRejected, note, viewer.UserID, now); err != nil {
			return nil, err
		}
	}

	return s.repo.GetPackByID(ctx, pack.ID)
}

// Promote 把一份已通过审核的团队包晋升进官方库（仅平台管理员）。
//
// 条目一起翻 official：只翻包不翻条目，插件拼出来的包里会出现"看不见的成员"，
// 表现为导入后条目数比面板显示少——这种半吊子晋升比不晋升更糟。
func (s *SkillLibraryService) Promote(ctx context.Context, viewer SkillViewer, packID string) (*SkillPack, error) {
	if !viewer.IsAdmin {
		return nil, ErrSkillForbidden("只有平台管理员能晋升到官方库")
	}
	pack, err := s.repo.GetPackByID(ctx, strings.TrimSpace(packID))
	if err != nil {
		return nil, err
	}
	if pack.Status != domain.SkillPackStatusApproved {
		return nil, ErrSkillSubmissionNotPending
	}
	if pack.Visibility == domain.SkillVisibilityOfficial {
		return pack, nil
	}
	if pack.Visibility != domain.SkillVisibilityTeam {
		return nil, ErrSkillSubmissionNotTeamPack
	}
	if err := s.repo.UpdatePackVisibility(ctx, pack.ID, domain.SkillVisibilityOfficial, nil); err != nil {
		return nil, err
	}
	if err := s.repo.UpdatePackEntryVisibility(ctx, pack.ID, domain.SkillVisibilityOfficial, nil); err != nil {
		return nil, err
	}
	return s.repo.GetPackByID(ctx, pack.ID)
}

// ListSubmissions 列出某团队的待审 / 已驳回投稿（团队成员，含观察者）。
//
// 只看 pending / rejected：已通过的包已经是团队库资产，走 /skills/packs 更合适。
func (s *SkillLibraryService) ListSubmissions(ctx context.Context, viewer SkillViewer, teamID int64, statuses []string) ([]*SkillPack, error) {
	if err := s.requireTeamMember(ctx, teamID, viewer.UserID); err != nil {
		return nil, err
	}
	wanted := make([]string, 0, len(statuses))
	for _, status := range statuses {
		trimmed := strings.TrimSpace(status)
		if trimmed == "" {
			continue
		}
		if !domain.IsSkillPackStatus(trimmed) {
			return nil, fmt.Errorf("status 只能是 pending / approved / rejected")
		}
		wanted = append(wanted, trimmed)
	}
	if len(wanted) == 0 {
		wanted = []string{domain.SkillPackStatusPending, domain.SkillPackStatusRejected}
	}
	return s.repo.ListPacksByTeamStatuses(ctx, teamID, wanted, domain.MaxSkillPendingPerTeam)
}

// GetSubmission 取一份投稿的全文供审核。
//
// 待审 / 驳回的包用 allowAll：条目是投稿人的私有内容，审核人按可见性看不见，
// 但"审这份投稿"必须能读全文。非待审状态（已通过）走正常可见性，不在这里开后门。
func (s *SkillLibraryService) GetSubmission(ctx context.Context, viewer SkillViewer, packID string) (*SkillPackBundle, error) {
	pack, err := s.repo.GetPackByID(ctx, strings.TrimSpace(packID))
	if err != nil {
		return nil, err
	}
	if pack.Status == domain.SkillPackStatusPending || pack.Status == domain.SkillPackStatusRejected {
		if pack.TeamID != nil {
			if err := s.requireTeamMember(ctx, *pack.TeamID, viewer.UserID); err != nil {
				return nil, ErrSkillPackNotFound
			}
		} else if pack.AuthorUserID != viewer.UserID {
			return nil, ErrSkillPackNotFound
		}
		return s.loadBundle(ctx, pack, func(string, *int64, int64) bool { return true })
	}
	return s.bundleFor(ctx, viewer, pack)
}
