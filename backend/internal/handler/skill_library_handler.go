package handler

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// SkillLibraryHandler 提供云端技能库端点。
//
// 响应形状刻意贴近本地 `skill-pack.ts` 的条目类型（skills / prompts / workflows），
// 让插件拿到就能直接喂 buildSkillPack：包 JSON 与 checksum 都由插件现算，
// 云端只负责"存条目 + 按可见性发条目"。
//
// 面板前缀 /api/v1/skills/*，需登录（jwtAuth）。
type SkillLibraryHandler struct {
	library     *service.SkillLibraryService
	teamService service.TeamService
}

// NewSkillLibraryHandler 构造。
func NewSkillLibraryHandler(library *service.SkillLibraryService, teamService service.TeamService) *SkillLibraryHandler {
	return &SkillLibraryHandler{library: library, teamService: teamService}
}

// writeSkillError 把 service 错误映射成 `{error:{code,message}}`。
//
// 可见性越界一律 404 而不是 403：403 等于告诉枚举者"这个 id 存在"。
func writeSkillError(c *gin.Context, err error) {
	var forbidden *service.SkillForbiddenError
	switch {
	case errors.As(err, &forbidden):
		c.JSON(http.StatusForbidden, gin.H{"error": gin.H{"code": "FORBIDDEN", "message": forbidden.Message}})
	case errors.Is(err, service.ErrSkillEntryNotFound), errors.Is(err, service.ErrSkillPackNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": gin.H{"code": "NOT_FOUND", "message": err.Error()}})
	case errors.Is(err, service.ErrSkillEntryConflict):
		c.JSON(http.StatusConflict, gin.H{"error": gin.H{
			"code": "CONFLICT", "message": "同 slug + 版本已存在；覆盖请显式声明 overwrite",
		}})
	default:
		// 校验类错误（长度超限、枚举不合法）在 service 里都是 fmt.Errorf，
		// 这里按 422 返回并把原文带给调用方——插件要能告诉用户"哪一条被拒"。
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": gin.H{"code": "INVALID_INPUT", "message": err.Error()}})
	}
}

// viewer 从登录态还原出"谁在看"：userID + 是否管理员 + 我加入的团队。
func (h *SkillLibraryHandler) viewer(c *gin.Context) (service.SkillViewer, bool) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok || subject.UserID <= 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"error": gin.H{
			"code": "UNAUTHORIZED", "message": "需要先登录 www.threevideo.com",
		}})
		return service.SkillViewer{}, false
	}
	out := service.SkillViewer{UserID: subject.UserID}
	if role, ok := middleware.GetUserRoleFromContext(c); ok && role == domain.RoleAdmin {
		out.IsAdmin = true
	}
	if h.teamService != nil {
		if teams, err := h.teamService.ListTeams(c.Request.Context(), subject.UserID); err == nil {
			ids := make([]int64, 0, len(teams))
			for _, team := range teams {
				ids = append(ids, team.ID)
			}
			out.TeamIDs = ids
		}
	}
	return out, true
}

// filterFromQuery 解析列表过滤参数（kind / visibility / label / limit）。
func filterFromQuery(c *gin.Context) service.SkillEntryFilter {
	filter := service.SkillEntryFilter{
		Kind:       strings.TrimSpace(c.Query("kind")),
		Visibility: strings.TrimSpace(c.Query("visibility")),
	}
	if raw := c.Query("limit"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			filter.Limit = parsed
		}
	}
	for _, label := range c.QueryArray("label") {
		if trimmed := strings.TrimSpace(label); trimmed != "" {
			filter.Labels = append(filter.Labels, trimmed)
		}
	}
	return filter
}

// entryView 是技能的对外形状，字段名与本地 SkillPackSkillEntry 一致
// （id 取 slug：本地包里的条目 id 就是 slug，不是 uuid）。
type skillEntryView struct {
	Kind         string   `json:"kind"`
	ID           string   `json:"id"`
	Slug         string   `json:"slug"`
	Name         string   `json:"name"`
	Description  string   `json:"description"`
	Prompt       string   `json:"prompt"`
	Version      string   `json:"version"`
	Visibility   string   `json:"visibility"`
	TeamID       *int64   `json:"teamId,omitempty"`
	Origin       string   `json:"origin"`
	SourceURL    string   `json:"sourceUrl,omitempty"`
	Labels       []string `json:"labels,omitempty"`
	ContentHash  string   `json:"contentSha256"`
	AuthorUserID int64    `json:"authorUserId"`
	UpdatedAt    string   `json:"updatedAt"`
}

func definitionView(entry *service.SkillDefinition) skillEntryView {
	return skillEntryView{
		Kind:         entry.Kind,
		ID:           entry.Slug,
		Slug:         entry.Slug,
		Name:         entry.Name,
		Description:  entry.Description,
		Prompt:       entry.Prompt,
		Version:      entry.Version,
		Visibility:   entry.Visibility,
		TeamID:       entry.TeamID,
		Origin:       entry.Origin,
		SourceURL:    derefString(entry.SourceURL),
		Labels:       entry.Labels,
		ContentHash:  entry.ContentSHA256,
		AuthorUserID: entry.AuthorUserID,
		UpdatedAt:    entry.UpdatedAt.UTC().Format("2006-01-02T15:04:05Z07:00"),
	}
}

func presetView(entry *service.SkillPreset) gin.H {
	view := gin.H{
		"field":         "preset",
		"id":            entry.Slug,
		"slug":          entry.Slug,
		"name":          entry.Name,
		"text":          entry.Text,
		"version":       entry.Version,
		"visibility":    entry.Visibility,
		"teamId":        entry.TeamID,
		"origin":        entry.Origin,
		"sourceUrl":     derefString(entry.SourceURL),
		"labels":        entry.Labels,
		"contentSha256": entry.ContentSHA256,
		"authorUserId":  entry.AuthorUserID,
		"updatedAt":     entry.UpdatedAt.UTC().Format("2006-01-02T15:04:05Z07:00"),
	}
	// category / fields 为空时**不下发**：本地 tryPrompt 遇到 fields: null 会直接判
	// "必须是字符串到字符串的对象"并拒收整条，空值必须省略而不是给 null。
	if category := derefString(entry.Category); category != "" {
		view["category"] = category
	}
	if len(entry.Fields) > 0 {
		view["fields"] = entry.Fields
	}
	return view
}

func workflowView(entry *service.SkillWorkflow) gin.H {
	// nodes / edges 必须是数组（本地 tryWorkflow 没有数组就拒收），nil 一律补空数组。
	nodes := entry.Nodes
	if nodes == nil {
		nodes = []any{}
	}
	edges := entry.Edges
	if edges == nil {
		edges = []any{}
	}
	return gin.H{
		"field":         "workflow",
		"id":            entry.Slug,
		"slug":          entry.Slug,
		"name":          entry.Name,
		"description":   entry.Description,
		"nodes":         nodes,
		"edges":         edges,
		"version":       entry.Version,
		"visibility":    entry.Visibility,
		"teamId":        entry.TeamID,
		"origin":        entry.Origin,
		"sourceUrl":     derefString(entry.SourceURL),
		"labels":        entry.Labels,
		"contentSha256": entry.ContentSHA256,
		"authorUserId":  entry.AuthorUserID,
		"updatedAt":     entry.UpdatedAt.UTC().Format("2006-01-02T15:04:05Z07:00"),
	}
}

func packView(entry *service.SkillPack) gin.H {
	return gin.H{
		"id":           entry.ID,
		"slug":         entry.Slug,
		"name":         entry.Name,
		"description":  entry.Description,
		"version":      entry.Version,
		"visibility":   entry.Visibility,
		"teamId":       entry.TeamID,
		"origin":       entry.Origin,
		"labels":       entry.Labels,
		"authorUserId": entry.AuthorUserID,
		"updatedAt":    entry.UpdatedAt.UTC().Format("2006-01-02T15:04:05Z07:00"),
	}
}

func derefString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

// ListDefinitions 列出可见技能。
// GET /api/v1/skills/definitions
func (h *SkillLibraryHandler) ListDefinitions(c *gin.Context) {
	viewer, ok := h.viewer(c)
	if !ok {
		return
	}
	entries, err := h.library.ListDefinitions(c.Request.Context(), viewer, filterFromQuery(c))
	if err != nil {
		writeSkillError(c, err)
		return
	}
	items := make([]skillEntryView, 0, len(entries))
	for _, entry := range entries {
		items = append(items, definitionView(entry))
	}
	c.JSON(http.StatusOK, gin.H{"skills": items, "total": len(items)})
}

// ListPresets 列出可见提示词。
// GET /api/v1/skills/presets
func (h *SkillLibraryHandler) ListPresets(c *gin.Context) {
	viewer, ok := h.viewer(c)
	if !ok {
		return
	}
	entries, err := h.library.ListPresets(c.Request.Context(), viewer, filterFromQuery(c))
	if err != nil {
		writeSkillError(c, err)
		return
	}
	items := make([]gin.H, 0, len(entries))
	for _, entry := range entries {
		items = append(items, presetView(entry))
	}
	c.JSON(http.StatusOK, gin.H{"prompts": items, "total": len(items)})
}

// ListWorkflows 列出可见工作流模板。
// GET /api/v1/skills/workflows
func (h *SkillLibraryHandler) ListWorkflows(c *gin.Context) {
	viewer, ok := h.viewer(c)
	if !ok {
		return
	}
	entries, err := h.library.ListWorkflows(c.Request.Context(), viewer, filterFromQuery(c))
	if err != nil {
		writeSkillError(c, err)
		return
	}
	items := make([]gin.H, 0, len(entries))
	for _, entry := range entries {
		items = append(items, workflowView(entry))
	}
	c.JSON(http.StatusOK, gin.H{"workflows": items, "total": len(items)})
}

// ListPacks 列出可见包。
// GET /api/v1/skills/packs
func (h *SkillLibraryHandler) ListPacks(c *gin.Context) {
	viewer, ok := h.viewer(c)
	if !ok {
		return
	}
	entries, err := h.library.ListPacks(c.Request.Context(), viewer, filterFromQuery(c))
	if err != nil {
		writeSkillError(c, err)
		return
	}
	items := make([]gin.H, 0, len(entries))
	for _, entry := range entries {
		items = append(items, packView(entry))
	}
	c.JSON(http.StatusOK, gin.H{"packs": items, "total": len(items)})
}

// GetPack 返回一份包的全部原料，供插件拼 skill-pack。
//
// 响应形状对齐 buildSkillPack 的入参：{name, version, skills, prompts, workflows}。
// 包里已被删除或不可见的成员会被静默剔除（service 层做），所以 counts 可能
// 小于当初装配的数量——插件按实际条目导入即可。
//
// GET /api/v1/skills/packs/:id
func (h *SkillLibraryHandler) GetPack(c *gin.Context) {
	viewer, ok := h.viewer(c)
	if !ok {
		return
	}
	id := strings.TrimSpace(c.Param("id"))
	if id == "" {
		c.JSON(http.StatusNotFound, gin.H{"error": gin.H{"code": "NOT_FOUND", "message": "缺少包 id"}})
		return
	}
	// :id 既接受 slug（带 ?version=）也接受 uuid：面板里点的是 slug，脚本里可能用 uuid。
	var (
		bundle *service.SkillPackBundle
		err    error
	)
	if version := strings.TrimSpace(c.Query("version")); version != "" || !looksLikeUUID(id) {
		bundle, err = h.library.GetPack(c.Request.Context(), viewer, id, version)
	} else {
		bundle, err = h.library.GetPackByID(c.Request.Context(), viewer, id)
	}
	if err != nil {
		writeSkillError(c, err)
		return
	}

	skills := make([]skillEntryView, 0, len(bundle.Skills))
	for _, entry := range bundle.Skills {
		skills = append(skills, definitionView(entry))
	}
	prompts := make([]gin.H, 0, len(bundle.Presets))
	for _, entry := range bundle.Presets {
		prompts = append(prompts, presetView(entry))
	}
	workflows := make([]gin.H, 0, len(bundle.Workflows))
	for _, entry := range bundle.Workflows {
		workflows = append(workflows, workflowView(entry))
	}

	c.JSON(http.StatusOK, gin.H{
		"pack":      packView(bundle.Pack),
		"name":      bundle.Pack.Name,
		"version":   bundle.Pack.Version,
		"skills":    skills,
		"prompts":   prompts,
		"workflows": workflows,
		"counts": gin.H{
			"skills":    len(skills),
			"prompts":   len(prompts),
			"workflows": len(workflows),
		},
	})
}

// looksLikeUUID 粗判 id 形状（36 位含连字符）。不做严格校验：
// 真正的区分标准是"带了 version 参数就当 slug 查"。
func looksLikeUUID(id string) bool {
	if len(id) != 36 {
		return false
	}
	for i, r := range id {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if r != '-' {
				return false
			}
			continue
		}
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') && (r < 'A' || r > 'F') {
			return false
		}
	}
	return true
}

// ---- 订阅与同步（B4）--------------------------------------------------------

// subscriptionView 是一条订阅的对外形状。
//
// 清单里不放包内容：907 条官方技能全量下发会让面板每次都拉十几 MB。
// 插件拿 version + fingerprint 就能判断"要不要重新导入"，要内容再取 /packs/:id。
func subscriptionView(state *service.SkillSubscriptionState) gin.H {
	sub := state.Subscription
	view := gin.H{
		"packSlug":   sub.PackSlug,
		"available":  state.Available,
		"subscribed": true,
	}
	if !state.Available || state.Pack == nil {
		// 包已删除或对我不可见：只回 slug，不回名字与内容——名字也可能来自
		// 我已经看不到的那份条目。记录本身保留，让用户知道"订的东西没了"。
		return view
	}
	view["packId"] = state.Pack.ID
	view["name"] = state.Pack.Name
	view["version"] = state.Pack.Version
	view["visibility"] = state.Pack.Visibility
	view["teamId"] = state.Pack.TeamID
	view["fingerprint"] = state.Fingerprint
	view["counts"] = gin.H{
		"skills":    state.Counts.Skills,
		"prompts":   state.Counts.Prompts,
		"workflows": state.Counts.Workflows,
	}
	view["outdated"] = state.Outdated
	// 订阅时锁定的版本；空表示跟随最新（面板显示"跟随最新"）。
	view["lockedVersion"] = sub.Version
	if !sub.UpdatedAt.IsZero() {
		view["subscribedAt"] = sub.UpdatedAt.UTC().Format("2006-01-02T15:04:05Z07:00")
	}
	return view
}

// Subscribe 订阅 / 取消订阅一个包（幂等）。
//
// POST /api/v1/skills/subscribe
// body: {"packSlug":"official-basic","version":"1.0","subscribed":true}
//
// subscribed 省略时按 true 处理；false 等价于取消订阅。
func (h *SkillLibraryHandler) Subscribe(c *gin.Context) {
	viewer, ok := h.viewer(c)
	if !ok {
		return
	}
	var body service.SubscribeInput
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": gin.H{
			"code": "INVALID_INPUT", "message": "请求体需要 JSON：{\"packSlug\":\"...\"}",
		}})
		return
	}
	state, err := h.library.Subscribe(c.Request.Context(), viewer, &body)
	if err != nil {
		writeSkillError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"subscription": subscriptionView(state)})
}

// Sync 返回我的订阅清单（云端当前版本 + 内容指纹），供插件判断是否需要更新。
//
// GET /api/v1/skills/sync
func (h *SkillLibraryHandler) Sync(c *gin.Context) {
	viewer, ok := h.viewer(c)
	if !ok {
		return
	}
	result, err := h.library.Sync(c.Request.Context(), viewer)
	if err != nil {
		writeSkillError(c, err)
		return
	}
	items := make([]gin.H, 0, len(result.Items))
	for _, state := range result.Items {
		items = append(items, subscriptionView(state))
	}
	c.JSON(http.StatusOK, gin.H{
		"subscriptions": items,
		"unavailable":   result.Unavailable,
		"total":         len(items),
	})
}
