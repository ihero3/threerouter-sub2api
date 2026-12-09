package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/domain"
)

// 云端技能库（B1）。设计口径见 docs/实施方案-审片并入www与云端双库-2026-12-08.md §3.3。
//
// 三条硬约束：
//  1. **只存条目，不生成包**：返回的是 skills / prompts / workflows 三段原始条目，
//     skill-pack JSON 由插件用 buildSkillPack 现场拼（checksum 才逐字节一致）。
//  2. **可见性在服务端强制**：official 全员可读、team 严格按 team_id 隔离、
//     private 仅作者。越权读一律 404 而不是 403——不给枚举者留下"这条存在"的信息。
//  3. **上限与本地同源**：所有长度/条数上限都取 domain 包常量（源自 skill-pack.ts），
//     云端放进来一条插件必拒的数据，比直接拒绝更糟。

// 技能库错误。与 ReviewError 不同，这里的错误由 handler 映射成统一的
// `{error:{code,message}}`，因为调用方是插件而不是浏览器页面。
var (
	ErrSkillEntryNotFound = errors.New("技能条目不存在")
	ErrSkillEntryConflict = errors.New("技能条目已存在")
	ErrSkillPackNotFound  = errors.New("技能包不存在")
)

// 技能库长度/条数上限（与本地 skills.ts、skill-pack.ts 同源）。
const (
	MaxPackSkills    = 200
	MaxPackPrompts   = 200
	MaxPackWorkflows = 50
)

// SkillViewer 是"谁在看"：服务端据此裁剪可见范围。
type SkillViewer struct {
	UserID  int64
	IsAdmin bool
	// TeamIDs 是我加入的团队。team 可见的条目只有 team_id 落在这里才可见。
	TeamIDs []int64
}

// IsTeamMember 判断我是否属于某个团队。
func (v SkillViewer) IsTeamMember(teamID int64) bool {
	for _, id := range v.TeamIDs {
		if id == teamID {
			return true
		}
	}
	return false
}

// CanRead 判断可见性 + 归属是否允许我读。
//
// 注意 team 分支**不给 admin 开后门**：跨团队直查应该在库里就是查不到，
// 管理员要审计请走后台的显式通道，别让日常接口带上"能看所有人"的隐性权限。
func (v SkillViewer) CanRead(visibility string, teamID *int64, authorUserID int64) bool {
	switch visibility {
	case domain.SkillVisibilityOfficial:
		return true
	case domain.SkillVisibilityTeam:
		if teamID == nil {
			return false
		}
		return v.IsTeamMember(*teamID)
	case domain.SkillVisibilityPrivate:
		return authorUserID == v.UserID
	default:
		// 未知可见性一律拒（新枚举值上线前不允许"默认放行"）。
		return false
	}
}

// SkillEntryFilter 是列表查询的过滤条件。
type SkillEntryFilter struct {
	// Kind 只对技能生效（director / reverse）。
	Kind string
	// Visibility 精确过滤，空表示不限。
	Visibility string
	// Labels 要求**全部**命中（AND），不是任一命中。
	Labels []string
	Limit  int
}

// 四类条目的领域结构。字段与 ent 生成实体一一对应。
type SkillDefinition struct {
	ID            string
	Slug          string
	Kind          string
	Name          string
	Description   string
	Prompt        string
	Version       string
	ContentSHA256 string
	Visibility    string
	TeamID        *int64
	AuthorUserID  int64
	Origin        string
	SourceURL     *string
	Labels        []string
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

type SkillPreset struct {
	ID            string
	Slug          string
	Name          string
	Text          string
	Category      *string
	Fields        map[string]string
	Version       string
	ContentSHA256 string
	Visibility    string
	TeamID        *int64
	AuthorUserID  int64
	Origin        string
	SourceURL     *string
	Labels        []string
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

type SkillWorkflow struct {
	ID            string
	Slug          string
	Name          string
	Description   string
	Nodes         []any
	Edges         []any
	Version       string
	ContentSHA256 string
	Visibility    string
	TeamID        *int64
	AuthorUserID  int64
	Origin        string
	SourceURL     *string
	Labels        []string
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

type SkillPack struct {
	ID           string
	Slug         string
	Name         string
	Description  string
	Version      string
	Visibility   string
	TeamID       *int64
	AuthorUserID int64
	Origin       string
	Labels       []string
	// Status 是审核状态（B5）。种子与管理员直接写入的包是 approved，
	// 投稿进待审流时为 pending；visibility 仍是 private，通过后才翻成 team。
	Status     string
	ReviewNote string
	ReviewedBy int64
	ReviewedAt *time.Time
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// SkillPackItem 是包内成员关系。
type SkillPackItem struct {
	PackID    string
	ItemType  string
	ItemID    string
	SortOrder int
}

// SkillPackBundle 是一份拼包所需的全部原料（插件拿去喂 buildSkillPack）。
type SkillPackBundle struct {
	Pack      *SkillPack
	Skills    []*SkillDefinition
	Presets   []*SkillPreset
	Workflows []*SkillWorkflow
}

// SkillLibraryRepository 是技能库的数据访问抽象（在 service 层定义以避免循环依赖）。
type SkillLibraryRepository interface {
	ListDefinitions(ctx context.Context, viewer SkillViewer, filter SkillEntryFilter) ([]*SkillDefinition, error)
	ListPresets(ctx context.Context, viewer SkillViewer, filter SkillEntryFilter) ([]*SkillPreset, error)
	ListWorkflows(ctx context.Context, viewer SkillViewer, filter SkillEntryFilter) ([]*SkillWorkflow, error)
	ListPacks(ctx context.Context, viewer SkillViewer, filter SkillEntryFilter) ([]*SkillPack, error)

	GetDefinitionBySlugVersion(ctx context.Context, kind, slug, version string) (*SkillDefinition, error)
	GetPresetBySlugVersion(ctx context.Context, slug, version string) (*SkillPreset, error)
	GetWorkflowBySlugVersion(ctx context.Context, slug, version string) (*SkillWorkflow, error)
	GetPackBySlugVersion(ctx context.Context, slug, version string) (*SkillPack, error)
	GetPackByID(ctx context.Context, id string) (*SkillPack, error)

	// Latest*BySlug 取该 slug 的"当前版本"（版本号按语义降序取第一条）。
	// 装配包成员时用：包指向的是 slug 的当前内容，而不是某个钉死的版本号。
	LatestDefinitionBySlug(ctx context.Context, slug string) (*SkillDefinition, error)
	LatestPresetBySlug(ctx context.Context, slug string) (*SkillPreset, error)
	LatestWorkflowBySlug(ctx context.Context, slug string) (*SkillWorkflow, error)
	LatestPackBySlug(ctx context.Context, slug string) (*SkillPack, error)

	// 订阅关系（B4）。业务键是 (user_id, pack_slug)，同一用户对同一个包只有一行。
	ListSubscriptions(ctx context.Context, userID int64) ([]*SkillSubscription, error)
	// GetSubscription 在没订阅时返回 (nil, nil)——"没订阅"是正常状态，不是错误。
	GetSubscription(ctx context.Context, userID int64, packSlug string) (*SkillSubscription, error)
	CountSubscriptions(ctx context.Context, userID int64) (int, error)
	CreateSubscription(ctx context.Context, in *SkillSubscription) error
	UpdateSubscription(ctx context.Context, id, packID, version string) error
	DeleteSubscription(ctx context.Context, userID int64, packSlug string) error

	CreateDefinition(ctx context.Context, in *SkillDefinition) error
	UpdateDefinitionContent(ctx context.Context, id, name, description, prompt, hash string) error
	DeleteDefinition(ctx context.Context, id string) error

	CreatePreset(ctx context.Context, in *SkillPreset) error
	UpdatePresetContent(ctx context.Context, id, name, text string, category *string, fields map[string]string, hash string) error
	DeletePreset(ctx context.Context, id string) error

	CreateWorkflow(ctx context.Context, in *SkillWorkflow) error
	UpdateWorkflowContent(ctx context.Context, id, name, description string, nodes, edges []any, hash string) error
	DeleteWorkflow(ctx context.Context, id string) error

	CreatePack(ctx context.Context, in *SkillPack) error
	UpdatePackMeta(ctx context.Context, id, name, description string, labels []string) error
	DeletePack(ctx context.Context, id string) error

	ListPackItems(ctx context.Context, packID string) ([]*SkillPackItem, error)
	ReplacePackItems(ctx context.Context, packID string, items []*SkillPackItem) error
	GetDefinitionsByIDs(ctx context.Context, ids []string) ([]*SkillDefinition, error)
	GetPresetsByIDs(ctx context.Context, ids []string) ([]*SkillPreset, error)
	GetWorkflowsByIDs(ctx context.Context, ids []string) ([]*SkillWorkflow, error)
	GetPackItemsByItem(ctx context.Context, itemType, itemID string) ([]string, error)

	// 投稿审核（B5）。
	// CountPacksByTeamStatus 用于待审数量闸门；ListPacksByTeamStatuses 是待审区列表。
	CountPacksByTeamStatus(ctx context.Context, teamID int64, status string) (int, error)
	ListPacksByTeamStatuses(ctx context.Context, teamID int64, statuses []string, limit int) ([]*SkillPack, error)
	// UpdatePackStatus 只改审核字段，不动可见性——两件事分开做，
	// 免得"驳回"这条路径一不小心把包翻成了团队可见。
	UpdatePackStatus(ctx context.Context, id, status, note string, reviewedBy int64, reviewedAt time.Time) error
	UpdatePackVisibility(ctx context.Context, id, visibility string, teamID *int64) error
	// UpdatePackEntryVisibility 按包内成员关系批量翻条目可见性（过审 → team，晋升 → official）。
	UpdatePackEntryVisibility(ctx context.Context, packID, visibility string, teamID *int64) error
}

// SkillLibraryService 是云端技能库的业务层。
type SkillLibraryService struct {
	repo SkillLibraryRepository
	// teams 提供"某人在某团队的角色"，审核权限靠它判断。
	// 可以为 nil（只读场景/测试），此时一切审核请求都按"不是成员"处理。
	teams SkillTeamRoles
}

// NewSkillLibraryService 构造。
func NewSkillLibraryService(repo SkillLibraryRepository, teams SkillTeamRoles) *SkillLibraryService {
	return &SkillLibraryService{repo: repo, teams: teams}
}

// SaveDefinitionInput 是写入一条技能的入参。
type SaveDefinitionInput struct {
	Slug         string   `json:"slug"`
	Kind         string   `json:"kind"`
	Name         string   `json:"name"`
	Description  string   `json:"description"`
	Prompt       string   `json:"prompt"`
	Version      string   `json:"version"`
	Visibility   string   `json:"visibility"`
	TeamID       *int64   `json:"teamId"`
	Origin       string   `json:"origin"`
	SourceURL    string   `json:"sourceUrl"`
	Labels       []string `json:"labels"`
	AuthorUserID int64    `json:"-"`
	// Overwrite 为真时同 (kind, slug, version) 覆盖正文；否则报冲突。
	// 种子数据用覆盖（幂等），用户投稿用冲突（不静默盖别人的版本）。
	Overwrite bool `json:"-"`
}

// SavePresetInput 是写入一条提示词的入参。
type SavePresetInput struct {
	Slug         string            `json:"slug"`
	Name         string            `json:"name"`
	Text         string            `json:"text"`
	Category     string            `json:"category"`
	Fields       map[string]string `json:"fields"`
	Version      string            `json:"version"`
	Visibility   string            `json:"visibility"`
	TeamID       *int64            `json:"teamId"`
	Origin       string            `json:"origin"`
	SourceURL    string            `json:"sourceUrl"`
	Labels       []string          `json:"labels"`
	AuthorUserID int64             `json:"-"`
	Overwrite    bool              `json:"-"`
}

// SaveWorkflowInput 是写入一条工作流模板的入参。
type SaveWorkflowInput struct {
	Slug         string   `json:"slug"`
	Name         string   `json:"name"`
	Description  string   `json:"description"`
	Nodes        []any    `json:"nodes"`
	Edges        []any    `json:"edges"`
	Version      string   `json:"version"`
	Visibility   string   `json:"visibility"`
	TeamID       *int64   `json:"teamId"`
	Origin       string   `json:"origin"`
	SourceURL    string   `json:"sourceUrl"`
	Labels       []string `json:"labels"`
	AuthorUserID int64    `json:"-"`
	Overwrite    bool     `json:"-"`
}

// SavePackInput 是写入一份包的入参，可一并指定成员。
type SavePackInput struct {
	Slug         string   `json:"slug"`
	Name         string   `json:"name"`
	Description  string   `json:"description"`
	Version      string   `json:"version"`
	Visibility   string   `json:"visibility"`
	TeamID       *int64   `json:"teamId"`
	Origin       string   `json:"origin"`
	Labels       []string `json:"labels"`
	AuthorUserID int64    `json:"-"`

	SkillSlugs    []string `json:"skillSlugs"`
	PresetSlugs   []string `json:"presetSlugs"`
	WorkflowSlugs []string `json:"workflowSlugs"`

	Overwrite bool `json:"-"`
}

// canWrite 判断我能否以这个可见性 + 团队写入。
//
// official 只有管理员能写（否则任何人一发就把官方库污染了）；team 必须是该团队成员
// 且必须给 team_id；private 只能写自己的。
func (s *SkillLibraryService) canWrite(viewer SkillViewer, visibility string, teamID *int64) error {
	switch visibility {
	case domain.SkillVisibilityOfficial:
		if !viewer.IsAdmin {
			return ErrSkillForbidden("只有管理员能写官方库")
		}
		return nil
	case domain.SkillVisibilityTeam:
		if teamID == nil {
			return ErrSkillForbidden("团队可见的条目必须指定 teamId")
		}
		if !viewer.IsTeamMember(*teamID) {
			return ErrSkillForbidden("你不是该团队成员")
		}
		return nil
	case domain.SkillVisibilityPrivate:
		return nil
	default:
		return ErrSkillForbidden("未知的可见性取值")
	}
}

// SkillForbiddenError 是权限错误，handler 映射 403。
type SkillForbiddenError struct{ Message string }

func (e *SkillForbiddenError) Error() string { return e.Message }

// ErrSkillForbidden 构造权限错误。
func ErrSkillForbidden(message string) error { return &SkillForbiddenError{Message: message} }

// normalizeCommon 处理三类条目共用的可见性/来源/长度校验。
func normalizeCommon(visibility string, teamID *int64, origin string, sourceURL string, labels []string) (string, string, *string, []string, error) {
	if visibility == "" {
		visibility = domain.SkillVisibilityPrivate
	}
	if !domain.IsSkillVisibility(visibility) {
		return "", "", nil, nil, fmt.Errorf("visibility 只能是 official / team / private")
	}
	if visibility != domain.SkillVisibilityTeam {
		// 非团队可见时不保留 team_id：留着会让"私有条目"看着像团队资产。
		teamID = nil
	}
	if origin == "" {
		origin = domain.SkillOriginUser
	}
	if !domain.IsSkillOrigin(origin) {
		return "", "", nil, nil, fmt.Errorf("origin 只能是 builtin / user / liblib.tv")
	}
	trimmedURL := strings.TrimSpace(sourceURL)
	if utf8.RuneCountInString(trimmedURL) > domain.MaxSkillSourceURLLength {
		return "", "", nil, nil, fmt.Errorf("sourceUrl 最多 %d 个字符", domain.MaxSkillSourceURLLength)
	}
	var urlPtr *string
	if trimmedURL != "" {
		urlPtr = &trimmedURL
	}
	normalizedLabels, err := domain.NormalizeSkillLabels(labels)
	if err != nil {
		return "", "", nil, nil, err
	}
	return visibility, origin, urlPtr, normalizedLabels, nil
}

// requireText 校验必填文本的字符数上限（按 rune 计，中文才不会被字节数误杀）。
func requireText(field, value string, max int, allowEmpty bool) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		if allowEmpty {
			return "", nil
		}
		return "", fmt.Errorf("%s 不能为空", field)
	}
	if utf8.RuneCountInString(trimmed) > max {
		return "", fmt.Errorf("%s 最多 %d 个字符（收到 %d）", field, max, utf8.RuneCountInString(trimmed))
	}
	return trimmed, nil
}

// SaveDefinition 写入（或按 Overwrite 覆盖）一条技能。
func (s *SkillLibraryService) SaveDefinition(ctx context.Context, viewer SkillViewer, in *SaveDefinitionInput) (*SkillDefinition, error) {
	if !domain.IsSkillKind(in.Kind) {
		return nil, fmt.Errorf("kind 只能是 director / reverse")
	}
	if err := domain.ValidateSkillSlug(in.Slug); err != nil {
		return nil, err
	}
	if err := domain.ValidateSkillVersion(in.Version); err != nil {
		return nil, err
	}
	name, err := requireText("name", in.Name, domain.MaxSkillNameLength, false)
	if err != nil {
		return nil, err
	}
	description, err := requireText("description", in.Description, domain.MaxSkillDescriptionLength, true)
	if err != nil {
		return nil, err
	}
	prompt, err := requireText("prompt", in.Prompt, domain.MaxSkillPromptLength, false)
	if err != nil {
		return nil, err
	}
	visibility, origin, sourceURL, labels, err := normalizeCommon(in.Visibility, in.TeamID, in.Origin, in.SourceURL, in.Labels)
	if err != nil {
		return nil, err
	}
	if err := s.canWrite(viewer, visibility, in.TeamID); err != nil {
		return nil, err
	}
	hash := domain.SkillContentHash(in.Kind, in.Slug, name, description, prompt)

	existing, err := s.repo.GetDefinitionBySlugVersion(ctx, in.Kind, in.Slug, in.Version)
	if err != nil && !errors.Is(err, ErrSkillEntryNotFound) {
		return nil, err
	}
	if existing != nil {
		if !in.Overwrite {
			return nil, ErrSkillEntryConflict
		}
		if existing.ContentSHA256 != hash {
			if err := s.repo.UpdateDefinitionContent(ctx, existing.ID, name, description, prompt, hash); err != nil {
				return nil, err
			}
		}
		existing.Name, existing.Description, existing.Prompt, existing.ContentSHA256 = name, description, prompt, hash
		return existing, nil
	}

	entry := &SkillDefinition{
		ID:            domain.NewSkillDefinitionID(),
		Slug:          in.Slug,
		Kind:          in.Kind,
		Name:          name,
		Description:   description,
		Prompt:        prompt,
		Version:       in.Version,
		ContentSHA256: hash,
		Visibility:    visibility,
		TeamID:        in.TeamID,
		AuthorUserID:  viewer.UserID,
		Origin:        origin,
		SourceURL:     sourceURL,
		Labels:        labels,
	}
	if visibility != domain.SkillVisibilityTeam {
		entry.TeamID = nil
	}
	if err := s.repo.CreateDefinition(ctx, entry); err != nil {
		return nil, err
	}
	return entry, nil
}

// SavePreset 写入（或覆盖）一条提示词。
func (s *SkillLibraryService) SavePreset(ctx context.Context, viewer SkillViewer, in *SavePresetInput) (*SkillPreset, error) {
	if err := domain.ValidateSkillSlug(in.Slug); err != nil {
		return nil, err
	}
	if err := domain.ValidateSkillVersion(in.Version); err != nil {
		return nil, err
	}
	name, err := requireText("name", in.Name, domain.MaxSkillNameLength, false)
	if err != nil {
		return nil, err
	}
	text, err := requireText("text", in.Text, domain.MaxSkillPresetTextLength, false)
	if err != nil {
		return nil, err
	}
	category, err := requireText("category", in.Category, 40, true)
	if err != nil {
		return nil, err
	}
	fields, err := domain.NormalizeSkillPresetFields(in.Fields)
	if err != nil {
		return nil, err
	}
	visibility, origin, sourceURL, labels, err := normalizeCommon(in.Visibility, in.TeamID, in.Origin, in.SourceURL, in.Labels)
	if err != nil {
		return nil, err
	}
	if err := s.canWrite(viewer, visibility, in.TeamID); err != nil {
		return nil, err
	}
	hash, err := presetHash(in.Slug, name, text, category, fields)
	if err != nil {
		return nil, err
	}

	existing, err := s.repo.GetPresetBySlugVersion(ctx, in.Slug, in.Version)
	if err != nil && !errors.Is(err, ErrSkillEntryNotFound) {
		return nil, err
	}
	var categoryPtr *string
	if category != "" {
		categoryPtr = &category
	}
	if existing != nil {
		if !in.Overwrite {
			return nil, ErrSkillEntryConflict
		}
		if existing.ContentSHA256 != hash {
			if err := s.repo.UpdatePresetContent(ctx, existing.ID, name, text, categoryPtr, fields, hash); err != nil {
				return nil, err
			}
		}
		existing.Name, existing.Text, existing.Category, existing.Fields, existing.ContentSHA256 = name, text, categoryPtr, fields, hash
		return existing, nil
	}

	entry := &SkillPreset{
		ID:            domain.NewSkillPresetID(),
		Slug:          in.Slug,
		Name:          name,
		Text:          text,
		Category:      categoryPtr,
		Fields:        fields,
		Version:       in.Version,
		ContentSHA256: hash,
		Visibility:    visibility,
		TeamID:        in.TeamID,
		AuthorUserID:  viewer.UserID,
		Origin:        origin,
		SourceURL:     sourceURL,
		Labels:        labels,
	}
	if visibility != domain.SkillVisibilityTeam {
		entry.TeamID = nil
	}
	if err := s.repo.CreatePreset(ctx, entry); err != nil {
		return nil, err
	}
	return entry, nil
}

// SaveWorkflow 写入（或覆盖）一条工作流模板。
func (s *SkillLibraryService) SaveWorkflow(ctx context.Context, viewer SkillViewer, in *SaveWorkflowInput) (*SkillWorkflow, error) {
	if err := domain.ValidateSkillSlug(in.Slug); err != nil {
		return nil, err
	}
	if err := domain.ValidateSkillVersion(in.Version); err != nil {
		return nil, err
	}
	name, err := requireText("name", in.Name, domain.MaxSkillNameLength, false)
	if err != nil {
		return nil, err
	}
	description, err := requireText("description", in.Description, domain.MaxSkillDescriptionLength, true)
	if err != nil {
		return nil, err
	}
	nodes := in.Nodes
	if nodes == nil {
		nodes = []any{}
	}
	edges := in.Edges
	if edges == nil {
		edges = []any{}
	}
	if len(nodes) > domain.MaxSkillWorkflowNodes {
		return nil, fmt.Errorf("工作流节点最多 %d 个（收到 %d）", domain.MaxSkillWorkflowNodes, len(nodes))
	}
	if len(edges) > domain.MaxSkillWorkflowEdges {
		return nil, fmt.Errorf("工作流连线最多 %d 条（收到 %d）", domain.MaxSkillWorkflowEdges, len(edges))
	}
	visibility, origin, sourceURL, labels, err := normalizeCommon(in.Visibility, in.TeamID, in.Origin, in.SourceURL, in.Labels)
	if err != nil {
		return nil, err
	}
	if err := s.canWrite(viewer, visibility, in.TeamID); err != nil {
		return nil, err
	}
	hash, err := workflowHash(in.Slug, name, description, nodes, edges)
	if err != nil {
		return nil, err
	}

	existing, err := s.repo.GetWorkflowBySlugVersion(ctx, in.Slug, in.Version)
	if err != nil && !errors.Is(err, ErrSkillEntryNotFound) {
		return nil, err
	}
	if existing != nil {
		if !in.Overwrite {
			return nil, ErrSkillEntryConflict
		}
		if existing.ContentSHA256 != hash {
			if err := s.repo.UpdateWorkflowContent(ctx, existing.ID, name, description, nodes, edges, hash); err != nil {
				return nil, err
			}
		}
		existing.Name, existing.Description, existing.Nodes, existing.Edges, existing.ContentSHA256 = name, description, nodes, edges, hash
		return existing, nil
	}

	entry := &SkillWorkflow{
		ID:            domain.NewSkillWorkflowID(),
		Slug:          in.Slug,
		Name:          name,
		Description:   description,
		Nodes:         nodes,
		Edges:         edges,
		Version:       in.Version,
		ContentSHA256: hash,
		Visibility:    visibility,
		TeamID:        in.TeamID,
		AuthorUserID:  viewer.UserID,
		Origin:        origin,
		SourceURL:     sourceURL,
		Labels:        labels,
	}
	if visibility != domain.SkillVisibilityTeam {
		entry.TeamID = nil
	}
	if err := s.repo.CreateWorkflow(ctx, entry); err != nil {
		return nil, err
	}
	return entry, nil
}

// SavePack 写入（或覆盖）一份包，并按 slug 列表装配成员。
//
// 成员按"技能 → 提示词 → 工作流"三段各自顺序排 sort_order，与本地 buildSkillPack
// 的导出顺序一致：插件拿到后逐段追加即可，不需要再排一次。
func (s *SkillLibraryService) SavePack(ctx context.Context, viewer SkillViewer, in *SavePackInput) (*SkillPack, error) {
	if err := domain.ValidateSkillSlug(in.Slug); err != nil {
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
	if len(in.SkillSlugs) > MaxPackSkills {
		return nil, fmt.Errorf("一个包最多 %d 条技能（收到 %d）", MaxPackSkills, len(in.SkillSlugs))
	}
	if len(in.PresetSlugs) > MaxPackPrompts {
		return nil, fmt.Errorf("一个包最多 %d 条提示词（收到 %d）", MaxPackPrompts, len(in.PresetSlugs))
	}
	if len(in.WorkflowSlugs) > MaxPackWorkflows {
		return nil, fmt.Errorf("一个包最多 %d 条工作流（收到 %d）", MaxPackWorkflows, len(in.WorkflowSlugs))
	}
	visibility, origin, _, labels, err := normalizeCommon(in.Visibility, in.TeamID, in.Origin, "", in.Labels)
	if err != nil {
		return nil, err
	}
	if err := s.canWrite(viewer, visibility, in.TeamID); err != nil {
		return nil, err
	}

	teamID := in.TeamID
	if visibility != domain.SkillVisibilityTeam {
		teamID = nil
	}

	existing, err := s.repo.GetPackBySlugVersion(ctx, in.Slug, in.Version)
	if err != nil && !errors.Is(err, ErrSkillPackNotFound) {
		return nil, err
	}
	var pack *SkillPack
	if existing != nil {
		if !in.Overwrite {
			return nil, ErrSkillEntryConflict
		}
		if err := s.repo.UpdatePackMeta(ctx, existing.ID, name, description, labels); err != nil {
			return nil, err
		}
		existing.Name, existing.Description, existing.Labels = name, description, labels
		pack = existing
	} else {
		pack = &SkillPack{
			ID:           domain.NewSkillPackID(),
			Slug:         in.Slug,
			Name:         name,
			Description:  description,
			Version:      in.Version,
			Visibility:   visibility,
			TeamID:       teamID,
			AuthorUserID: viewer.UserID,
			Origin:       origin,
			Labels:       labels,
			// 直接写入（种子、管理员）不进待审流：能写 official/team 的人本身就有权限。
			Status: domain.SkillPackStatusApproved,
		}
		if err := s.repo.CreatePack(ctx, pack); err != nil {
			return nil, err
		}
	}

	items, err := s.resolvePackItems(ctx, in)
	if err != nil {
		return nil, err
	}
	if err := s.repo.ReplacePackItems(ctx, pack.ID, items); err != nil {
		return nil, err
	}
	return pack, nil
}

// resolvePackItems 把 slug 列表解析成成员关系行。
//
// 只解析**当前版本**（同 slug 多版本时取包自己声明的 version 不成立——包版本与条目
// 版本是两套号），因此这里按 slug 取"最新一条可见条目"：官方包由管理员维护，
// 语义就是"包指向该 slug 的当前内容"。
func (s *SkillLibraryService) resolvePackItems(ctx context.Context, in *SavePackInput) ([]*SkillPackItem, error) {
	items := make([]*SkillPackItem, 0, len(in.SkillSlugs)+len(in.PresetSlugs)+len(in.WorkflowSlugs))
	order := 0

	appendSkill := func(id string) {
		items = append(items, &SkillPackItem{ItemType: domain.SkillPackItemSkill, ItemID: id, SortOrder: order})
		order++
	}
	for _, slug := range in.SkillSlugs {
		entry, err := s.repo.LatestDefinitionBySlug(ctx, slug)
		if err != nil {
			return nil, fmt.Errorf("技能 %q 不存在: %w", slug, err)
		}
		appendSkill(entry.ID)
	}
	for _, slug := range in.PresetSlugs {
		entry, err := s.repo.LatestPresetBySlug(ctx, slug)
		if err != nil {
			return nil, fmt.Errorf("提示词 %q 不存在: %w", slug, err)
		}
		items = append(items, &SkillPackItem{ItemType: domain.SkillPackItemPreset, ItemID: entry.ID, SortOrder: order})
		order++
	}
	for _, slug := range in.WorkflowSlugs {
		entry, err := s.repo.LatestWorkflowBySlug(ctx, slug)
		if err != nil {
			return nil, fmt.Errorf("工作流 %q 不存在: %w", slug, err)
		}
		items = append(items, &SkillPackItem{ItemType: domain.SkillPackItemWorkflow, ItemID: entry.ID, SortOrder: order})
		order++
	}
	return items, nil
}

// ListDefinitions / ListPresets / ListWorkflows / ListPacks 是对外的四个列表。
func (s *SkillLibraryService) ListDefinitions(ctx context.Context, viewer SkillViewer, filter SkillEntryFilter) ([]*SkillDefinition, error) {
	if filter.Kind != "" && !domain.IsSkillKind(filter.Kind) {
		return nil, fmt.Errorf("kind 只能是 director / reverse")
	}
	return s.repo.ListDefinitions(ctx, viewer, filter)
}

// ListPresets 列出可见提示词。
func (s *SkillLibraryService) ListPresets(ctx context.Context, viewer SkillViewer, filter SkillEntryFilter) ([]*SkillPreset, error) {
	return s.repo.ListPresets(ctx, viewer, filter)
}

// ListWorkflows 列出可见工作流模板。
func (s *SkillLibraryService) ListWorkflows(ctx context.Context, viewer SkillViewer, filter SkillEntryFilter) ([]*SkillWorkflow, error) {
	return s.repo.ListWorkflows(ctx, viewer, filter)
}

// ListPacks 列出可见包。
func (s *SkillLibraryService) ListPacks(ctx context.Context, viewer SkillViewer, filter SkillEntryFilter) ([]*SkillPack, error) {
	return s.repo.ListPacks(ctx, viewer, filter)
}

// GetPack 取一份包的全部原料。不可见一律报 NotFound（不报 403）。
func (s *SkillLibraryService) GetPack(ctx context.Context, viewer SkillViewer, slug, version string) (*SkillPackBundle, error) {
	pack, err := s.repo.GetPackBySlugVersion(ctx, slug, version)
	if err != nil {
		return nil, err
	}
	return s.bundleFor(ctx, viewer, pack)
}

// GetPackByID 同 GetPack，按主键取。
func (s *SkillLibraryService) GetPackByID(ctx context.Context, viewer SkillViewer, id string) (*SkillPackBundle, error) {
	pack, err := s.repo.GetPackByID(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.bundleFor(ctx, viewer, pack)
}

func (s *SkillLibraryService) bundleFor(ctx context.Context, viewer SkillViewer, pack *SkillPack) (*SkillPackBundle, error) {
	if !viewer.CanRead(pack.Visibility, pack.TeamID, pack.AuthorUserID) {
		return nil, ErrSkillPackNotFound
	}
	// 成员条目本身也做可见性检查：包是 official 但里面塞了别人的 private 条目，
	// 等于绕过可见性后门。看不见的条目静默剔除（并保持顺序）。
	return s.loadBundle(ctx, pack, func(visibility string, teamID *int64, authorID int64) bool {
		return viewer.CanRead(visibility, teamID, authorID)
	})
}

// loadBundle 按包装配三段条目。allow 决定某条成员条目是否随包下发。
//
// 审核路径传 allowAll：待审包里的条目是投稿人自己的私有条目，审核人按定义看不见，
// 但"审这份投稿"必须能读全文——否则待审区里只有标题，没法审。
func (s *SkillLibraryService) loadBundle(ctx context.Context, pack *SkillPack, allow func(visibility string, teamID *int64, authorID int64) bool) (*SkillPackBundle, error) {
	items, err := s.repo.ListPackItems(ctx, pack.ID)
	if err != nil {
		return nil, err
	}
	skillIDs := make([]string, 0, len(items))
	presetIDs := make([]string, 0, len(items))
	workflowIDs := make([]string, 0, len(items))
	for _, item := range items {
		switch item.ItemType {
		case domain.SkillPackItemSkill:
			skillIDs = append(skillIDs, item.ItemID)
		case domain.SkillPackItemPreset:
			presetIDs = append(presetIDs, item.ItemID)
		case domain.SkillPackItemWorkflow:
			workflowIDs = append(workflowIDs, item.ItemID)
		}
	}
	skills, err := s.repo.GetDefinitionsByIDs(ctx, skillIDs)
	if err != nil {
		return nil, err
	}
	presets, err := s.repo.GetPresetsByIDs(ctx, presetIDs)
	if err != nil {
		return nil, err
	}
	workflows, err := s.repo.GetWorkflowsByIDs(ctx, workflowIDs)
	if err != nil {
		return nil, err
	}
	return &SkillPackBundle{
		Pack:      pack,
		Skills:    filterDefinitions(skills, allow),
		Presets:   filterPresets(presets, allow),
		Workflows: filterWorkflows(workflows, allow),
	}, nil
}

func filterDefinitions(in []*SkillDefinition, allow func(string, *int64, int64) bool) []*SkillDefinition {
	out := make([]*SkillDefinition, 0, len(in))
	for _, entry := range in {
		if allow(entry.Visibility, entry.TeamID, entry.AuthorUserID) {
			out = append(out, entry)
		}
	}
	return out
}

func filterPresets(in []*SkillPreset, allow func(string, *int64, int64) bool) []*SkillPreset {
	out := make([]*SkillPreset, 0, len(in))
	for _, entry := range in {
		if allow(entry.Visibility, entry.TeamID, entry.AuthorUserID) {
			out = append(out, entry)
		}
	}
	return out
}

func filterWorkflows(in []*SkillWorkflow, allow func(string, *int64, int64) bool) []*SkillWorkflow {
	out := make([]*SkillWorkflow, 0, len(in))
	for _, entry := range in {
		if allow(entry.Visibility, entry.TeamID, entry.AuthorUserID) {
			out = append(out, entry)
		}
	}
	return out
}

// presetHash / workflowHash：结构化字段先序列化再进哈希。
//
// 用 encoding/json 而不是手拼字符串：map[string]string 与 []any（节点/连线）在 Go 里
// 序列化时键名有序，同一内容多次计算结果相同；手拼则要自己保证键序，迟早出错。
func presetHash(slug, name, text, category string, fields map[string]string) (string, error) {
	encodedFields, err := json.Marshal(fields)
	if err != nil {
		return "", fmt.Errorf("提示词字段无法序列化: %w", err)
	}
	return domain.SkillContentHash(slug, name, text, category, string(encodedFields)), nil
}

func workflowHash(slug, name, description string, nodes, edges []any) (string, error) {
	encodedNodes, err := json.Marshal(nodes)
	if err != nil {
		return "", fmt.Errorf("工作流节点无法序列化: %w", err)
	}
	encodedEdges, err := json.Marshal(edges)
	if err != nil {
		return "", fmt.Errorf("工作流连线无法序列化: %w", err)
	}
	if len(encodedNodes)+len(encodedEdges) > domain.MaxSkillWorkflowBytes {
		return "", fmt.Errorf("工作流内容超过 %d 字节上限", domain.MaxSkillWorkflowBytes)
	}
	return domain.SkillContentHash(slug, name, description, string(encodedNodes), string(encodedEdges)), nil
}
