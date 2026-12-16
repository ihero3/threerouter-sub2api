package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

// seedFakeRepo 只实现 B1 service 依赖的接口语义。与 handler 包的 fake 一样，
// 复刻语义而不是 SQL：SQL 侧由 B1 的集成验证覆盖，这里只证明种子命令的行为。
type seedFakeRepo struct {
	definitions map[string]*service.SkillDefinition
	presets     map[string]*service.SkillPreset
	workflows   map[string]*service.SkillWorkflow
	packs       map[string]*service.SkillPack
	items       map[string][]*service.SkillPackItem

	createCalls int
	updateCalls int
	// SavePack 现有实现每次 Overwrite 都无条件写 meta（B1 既有行为），
	// 单独计数以免污染"正文未变不发 UPDATE"的断言。
	metaCalls int
}

func newSeedFakeRepo() *seedFakeRepo {
	return &seedFakeRepo{
		definitions: map[string]*service.SkillDefinition{},
		presets:     map[string]*service.SkillPreset{},
		workflows:   map[string]*service.SkillWorkflow{},
		packs:       map[string]*service.SkillPack{},
		items:       map[string][]*service.SkillPackItem{},
	}
}

func (f *seedFakeRepo) ListDefinitions(context.Context, service.SkillViewer, service.SkillEntryFilter) ([]*service.SkillDefinition, error) {
	return nil, nil
}
func (f *seedFakeRepo) ListPresets(context.Context, service.SkillViewer, service.SkillEntryFilter) ([]*service.SkillPreset, error) {
	return nil, nil
}
func (f *seedFakeRepo) ListWorkflows(context.Context, service.SkillViewer, service.SkillEntryFilter) ([]*service.SkillWorkflow, error) {
	return nil, nil
}
func (f *seedFakeRepo) ListPacks(context.Context, service.SkillViewer, service.SkillEntryFilter) ([]*service.SkillPack, error) {
	return nil, nil
}

func (f *seedFakeRepo) GetDefinitionBySlugVersion(_ context.Context, kind, slug, version string) (*service.SkillDefinition, error) {
	for _, entry := range f.definitions {
		if entry.Slug == slug && entry.Version == version && (kind == "" || entry.Kind == kind) {
			return entry, nil
		}
	}
	return nil, service.ErrSkillEntryNotFound
}
func (f *seedFakeRepo) GetPresetBySlugVersion(_ context.Context, slug, version string) (*service.SkillPreset, error) {
	for _, entry := range f.presets {
		if entry.Slug == slug && entry.Version == version {
			return entry, nil
		}
	}
	return nil, service.ErrSkillEntryNotFound
}
func (f *seedFakeRepo) GetWorkflowBySlugVersion(_ context.Context, slug, version string) (*service.SkillWorkflow, error) {
	for _, entry := range f.workflows {
		if entry.Slug == slug && entry.Version == version {
			return entry, nil
		}
	}
	return nil, service.ErrSkillEntryNotFound
}
func (f *seedFakeRepo) GetPackBySlugVersion(_ context.Context, slug, version string) (*service.SkillPack, error) {
	for _, entry := range f.packs {
		if entry.Slug == slug && entry.Version == version {
			return entry, nil
		}
	}
	return nil, service.ErrSkillPackNotFound
}
func (f *seedFakeRepo) GetPackByID(_ context.Context, id string) (*service.SkillPack, error) {
	if entry, ok := f.packs[id]; ok {
		return entry, nil
	}
	return nil, service.ErrSkillPackNotFound
}
func (f *seedFakeRepo) LatestDefinitionBySlug(_ context.Context, slug string) (*service.SkillDefinition, error) {
	for _, entry := range f.definitions {
		if entry.Slug == slug {
			return entry, nil
		}
	}
	return nil, service.ErrSkillEntryNotFound
}
func (f *seedFakeRepo) LatestPresetBySlug(_ context.Context, slug string) (*service.SkillPreset, error) {
	for _, entry := range f.presets {
		if entry.Slug == slug {
			return entry, nil
		}
	}
	return nil, service.ErrSkillEntryNotFound
}
func (f *seedFakeRepo) LatestWorkflowBySlug(_ context.Context, slug string) (*service.SkillWorkflow, error) {
	for _, entry := range f.workflows {
		if entry.Slug == slug {
			return entry, nil
		}
	}
	return nil, service.ErrSkillEntryNotFound
}

func (f *seedFakeRepo) CreateDefinition(_ context.Context, in *service.SkillDefinition) error {
	f.createCalls++
	f.definitions[in.ID] = in
	return nil
}
func (f *seedFakeRepo) UpdateDefinitionContent(_ context.Context, id, name, description, prompt, hash string) error {
	f.updateCalls++
	entry, ok := f.definitions[id]
	if !ok {
		return service.ErrSkillEntryNotFound
	}
	entry.Name, entry.Description, entry.Prompt, entry.ContentSHA256 = name, description, prompt, hash
	return nil
}
func (f *seedFakeRepo) DeleteDefinition(_ context.Context, id string) error {
	delete(f.definitions, id)
	return nil
}
func (f *seedFakeRepo) CreatePreset(_ context.Context, in *service.SkillPreset) error {
	f.createCalls++
	f.presets[in.ID] = in
	return nil
}
func (f *seedFakeRepo) UpdatePresetContent(_ context.Context, id, name, text string, category *string, fields map[string]string, hash string) error {
	f.updateCalls++
	entry, ok := f.presets[id]
	if !ok {
		return service.ErrSkillEntryNotFound
	}
	entry.Name, entry.Text, entry.Category, entry.Fields, entry.ContentSHA256 = name, text, category, fields, hash
	return nil
}
func (f *seedFakeRepo) DeletePreset(_ context.Context, id string) error {
	delete(f.presets, id)
	return nil
}
func (f *seedFakeRepo) CreateWorkflow(_ context.Context, in *service.SkillWorkflow) error {
	f.createCalls++
	f.workflows[in.ID] = in
	return nil
}
func (f *seedFakeRepo) UpdateWorkflowContent(_ context.Context, id, name, description string, nodes, edges []any, hash string) error {
	f.updateCalls++
	entry, ok := f.workflows[id]
	if !ok {
		return service.ErrSkillEntryNotFound
	}
	entry.Name, entry.Description, entry.Nodes, entry.Edges, entry.ContentSHA256 = name, description, nodes, edges, hash
	return nil
}
func (f *seedFakeRepo) DeleteWorkflow(_ context.Context, id string) error {
	delete(f.workflows, id)
	return nil
}
func (f *seedFakeRepo) CreatePack(_ context.Context, in *service.SkillPack) error {
	f.createCalls++
	f.packs[in.ID] = in
	return nil
}

// 以下五个方法是 B5 投稿审核用的，种子路径不会走到；
// 内嵌接口会让"没实现"变成运行期 panic，所以这里显式给空实现。
func (f *seedFakeRepo) CountPacksByTeamStatus(context.Context, int64, string) (int, error) {
	return 0, nil
}
func (f *seedFakeRepo) ListPacksByTeamStatuses(context.Context, int64, []string, int) ([]*service.SkillPack, error) {
	return nil, nil
}
func (f *seedFakeRepo) UpdatePackStatus(context.Context, string, string, string, int64, time.Time) error {
	return nil
}
func (f *seedFakeRepo) UpdatePackVisibility(context.Context, string, string, *int64) error {
	return nil
}
func (f *seedFakeRepo) UpdatePackEntryVisibility(context.Context, string, string, *int64) error {
	return nil
}
func (f *seedFakeRepo) UpdatePackMeta(_ context.Context, id, name, description string, labels []string) error {
	f.metaCalls++
	entry, ok := f.packs[id]
	if !ok {
		return service.ErrSkillPackNotFound
	}
	entry.Name, entry.Description, entry.Labels = name, description, labels
	return nil
}
func (f *seedFakeRepo) DeletePack(_ context.Context, id string) error {
	delete(f.packs, id)
	delete(f.items, id)
	return nil
}
func (f *seedFakeRepo) ListPackItems(_ context.Context, packID string) ([]*service.SkillPackItem, error) {
	return f.items[packID], nil
}
func (f *seedFakeRepo) ReplacePackItems(_ context.Context, packID string, items []*service.SkillPackItem) error {
	f.items[packID] = items
	return nil
}
func (f *seedFakeRepo) GetDefinitionsByIDs(_ context.Context, ids []string) ([]*service.SkillDefinition, error) {
	out := []*service.SkillDefinition{}
	for _, id := range ids {
		if entry, ok := f.definitions[id]; ok {
			out = append(out, entry)
		}
	}
	return out, nil
}
func (f *seedFakeRepo) GetPresetsByIDs(_ context.Context, ids []string) ([]*service.SkillPreset, error) {
	out := []*service.SkillPreset{}
	for _, id := range ids {
		if entry, ok := f.presets[id]; ok {
			out = append(out, entry)
		}
	}
	return out, nil
}
func (f *seedFakeRepo) GetWorkflowsByIDs(_ context.Context, ids []string) ([]*service.SkillWorkflow, error) {
	out := []*service.SkillWorkflow{}
	for _, id := range ids {
		if entry, ok := f.workflows[id]; ok {
			out = append(out, entry)
		}
	}
	return out, nil
}
func (f *seedFakeRepo) GetPackItemsByItem(_ context.Context, itemType, itemID string) ([]string, error) {
	out := []string{}
	for packID, items := range f.items {
		for _, item := range items {
			if item.ItemType == itemType && item.ItemID == itemID {
				out = append(out, packID)
			}
		}
	}
	return out, nil
}

// ---- B4 订阅接口：种子命令不订阅任何东西，这里只满足接口 ---------------------

func (f *seedFakeRepo) LatestPackBySlug(_ context.Context, slug string) (*service.SkillPack, error) {
	for _, entry := range f.packs {
		if entry.Slug == slug {
			return entry, nil
		}
	}
	return nil, service.ErrSkillPackNotFound
}

func (f *seedFakeRepo) ListSubscriptions(context.Context, int64) ([]*service.SkillSubscription, error) {
	return nil, nil
}

func (f *seedFakeRepo) GetSubscription(context.Context, int64, string) (*service.SkillSubscription, error) {
	return nil, nil
}

func (f *seedFakeRepo) CountSubscriptions(context.Context, int64) (int, error) {
	return 0, nil
}

func (f *seedFakeRepo) CreateSubscription(context.Context, *service.SkillSubscription) error {
	return nil
}

func (f *seedFakeRepo) UpdateSubscription(context.Context, string, string, string) error {
	return nil
}

func (f *seedFakeRepo) DeleteSubscription(context.Context, int64, string) error {
	return nil
}

func adminViewer() service.SkillViewer {
	return service.SkillViewer{UserID: 1, IsAdmin: true}
}

func TestLoadSeedGeneratedFixture(t *testing.T) {
	seed, err := loadSeed(filepath.Join(".", "seed.generated.json"))
	require.NoError(t, err)
	require.Equal(t, 1, seed.SchemaVersion)
	require.Equal(t, "dsh-image-video", seed.Source)
	require.Len(t, seed.Definitions, 8)
	require.Len(t, seed.Presets, 2)
	require.Len(t, seed.Workflows, 8)
	require.Len(t, seed.Packs, 1)

	// 内置技能逐字要求：正文非空、两条导演五条逆向一条制作、全为 official/builtin。
	directors, reverses, productions := 0, 0, 0
	for _, entry := range seed.Definitions {
		require.NotEmpty(t, entry.Prompt)
		require.Equal(t, domain.SkillVisibilityOfficial, entry.Visibility)
		require.Equal(t, domain.SkillOriginBuiltin, entry.Origin)
		switch entry.Kind {
		case domain.SkillKindDirector:
			directors++
		case domain.SkillKindReverse:
			reverses++
		case domain.SkillKindProduction:
			productions++
		default:
			t.Fatalf("未知 kind: %s", entry.Kind)
		}
	}
	require.Equal(t, 2, directors)
	require.Equal(t, 5, reverses)
	require.Equal(t, 1, productions)

	// liblib.tv 尚未入库，本文件不应夹带非 builtin 来源。
	for _, group := range [][]string{seedPresetOrigins(seed), seedWorkflowOrigins(seed)} {
		for _, origin := range group {
			require.Equal(t, domain.SkillOriginBuiltin, origin)
		}
	}
}

func seedPresetOrigins(seed *seedFile) []string {
	out := make([]string, 0, len(seed.Presets))
	for _, entry := range seed.Presets {
		out = append(out, entry.Origin)
	}
	return out
}

func seedWorkflowOrigins(seed *seedFile) []string {
	out := make([]string, 0, len(seed.Workflows))
	for _, entry := range seed.Workflows {
		out = append(out, entry.Origin)
	}
	return out
}

func TestApplySeedWritesEverythingAndIsIdempotent(t *testing.T) {
	seed, err := loadSeed("seed.generated.json")
	require.NoError(t, err)

	repo := newSeedFakeRepo()
	svc := service.NewSkillLibraryService(repo, nil)
	viewer := adminViewer()

	stats, err := applySeed(context.Background(), svc, viewer, seed)
	require.NoError(t, err)
	require.Equal(t, &seedStats{Definitions: 8, Presets: 2, Workflows: 8, Packs: 1}, stats)
	require.Len(t, repo.definitions, 8)
	require.Len(t, repo.presets, 2)
	require.Len(t, repo.workflows, 8)
	require.Len(t, repo.packs, 1)

	// 包成员顺序：技能 → 提示词 → 工作流，sort_order 连续。
	var pack *service.SkillPack
	for _, candidate := range repo.packs {
		if candidate.Slug == seed.Packs[0].Slug {
			pack = candidate
			break
		}
	}
	require.NotNil(t, pack)
	items := repo.items[pack.ID]
	require.Len(t, items, 18)
	types := make([]string, 0, len(items))
	for index, item := range items {
		require.Equal(t, index, item.SortOrder)
		types = append(types, item.ItemType)
	}
	require.Equal(t, []string{
		domain.SkillPackItemSkill, domain.SkillPackItemSkill, domain.SkillPackItemSkill, domain.SkillPackItemSkill,
		domain.SkillPackItemSkill, domain.SkillPackItemSkill, domain.SkillPackItemSkill, domain.SkillPackItemSkill,
		domain.SkillPackItemPreset, domain.SkillPackItemPreset,
		domain.SkillPackItemWorkflow, domain.SkillPackItemWorkflow, domain.SkillPackItemWorkflow, domain.SkillPackItemWorkflow,
		domain.SkillPackItemWorkflow, domain.SkillPackItemWorkflow, domain.SkillPackItemWorkflow, domain.SkillPackItemWorkflow,
	}, types)

	// 第二次跑：指纹未变，不应产生任何正文 UPDATE；包成员重新装配但顺序不变。
	creates, updates := repo.createCalls, repo.updateCalls
	_, err = applySeed(context.Background(), svc, viewer, seed)
	require.NoError(t, err)
	require.Equal(t, creates, repo.createCalls, "重跑不应新建条目")
	require.Equal(t, updates, repo.updateCalls, "内容未变不应发 UPDATE")
	require.Equal(t, items, repo.items[pack.ID], "重跑后包成员顺序应保持")
}

func TestLoadSeedLiblibFixture(t *testing.T) {
	seed, err := loadSeed("seed.liblib.json")
	require.NoError(t, err)
	require.Equal(t, "liblib.tv", seed.Source)
	// 全量 1774 条里 903 条有方法论正文，871 条按质量门禁拒收（详见 seed.liblib.report.json）。
	require.Len(t, seed.Definitions, 903)
	require.Empty(t, seed.Presets)
	require.Empty(t, seed.Workflows)
	require.Empty(t, seed.Packs)

	for _, entry := range seed.Definitions {
		require.Equal(t, domain.SkillOriginLiblibTV, entry.Origin, "%s 缺来源标记", entry.Slug)
		require.Equal(t, domain.SkillVisibilityOfficial, entry.Visibility)
		require.NotEmpty(t, entry.Prompt)
		require.GreaterOrEqual(t, len([]rune(entry.Prompt)), 200, "正文过短: %s", entry.Slug)
		require.LessOrEqual(t, len([]rune(entry.Prompt)), domain.MaxSkillPromptLength)
		require.Contains(t, entry.SourceURL, "https://www.liblib.tv/skill/share?uuid=", "%s 缺原始链接", entry.Slug)
		require.Contains(t, entry.Labels, "liblib.tv")
	}
}

func TestLiblibSeedAppliesAlongsideBuiltin(t *testing.T) {
	builtin, err := loadSeed("seed.generated.json")
	require.NoError(t, err)
	liblib, err := loadSeed("seed.liblib.json")
	require.NoError(t, err)
	builtin.Definitions = append(builtin.Definitions, liblib.Definitions...)

	repo := newSeedFakeRepo()
	svc := service.NewSkillLibraryService(repo, nil)
	stats, err := applySeed(context.Background(), svc, adminViewer(), builtin)
	require.NoError(t, err)
	require.Equal(t, 911, stats.Definitions)
	require.Len(t, repo.definitions, 911)

	origins := map[string]int{}
	for _, entry := range repo.definitions {
		origins[entry.Origin]++
	}
	require.Equal(t, 8, origins[domain.SkillOriginBuiltin])
	require.Equal(t, 903, origins[domain.SkillOriginLiblibTV])
}

func TestLoadSeedRejectsNilWorkflowArrays(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bad.json")
	raw := `{"schemaVersion":1,"source":"test","version":"1.0.0","definitions":[],"presets":[],"workflows":[{"slug":"wf-bad","name":"坏模板","version":"1.0.0","visibility":"official","origin":"builtin","nodes":null,"edges":[]}],"packs":[]}`
	require.NoError(t, os.WriteFile(path, []byte(raw), 0o600))

	_, err := loadSeed(path)
	require.ErrorContains(t, err, "nodes/edges 必须是数组")
}

func TestLoadSeedRejectsUnknownFields(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "unknown.json")
	raw := `{"schemaVersion":1,"source":"test","version":"1.0.0","typo":1,"definitions":[],"presets":[],"workflows":[],"packs":[]}`
	require.NoError(t, os.WriteFile(path, []byte(raw), 0o600))

	_, err := loadSeed(path)
	require.ErrorContains(t, err, "未知字段")
}
