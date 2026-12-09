package repository

import (
	"context"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/predicate"
	"github.com/Wei-Shaw/sub2api/ent/skilldefinition"
	"github.com/Wei-Shaw/sub2api/ent/skillpack"
	"github.com/Wei-Shaw/sub2api/ent/skillpackitem"
	"github.com/Wei-Shaw/sub2api/ent/skillpreset"
	"github.com/Wei-Shaw/sub2api/ent/skillsubscription"
	"github.com/Wei-Shaw/sub2api/ent/skillworkflow"
	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

// skillLibraryRepository 实现 service.SkillLibraryRepository。
//
// 可见性过滤全部落在 SQL 的 WHERE 里（而不是查出来再在 Go 里筛）：跨团队直查必须
// 在库里就是"没这行"，否则一旦有人加了不经过 service 的调用就会漏。
type skillLibraryRepository struct {
	client *dbent.Client
}

var _ service.SkillLibraryRepository = (*skillLibraryRepository)(nil)

// NewSkillLibraryRepository 构造。
func NewSkillLibraryRepository(client *dbent.Client) service.SkillLibraryRepository {
	return &skillLibraryRepository{client: client}
}

// visibleDefinitions 生成"我能看的技能"谓词：official ∪ 我的团队 ∪ 我自己的私有。
func visibleDefinitions(viewer service.SkillViewer) predicate.SkillDefinition {
	ors := []predicate.SkillDefinition{
		skilldefinition.VisibilityEQ(domain.SkillVisibilityOfficial),
	}
	if len(viewer.TeamIDs) > 0 {
		ors = append(ors, skilldefinition.And(
			skilldefinition.VisibilityEQ(domain.SkillVisibilityTeam),
			skilldefinition.TeamIDIn(viewer.TeamIDs...),
		))
	}
	ors = append(ors, skilldefinition.And(
		skilldefinition.VisibilityEQ(domain.SkillVisibilityPrivate),
		skilldefinition.AuthorUserID(viewer.UserID),
	))
	return skilldefinition.Or(ors...)
}

func visiblePresets(viewer service.SkillViewer) predicate.SkillPreset {
	ors := []predicate.SkillPreset{
		skillpreset.VisibilityEQ(domain.SkillVisibilityOfficial),
	}
	if len(viewer.TeamIDs) > 0 {
		ors = append(ors, skillpreset.And(
			skillpreset.VisibilityEQ(domain.SkillVisibilityTeam),
			skillpreset.TeamIDIn(viewer.TeamIDs...),
		))
	}
	ors = append(ors, skillpreset.And(
		skillpreset.VisibilityEQ(domain.SkillVisibilityPrivate),
		skillpreset.AuthorUserID(viewer.UserID),
	))
	return skillpreset.Or(ors...)
}

func visibleWorkflows(viewer service.SkillViewer) predicate.SkillWorkflow {
	ors := []predicate.SkillWorkflow{
		skillworkflow.VisibilityEQ(domain.SkillVisibilityOfficial),
	}
	if len(viewer.TeamIDs) > 0 {
		ors = append(ors, skillworkflow.And(
			skillworkflow.VisibilityEQ(domain.SkillVisibilityTeam),
			skillworkflow.TeamIDIn(viewer.TeamIDs...),
		))
	}
	ors = append(ors, skillworkflow.And(
		skillworkflow.VisibilityEQ(domain.SkillVisibilityPrivate),
		skillworkflow.AuthorUserID(viewer.UserID),
	))
	return skillworkflow.Or(ors...)
}

func visiblePacks(viewer service.SkillViewer) predicate.SkillPack {
	ors := []predicate.SkillPack{
		skillpack.VisibilityEQ(domain.SkillVisibilityOfficial),
	}
	if len(viewer.TeamIDs) > 0 {
		ors = append(ors, skillpack.And(
			skillpack.VisibilityEQ(domain.SkillVisibilityTeam),
			skillpack.TeamIDIn(viewer.TeamIDs...),
		))
	}
	ors = append(ors, skillpack.And(
		skillpack.VisibilityEQ(domain.SkillVisibilityPrivate),
		skillpack.AuthorUserID(viewer.UserID),
	))
	return skillpack.Or(ors...)
}

// matchesLabels 判断条目是否**全部**命中要求的标签（AND 语义）。
func matchesLabels(entryLabels []string, wanted []string) bool {
	if len(wanted) == 0 {
		return true
	}
	have := make(map[string]struct{}, len(entryLabels))
	for _, label := range entryLabels {
		have[label] = struct{}{}
	}
	for _, label := range wanted {
		if _, ok := have[label]; !ok {
			return false
		}
	}
	return true
}

func (r *skillLibraryRepository) ListDefinitions(ctx context.Context, viewer service.SkillViewer, filter service.SkillEntryFilter) ([]*service.SkillDefinition, error) {
	client := clientFromContext(ctx, r.client)
	query := client.SkillDefinition.Query().Where(visibleDefinitions(viewer))
	if filter.Kind != "" {
		query = query.Where(skilldefinition.KindEQ(filter.Kind))
	}
	if filter.Visibility != "" {
		query = query.Where(skilldefinition.Visibility(filter.Visibility))
	}
	query = query.Order(dbent.Asc(skilldefinition.FieldKind), dbent.Asc(skilldefinition.FieldSlug), dbent.Desc(skilldefinition.FieldUpdatedAt))
	if filter.Limit > 0 {
		query = query.Limit(filter.Limit)
	}
	entities, err := query.All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*service.SkillDefinition, 0, len(entities))
	for _, entity := range entities {
		entry := definitionFromEnt(entity)
		if !matchesLabels(entry.Labels, filter.Labels) {
			continue
		}
		out = append(out, entry)
	}
	return out, nil
}

func (r *skillLibraryRepository) ListPresets(ctx context.Context, viewer service.SkillViewer, filter service.SkillEntryFilter) ([]*service.SkillPreset, error) {
	client := clientFromContext(ctx, r.client)
	query := client.SkillPreset.Query().Where(visiblePresets(viewer))
	if filter.Visibility != "" {
		query = query.Where(skillpreset.Visibility(filter.Visibility))
	}
	query = query.Order(dbent.Asc(skillpreset.FieldSlug), dbent.Desc(skillpreset.FieldUpdatedAt))
	if filter.Limit > 0 {
		query = query.Limit(filter.Limit)
	}
	entities, err := query.All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*service.SkillPreset, 0, len(entities))
	for _, entity := range entities {
		entry := presetFromEnt(entity)
		if !matchesLabels(entry.Labels, filter.Labels) {
			continue
		}
		out = append(out, entry)
	}
	return out, nil
}

func (r *skillLibraryRepository) ListWorkflows(ctx context.Context, viewer service.SkillViewer, filter service.SkillEntryFilter) ([]*service.SkillWorkflow, error) {
	client := clientFromContext(ctx, r.client)
	query := client.SkillWorkflow.Query().Where(visibleWorkflows(viewer))
	if filter.Visibility != "" {
		query = query.Where(skillworkflow.Visibility(filter.Visibility))
	}
	query = query.Order(dbent.Asc(skillworkflow.FieldSlug), dbent.Desc(skillworkflow.FieldUpdatedAt))
	if filter.Limit > 0 {
		query = query.Limit(filter.Limit)
	}
	entities, err := query.All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*service.SkillWorkflow, 0, len(entities))
	for _, entity := range entities {
		entry := workflowFromEnt(entity)
		if !matchesLabels(entry.Labels, filter.Labels) {
			continue
		}
		out = append(out, entry)
	}
	return out, nil
}

func (r *skillLibraryRepository) ListPacks(ctx context.Context, viewer service.SkillViewer, filter service.SkillEntryFilter) ([]*service.SkillPack, error) {
	client := clientFromContext(ctx, r.client)
	query := client.SkillPack.Query().Where(visiblePacks(viewer))
	if filter.Visibility != "" {
		query = query.Where(skillpack.Visibility(filter.Visibility))
	}
	query = query.Order(dbent.Asc(skillpack.FieldSlug), dbent.Desc(skillpack.FieldUpdatedAt))
	if filter.Limit > 0 {
		query = query.Limit(filter.Limit)
	}
	entities, err := query.All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*service.SkillPack, 0, len(entities))
	for _, entity := range entities {
		entry := packFromEnt(entity)
		if !matchesLabels(entry.Labels, filter.Labels) {
			continue
		}
		out = append(out, entry)
	}
	return out, nil
}

func (r *skillLibraryRepository) GetDefinitionBySlugVersion(ctx context.Context, kind, slug, version string) (*service.SkillDefinition, error) {
	client := clientFromContext(ctx, r.client)
	query := client.SkillDefinition.Query().Where(skilldefinition.SlugEQ(slug), skilldefinition.VersionEQ(version))
	if kind != "" {
		query = query.Where(skilldefinition.KindEQ(kind))
	}
	entity, err := query.First(ctx)
	if err != nil {
		if dbent.IsNotFound(err) {
			return nil, service.ErrSkillEntryNotFound
		}
		return nil, err
	}
	return definitionFromEnt(entity), nil
}

func (r *skillLibraryRepository) GetPresetBySlugVersion(ctx context.Context, slug, version string) (*service.SkillPreset, error) {
	client := clientFromContext(ctx, r.client)
	entity, err := client.SkillPreset.Query().
		Where(skillpreset.SlugEQ(slug), skillpreset.VersionEQ(version)).
		First(ctx)
	if err != nil {
		if dbent.IsNotFound(err) {
			return nil, service.ErrSkillEntryNotFound
		}
		return nil, err
	}
	return presetFromEnt(entity), nil
}

func (r *skillLibraryRepository) GetWorkflowBySlugVersion(ctx context.Context, slug, version string) (*service.SkillWorkflow, error) {
	client := clientFromContext(ctx, r.client)
	entity, err := client.SkillWorkflow.Query().
		Where(skillworkflow.SlugEQ(slug), skillworkflow.VersionEQ(version)).
		First(ctx)
	if err != nil {
		if dbent.IsNotFound(err) {
			return nil, service.ErrSkillEntryNotFound
		}
		return nil, err
	}
	return workflowFromEnt(entity), nil
}

func (r *skillLibraryRepository) GetPackBySlugVersion(ctx context.Context, slug, version string) (*service.SkillPack, error) {
	client := clientFromContext(ctx, r.client)
	entity, err := client.SkillPack.Query().
		Where(skillpack.SlugEQ(slug), skillpack.VersionEQ(version)).
		First(ctx)
	if err != nil {
		if dbent.IsNotFound(err) {
			return nil, service.ErrSkillPackNotFound
		}
		return nil, err
	}
	return packFromEnt(entity), nil
}

func (r *skillLibraryRepository) GetPackByID(ctx context.Context, id string) (*service.SkillPack, error) {
	client := clientFromContext(ctx, r.client)
	entity, err := client.SkillPack.Get(ctx, id)
	if err != nil {
		if dbent.IsNotFound(err) {
			return nil, service.ErrSkillPackNotFound
		}
		return nil, err
	}
	return packFromEnt(entity), nil
}

// Latest*BySlug：按 updated_at 取最新一条。"当前内容"就是最近更新的那份，
// 不按 version 字典序排（"1.10" < "1.9" 会排错，语义化版本比较不该在这里实现）。
func (r *skillLibraryRepository) LatestDefinitionBySlug(ctx context.Context, slug string) (*service.SkillDefinition, error) {
	client := clientFromContext(ctx, r.client)
	entity, err := client.SkillDefinition.Query().
		Where(skilldefinition.SlugEQ(slug)).
		Order(dbent.Desc(skilldefinition.FieldUpdatedAt)).
		First(ctx)
	if err != nil {
		if dbent.IsNotFound(err) {
			return nil, service.ErrSkillEntryNotFound
		}
		return nil, err
	}
	return definitionFromEnt(entity), nil
}

func (r *skillLibraryRepository) LatestPresetBySlug(ctx context.Context, slug string) (*service.SkillPreset, error) {
	client := clientFromContext(ctx, r.client)
	entity, err := client.SkillPreset.Query().
		Where(skillpreset.SlugEQ(slug)).
		Order(dbent.Desc(skillpreset.FieldUpdatedAt)).
		First(ctx)
	if err != nil {
		if dbent.IsNotFound(err) {
			return nil, service.ErrSkillEntryNotFound
		}
		return nil, err
	}
	return presetFromEnt(entity), nil
}

func (r *skillLibraryRepository) LatestWorkflowBySlug(ctx context.Context, slug string) (*service.SkillWorkflow, error) {
	client := clientFromContext(ctx, r.client)
	entity, err := client.SkillWorkflow.Query().
		Where(skillworkflow.SlugEQ(slug)).
		Order(dbent.Desc(skillworkflow.FieldUpdatedAt)).
		First(ctx)
	if err != nil {
		if dbent.IsNotFound(err) {
			return nil, service.ErrSkillEntryNotFound
		}
		return nil, err
	}
	return workflowFromEnt(entity), nil
}

func (r *skillLibraryRepository) CreateDefinition(ctx context.Context, in *service.SkillDefinition) error {
	client := clientFromContext(ctx, r.client)
	_, err := client.SkillDefinition.Create().
		SetID(in.ID).
		SetSlug(in.Slug).
		SetKind(in.Kind).
		SetName(in.Name).
		SetDescription(in.Description).
		SetPrompt(in.Prompt).
		SetVersion(in.Version).
		SetContentSha256(in.ContentSHA256).
		SetVisibility(in.Visibility).
		SetNillableTeamID(in.TeamID).
		SetAuthorUserID(in.AuthorUserID).
		SetOrigin(in.Origin).
		SetNillableSourceURL(in.SourceURL).
		SetLabels(in.Labels).
		Save(ctx)
	return err
}

func (r *skillLibraryRepository) UpdateDefinitionContent(ctx context.Context, id, name, description, prompt, hash string) error {
	client := clientFromContext(ctx, r.client)
	_, err := client.SkillDefinition.UpdateOneID(id).
		SetName(name).
		SetDescription(description).
		SetPrompt(prompt).
		SetContentSha256(hash).
		Save(ctx)
	return err
}

func (r *skillLibraryRepository) DeleteDefinition(ctx context.Context, id string) error {
	client := clientFromContext(ctx, r.client)
	return client.SkillDefinition.DeleteOneID(id).Exec(ctx)
}

func (r *skillLibraryRepository) CreatePreset(ctx context.Context, in *service.SkillPreset) error {
	client := clientFromContext(ctx, r.client)
	_, err := client.SkillPreset.Create().
		SetID(in.ID).
		SetSlug(in.Slug).
		SetName(in.Name).
		SetText(in.Text).
		SetNillableCategory(in.Category).
		SetFields(in.Fields).
		SetVersion(in.Version).
		SetContentSha256(in.ContentSHA256).
		SetVisibility(in.Visibility).
		SetNillableTeamID(in.TeamID).
		SetAuthorUserID(in.AuthorUserID).
		SetOrigin(in.Origin).
		SetNillableSourceURL(in.SourceURL).
		SetLabels(in.Labels).
		Save(ctx)
	return err
}

func (r *skillLibraryRepository) UpdatePresetContent(ctx context.Context, id, name, text string, category *string, fields map[string]string, hash string) error {
	client := clientFromContext(ctx, r.client)
	_, err := client.SkillPreset.UpdateOneID(id).
		SetName(name).
		SetText(text).
		SetNillableCategory(category).
		SetFields(fields).
		SetContentSha256(hash).
		Save(ctx)
	return err
}

func (r *skillLibraryRepository) DeletePreset(ctx context.Context, id string) error {
	client := clientFromContext(ctx, r.client)
	return client.SkillPreset.DeleteOneID(id).Exec(ctx)
}

func (r *skillLibraryRepository) CreateWorkflow(ctx context.Context, in *service.SkillWorkflow) error {
	client := clientFromContext(ctx, r.client)
	_, err := client.SkillWorkflow.Create().
		SetID(in.ID).
		SetSlug(in.Slug).
		SetName(in.Name).
		SetDescription(in.Description).
		SetNodes(in.Nodes).
		SetEdges(in.Edges).
		SetVersion(in.Version).
		SetContentSha256(in.ContentSHA256).
		SetVisibility(in.Visibility).
		SetNillableTeamID(in.TeamID).
		SetAuthorUserID(in.AuthorUserID).
		SetOrigin(in.Origin).
		SetNillableSourceURL(in.SourceURL).
		SetLabels(in.Labels).
		Save(ctx)
	return err
}

func (r *skillLibraryRepository) UpdateWorkflowContent(ctx context.Context, id, name, description string, nodes, edges []any, hash string) error {
	client := clientFromContext(ctx, r.client)
	_, err := client.SkillWorkflow.UpdateOneID(id).
		SetName(name).
		SetDescription(description).
		SetNodes(nodes).
		SetEdges(edges).
		SetContentSha256(hash).
		Save(ctx)
	return err
}

func (r *skillLibraryRepository) DeleteWorkflow(ctx context.Context, id string) error {
	client := clientFromContext(ctx, r.client)
	return client.SkillWorkflow.DeleteOneID(id).Exec(ctx)
}

func (r *skillLibraryRepository) CreatePack(ctx context.Context, in *service.SkillPack) error {
	client := clientFromContext(ctx, r.client)
	status := in.Status
	if status == "" {
		status = domain.SkillPackStatusApproved
	}
	_, err := client.SkillPack.Create().
		SetID(in.ID).
		SetSlug(in.Slug).
		SetName(in.Name).
		SetDescription(in.Description).
		SetVersion(in.Version).
		SetVisibility(in.Visibility).
		SetNillableTeamID(in.TeamID).
		SetAuthorUserID(in.AuthorUserID).
		SetOrigin(in.Origin).
		SetLabels(in.Labels).
		SetStatus(status).
		Save(ctx)
	return err
}

func (r *skillLibraryRepository) UpdatePackMeta(ctx context.Context, id, name, description string, labels []string) error {
	client := clientFromContext(ctx, r.client)
	_, err := client.SkillPack.UpdateOneID(id).
		SetName(name).
		SetDescription(description).
		SetLabels(labels).
		Save(ctx)
	return err
}

func (r *skillLibraryRepository) DeletePack(ctx context.Context, id string) error {
	client := clientFromContext(ctx, r.client)
	// 先清成员再删包：item 没有外键约束，留着就是孤儿行。
	if _, err := client.SkillPackItem.Delete().Where(skillpackitem.PackIDEQ(id)).Exec(ctx); err != nil {
		return err
	}
	return client.SkillPack.DeleteOneID(id).Exec(ctx)
}

func (r *skillLibraryRepository) ListPackItems(ctx context.Context, packID string) ([]*service.SkillPackItem, error) {
	client := clientFromContext(ctx, r.client)
	entities, err := client.SkillPackItem.Query().
		Where(skillpackitem.PackIDEQ(packID)).
		Order(dbent.Asc(skillpackitem.FieldSortOrder), dbent.Asc(skillpackitem.FieldItemID)).
		All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*service.SkillPackItem, 0, len(entities))
	for _, entity := range entities {
		out = append(out, &service.SkillPackItem{
			PackID:    entity.PackID,
			ItemType:  entity.ItemType,
			ItemID:    entity.ItemID,
			SortOrder: entity.SortOrder,
		})
	}
	return out, nil
}

// ReplacePackItems 用新集合整体替换成员关系。
//
// 整体替换而不是增量 diff：包成员的"顺序"是包的一部分，增量更新要判断插入位置，
// 逻辑一多就容易出现两行同 sort_order。删干净再插最简单也最不会错。
func (r *skillLibraryRepository) ReplacePackItems(ctx context.Context, packID string, items []*service.SkillPackItem) error {
	client := clientFromContext(ctx, r.client)
	if _, err := client.SkillPackItem.Delete().Where(skillpackitem.PackIDEQ(packID)).Exec(ctx); err != nil {
		return err
	}
	if len(items) == 0 {
		return nil
	}
	builders := make([]*dbent.SkillPackItemCreate, 0, len(items))
	for _, item := range items {
		builders = append(builders, client.SkillPackItem.Create().
			SetID(domain.NewSkillPackItemID()).
			SetPackID(packID).
			SetItemType(item.ItemType).
			SetItemID(item.ItemID).
			SetSortOrder(item.SortOrder))
	}
	return client.SkillPackItem.CreateBulk(builders...).Exec(ctx)
}

func (r *skillLibraryRepository) GetDefinitionsByIDs(ctx context.Context, ids []string) ([]*service.SkillDefinition, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	client := clientFromContext(ctx, r.client)
	entities, err := client.SkillDefinition.Query().Where(skilldefinition.IDIn(ids...)).All(ctx)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]*service.SkillDefinition, len(entities))
	for _, entity := range entities {
		byID[entity.ID] = definitionFromEnt(entity)
	}
	return orderByIDs(ids, byID), nil
}

func (r *skillLibraryRepository) GetPresetsByIDs(ctx context.Context, ids []string) ([]*service.SkillPreset, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	client := clientFromContext(ctx, r.client)
	entities, err := client.SkillPreset.Query().Where(skillpreset.IDIn(ids...)).All(ctx)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]*service.SkillPreset, len(entities))
	for _, entity := range entities {
		byID[entity.ID] = presetFromEnt(entity)
	}
	return orderByIDs(ids, byID), nil
}

func (r *skillLibraryRepository) GetWorkflowsByIDs(ctx context.Context, ids []string) ([]*service.SkillWorkflow, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	client := clientFromContext(ctx, r.client)
	entities, err := client.SkillWorkflow.Query().Where(skillworkflow.IDIn(ids...)).All(ctx)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]*service.SkillWorkflow, len(entities))
	for _, entity := range entities {
		byID[entity.ID] = workflowFromEnt(entity)
	}
	return orderByIDs(ids, byID), nil
}

func (r *skillLibraryRepository) GetPackItemsByItem(ctx context.Context, itemType, itemID string) ([]string, error) {
	client := clientFromContext(ctx, r.client)
	entities, err := client.SkillPackItem.Query().
		Where(skillpackitem.ItemTypeEQ(itemType), skillpackitem.ItemIDEQ(itemID)).
		All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(entities))
	for _, entity := range entities {
		out = append(out, entity.PackID)
	}
	return out, nil
}

// orderByIDs 按传入顺序重排：IN 查询不保证顺序，而包内顺序是包的内容。
// 泛型约束写成 any + 类型断言会丢类型，这里用三个具体实现的小泛型函数反而更短。
func orderByIDs[T any](ids []string, byID map[string]T) []T {
	out := make([]T, 0, len(ids))
	for _, id := range ids {
		if entry, ok := byID[id]; ok {
			out = append(out, entry)
		}
	}
	return out
}

func definitionFromEnt(entity *dbent.SkillDefinition) *service.SkillDefinition {
	return &service.SkillDefinition{
		ID:            entity.ID,
		Slug:          entity.Slug,
		Kind:          entity.Kind,
		Name:          entity.Name,
		Description:   entity.Description,
		Prompt:        entity.Prompt,
		Version:       entity.Version,
		ContentSHA256: entity.ContentSha256,
		Visibility:    entity.Visibility,
		TeamID:        entity.TeamID,
		AuthorUserID:  entity.AuthorUserID,
		Origin:        entity.Origin,
		SourceURL:     entity.SourceURL,
		Labels:        entity.Labels,
		CreatedAt:     entity.CreatedAt,
		UpdatedAt:     entity.UpdatedAt,
	}
}

func presetFromEnt(entity *dbent.SkillPreset) *service.SkillPreset {
	return &service.SkillPreset{
		ID:            entity.ID,
		Slug:          entity.Slug,
		Name:          entity.Name,
		Text:          entity.Text,
		Category:      entity.Category,
		Fields:        entity.Fields,
		Version:       entity.Version,
		ContentSHA256: entity.ContentSha256,
		Visibility:    entity.Visibility,
		TeamID:        entity.TeamID,
		AuthorUserID:  entity.AuthorUserID,
		Origin:        entity.Origin,
		SourceURL:     entity.SourceURL,
		Labels:        entity.Labels,
		CreatedAt:     entity.CreatedAt,
		UpdatedAt:     entity.UpdatedAt,
	}
}

func workflowFromEnt(entity *dbent.SkillWorkflow) *service.SkillWorkflow {
	return &service.SkillWorkflow{
		ID:            entity.ID,
		Slug:          entity.Slug,
		Name:          entity.Name,
		Description:   entity.Description,
		Nodes:         entity.Nodes,
		Edges:         entity.Edges,
		Version:       entity.Version,
		ContentSHA256: entity.ContentSha256,
		Visibility:    entity.Visibility,
		TeamID:        entity.TeamID,
		AuthorUserID:  entity.AuthorUserID,
		Origin:        entity.Origin,
		SourceURL:     entity.SourceURL,
		Labels:        entity.Labels,
		CreatedAt:     entity.CreatedAt,
		UpdatedAt:     entity.UpdatedAt,
	}
}

func packFromEnt(entity *dbent.SkillPack) *service.SkillPack {
	return &service.SkillPack{
		ID:           entity.ID,
		Slug:         entity.Slug,
		Name:         entity.Name,
		Description:  entity.Description,
		Version:      entity.Version,
		Visibility:   entity.Visibility,
		TeamID:       entity.TeamID,
		AuthorUserID: entity.AuthorUserID,
		Origin:       entity.Origin,
		Labels:       entity.Labels,
		Status:       entity.Status,
		ReviewNote:   entity.ReviewNote,
		ReviewedBy:   entity.ReviewedBy,
		ReviewedAt:   entity.ReviewedAt,
		CreatedAt:    entity.CreatedAt,
		UpdatedAt:    entity.UpdatedAt,
	}
}

// LatestPackBySlug 取该 slug 最近更新的那一版（与 Latest*BySlug 口径一致：
// 不按版本字符串排序，"1.10" < "1.9" 会排错，语义化版本比较不在这里做）。
func (r *skillLibraryRepository) LatestPackBySlug(ctx context.Context, slug string) (*service.SkillPack, error) {
	client := clientFromContext(ctx, r.client)
	entity, err := client.SkillPack.Query().
		Where(skillpack.SlugEQ(slug)).
		Order(dbent.Desc(skillpack.FieldUpdatedAt)).
		First(ctx)
	if err != nil {
		if dbent.IsNotFound(err) {
			return nil, service.ErrSkillPackNotFound
		}
		return nil, err
	}
	return packFromEnt(entity), nil
}

// ---- 订阅关系（B4）----------------------------------------------------------

func (r *skillLibraryRepository) ListSubscriptions(ctx context.Context, userID int64) ([]*service.SkillSubscription, error) {
	client := clientFromContext(ctx, r.client)
	entities, err := client.SkillSubscription.Query().
		Where(skillsubscription.UserIDEQ(userID)).
		Order(dbent.Asc(skillsubscription.FieldPackSlug)).
		All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*service.SkillSubscription, 0, len(entities))
	for _, entity := range entities {
		out = append(out, subscriptionFromEnt(entity))
	}
	return out, nil
}

func (r *skillLibraryRepository) GetSubscription(ctx context.Context, userID int64, packSlug string) (*service.SkillSubscription, error) {
	client := clientFromContext(ctx, r.client)
	entity, err := client.SkillSubscription.Query().
		Where(skillsubscription.UserIDEQ(userID), skillsubscription.PackSlugEQ(packSlug)).
		First(ctx)
	if err != nil {
		if dbent.IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	return subscriptionFromEnt(entity), nil
}

func (r *skillLibraryRepository) CountSubscriptions(ctx context.Context, userID int64) (int, error) {
	client := clientFromContext(ctx, r.client)
	return client.SkillSubscription.Query().Where(skillsubscription.UserIDEQ(userID)).Count(ctx)
}

func (r *skillLibraryRepository) CreateSubscription(ctx context.Context, in *service.SkillSubscription) error {
	client := clientFromContext(ctx, r.client)
	return client.SkillSubscription.Create().
		SetID(in.ID).
		SetUserID(in.UserID).
		SetPackSlug(in.PackSlug).
		SetPackID(in.PackID).
		SetVersion(in.Version).
		Exec(ctx)
}

func (r *skillLibraryRepository) UpdateSubscription(ctx context.Context, id, packID, version string) error {
	client := clientFromContext(ctx, r.client)
	return client.SkillSubscription.UpdateOneID(id).
		SetPackID(packID).
		SetVersion(version).
		Exec(ctx)
}

func (r *skillLibraryRepository) DeleteSubscription(ctx context.Context, userID int64, packSlug string) error {
	client := clientFromContext(ctx, r.client)
	_, err := client.SkillSubscription.Delete().
		Where(skillsubscription.UserIDEQ(userID), skillsubscription.PackSlugEQ(packSlug)).
		Exec(ctx)
	return err
}

func subscriptionFromEnt(entity *dbent.SkillSubscription) *service.SkillSubscription {
	return &service.SkillSubscription{
		ID:        entity.ID,
		UserID:    entity.UserID,
		PackSlug:  entity.PackSlug,
		PackID:    entity.PackID,
		Version:   entity.Version,
		CreatedAt: entity.CreatedAt,
		UpdatedAt: entity.UpdatedAt,
	}
}

// ---- 投稿审核（B5）----------------------------------------------------------

// CountPacksByTeamStatus 数某团队某状态的包（待审数量闸门用）。
func (r *skillLibraryRepository) CountPacksByTeamStatus(ctx context.Context, teamID int64, status string) (int, error) {
	client := clientFromContext(ctx, r.client)
	return client.SkillPack.Query().
		Where(skillpack.TeamIDEQ(teamID), skillpack.StatusEQ(status)).
		Count(ctx)
}

// ListPacksByTeamStatuses 列某团队指定状态的包（待审区）。
//
// 这里**不看可见性**：待审包是 private，可见性过滤会让审核人一条都看不到。
// 越权由调用方（service）先用团队成员身份挡住，本方法只认 teamID + status。
func (r *skillLibraryRepository) ListPacksByTeamStatuses(ctx context.Context, teamID int64, statuses []string, limit int) ([]*service.SkillPack, error) {
	client := clientFromContext(ctx, r.client)
	query := client.SkillPack.Query().
		Where(skillpack.TeamIDEQ(teamID), skillpack.StatusIn(statuses...)).
		Order(dbent.Desc(skillpack.FieldUpdatedAt))
	if limit > 0 {
		query = query.Limit(limit)
	}
	entities, err := query.All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*service.SkillPack, 0, len(entities))
	for _, entity := range entities {
		out = append(out, packFromEnt(entity))
	}
	return out, nil
}

// UpdatePackStatus 只写审核字段，不动可见性。
func (r *skillLibraryRepository) UpdatePackStatus(ctx context.Context, id, status, note string, reviewedBy int64, reviewedAt time.Time) error {
	client := clientFromContext(ctx, r.client)
	_, err := client.SkillPack.UpdateOneID(id).
		SetStatus(status).
		SetReviewNote(note).
		SetReviewedBy(reviewedBy).
		SetReviewedAt(reviewedAt).
		Save(ctx)
	return err
}

// UpdatePackVisibility 改包的可见性与归属团队（过审 → team，晋升 → official）。
func (r *skillLibraryRepository) UpdatePackVisibility(ctx context.Context, id, visibility string, teamID *int64) error {
	client := clientFromContext(ctx, r.client)
	_, err := client.SkillPack.UpdateOneID(id).
		SetVisibility(visibility).
		SetNillableTeamID(teamID).
		Save(ctx)
	return err
}

// UpdatePackEntryVisibility 把包内成员条目一起翻可见性。
//
// 三类条目分三条 UPDATE（ent 不支持跨表批量），每条只按 ID 集合更新，
// 不会误伤包里没引用到的条目。
func (r *skillLibraryRepository) UpdatePackEntryVisibility(ctx context.Context, packID, visibility string, teamID *int64) error {
	items, err := r.ListPackItems(ctx, packID)
	if err != nil {
		return err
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
	client := clientFromContext(ctx, r.client)
	if len(skillIDs) > 0 {
		if _, err := client.SkillDefinition.Update().
			Where(skilldefinition.IDIn(skillIDs...)).
			SetVisibility(visibility).
			SetNillableTeamID(teamID).
			Save(ctx); err != nil {
			return err
		}
	}
	if len(presetIDs) > 0 {
		if _, err := client.SkillPreset.Update().
			Where(skillpreset.IDIn(presetIDs...)).
			SetVisibility(visibility).
			SetNillableTeamID(teamID).
			Save(ctx); err != nil {
			return err
		}
	}
	if len(workflowIDs) > 0 {
		if _, err := client.SkillWorkflow.Update().
			Where(skillworkflow.IDIn(workflowIDs...)).
			SetVisibility(visibility).
			SetNillableTeamID(teamID).
			Save(ctx); err != nil {
			return err
		}
	}
	return nil
}
