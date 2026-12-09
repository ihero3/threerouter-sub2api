package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

// 云端技能库 B2 种子数据。
//
// 这个文件只做三件事：读 JSON、过一遍与 B1 service 相同的约束、按
// definitions → presets → workflows → packs 的顺序写进去。种子一律
// Overwrite=true（重跑幂等）：指纹没变 service 不会发 UPDATE，包成员则按
// slug 重新装配（顺序是包内容的一部分，重跑可以纠正顺序漂移）。
//
// 不在这里生成 skill-pack / checksum：那是插件 buildSkillPack 的职责，
// Go 端一生成就有两套 stableStringify 语义。

type seedFile struct {
	SchemaVersion int                  `json:"schemaVersion"`
	Source        string               `json:"source"`
	Version       string               `json:"version"`
	Definitions   []seedDefinition     `json:"definitions"`
	Presets       []seedPreset         `json:"presets"`
	Workflows     []seedWorkflow       `json:"workflows"`
	Packs         []seedPack           `json:"packs"`
}

type seedDefinition struct {
	Slug        string   `json:"slug"`
	Kind        string   `json:"kind"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Prompt      string   `json:"prompt"`
	Version     string   `json:"version"`
	Visibility  string   `json:"visibility"`
	Origin      string   `json:"origin"`
	SourceURL   string   `json:"sourceUrl,omitempty"`
	Labels      []string `json:"labels"`
}

type seedPreset struct {
	Slug       string            `json:"slug"`
	Name       string            `json:"name"`
	Text       string            `json:"text"`
	Category   string            `json:"category,omitempty"`
	Fields     map[string]string `json:"fields,omitempty"`
	Version    string            `json:"version"`
	Visibility string            `json:"visibility"`
	Origin     string            `json:"origin"`
	SourceURL  string            `json:"sourceUrl,omitempty"`
	Labels     []string          `json:"labels"`
}

type seedWorkflow struct {
	Slug        string   `json:"slug"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Nodes       []any    `json:"nodes"`
	Edges       []any    `json:"edges"`
	Version     string   `json:"version"`
	Visibility  string   `json:"visibility"`
	Origin      string   `json:"origin"`
	SourceURL   string   `json:"sourceUrl,omitempty"`
	Labels      []string `json:"labels"`
}

type seedPack struct {
	Slug          string   `json:"slug"`
	Name          string   `json:"name"`
	Description   string   `json:"description"`
	Version       string   `json:"version"`
	Visibility    string   `json:"visibility"`
	Origin        string   `json:"origin"`
	Labels        []string `json:"labels"`
	SkillSlugs    []string `json:"skillSlugs"`
	PresetSlugs   []string `json:"presetSlugs"`
	WorkflowSlugs []string `json:"workflowSlugs"`
}

type seedStats struct {
	Definitions int `json:"definitions"`
	Presets     int `json:"presets"`
	Workflows   int `json:"workflows"`
	Packs       int `json:"packs"`
}

// loadSeedOptional 读一份"存在才用"的种子。liblib 抓取产物可能没生成，
// 缺文件不算错误——内置种子必须独立可用。
func loadSeedOptional(path string) (*seedFile, error) {
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return loadSeed(path)
}

// loadSeed 读盘 + 形状校验。dry-run 也能跑，不需要连库。
func loadSeed(path string) (*seedFile, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("读取种子文件失败: %w", err)
	}
	var seed seedFile
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&seed); err != nil {
		return nil, fmt.Errorf("种子文件不是合法 JSON 或含未知字段: %w", err)
	}
	if err := seed.validate(); err != nil {
		return nil, err
	}
	return &seed, nil
}

// validate 在写库前拦住"插件必拒"的数据：空 slug / 非法版本 / 未知来源。
// 长度与条数上限由 B1 service 在 Save* 里再校验一次，这里不复制常量。
func (seed *seedFile) validate() error {
	if seed.SchemaVersion != 1 {
		return fmt.Errorf("只支持 schemaVersion=1（收到 %d）", seed.SchemaVersion)
	}
	if strings.TrimSpace(seed.Source) == "" {
		return errors.New("种子文件缺 source")
	}
	for index, entry := range seed.Definitions {
		if err := validateCommon(fmt.Sprintf("definitions[%d]", index), entry.Slug, entry.Version, entry.Visibility, entry.Origin); err != nil {
			return err
		}
		if !domain.IsSkillKind(entry.Kind) {
			return fmt.Errorf("definitions[%d].kind 只能是 director / reverse（收到 %q）", index, entry.Kind)
		}
	}
	for index, entry := range seed.Presets {
		if err := validateCommon(fmt.Sprintf("presets[%d]", index), entry.Slug, entry.Version, entry.Visibility, entry.Origin); err != nil {
			return err
		}
	}
	for index, entry := range seed.Workflows {
		if err := validateCommon(fmt.Sprintf("workflows[%d]", index), entry.Slug, entry.Version, entry.Visibility, entry.Origin); err != nil {
			return err
		}
		if entry.Nodes == nil || entry.Edges == nil {
			return fmt.Errorf("workflows[%d] 的 nodes/edges 必须是数组（null 会被本地 tryWorkflow 拒收）", index)
		}
	}
	for index, entry := range seed.Packs {
		if err := validateCommon(fmt.Sprintf("packs[%d]", index), entry.Slug, entry.Version, entry.Visibility, entry.Origin); err != nil {
			return err
		}
	}
	return nil
}

func validateCommon(path, slug, version, visibility, origin string) error {
	if err := domain.ValidateSkillSlug(slug); err != nil {
		return fmt.Errorf("%s.slug: %w", path, err)
	}
	if err := domain.ValidateSkillVersion(version); err != nil {
		return fmt.Errorf("%s.version: %w", path, err)
	}
	if !domain.IsSkillVisibility(visibility) {
		return fmt.Errorf("%s.visibility 只能是 official / team / private（收到 %q）", path, visibility)
	}
	if !domain.IsSkillOrigin(origin) {
		return fmt.Errorf("%s.origin 只能是 builtin / user / liblib.tv（收到 %q）", path, origin)
	}
	return nil
}

// applySeed 按依赖顺序写入。任何一条失败都立即返回，不让库停在半套状态。
func applySeed(ctx context.Context, svc *service.SkillLibraryService, viewer service.SkillViewer, seed *seedFile) (*seedStats, error) {
	stats := &seedStats{}
	for index, entry := range seed.Definitions {
		_, err := svc.SaveDefinition(ctx, viewer, &service.SaveDefinitionInput{
			Slug: entry.Slug, Kind: entry.Kind, Name: entry.Name,
			Description: entry.Description, Prompt: entry.Prompt,
			Version: entry.Version, Visibility: entry.Visibility,
			Origin: entry.Origin, SourceURL: entry.SourceURL,
			Labels: entry.Labels, AuthorUserID: viewer.UserID, Overwrite: true,
		})
		if err != nil {
			return nil, fmt.Errorf("写入 definitions[%d] (%s): %w", index, entry.Slug, err)
		}
		stats.Definitions++
	}
	for index, entry := range seed.Presets {
		_, err := svc.SavePreset(ctx, viewer, &service.SavePresetInput{
			Slug: entry.Slug, Name: entry.Name, Text: entry.Text,
			Category: entry.Category, Fields: entry.Fields,
			Version: entry.Version, Visibility: entry.Visibility,
			Origin: entry.Origin, SourceURL: entry.SourceURL,
			Labels: entry.Labels, AuthorUserID: viewer.UserID, Overwrite: true,
		})
		if err != nil {
			return nil, fmt.Errorf("写入 presets[%d] (%s): %w", index, entry.Slug, err)
		}
		stats.Presets++
	}
	for index, entry := range seed.Workflows {
		_, err := svc.SaveWorkflow(ctx, viewer, &service.SaveWorkflowInput{
			Slug: entry.Slug, Name: entry.Name, Description: entry.Description,
			Nodes: entry.Nodes, Edges: entry.Edges,
			Version: entry.Version, Visibility: entry.Visibility,
			Origin: entry.Origin, SourceURL: entry.SourceURL,
			Labels: entry.Labels, AuthorUserID: viewer.UserID, Overwrite: true,
		})
		if err != nil {
			return nil, fmt.Errorf("写入 workflows[%d] (%s): %w", index, entry.Slug, err)
		}
		stats.Workflows++
	}
	// 包必须最后写：成员按 slug 解析"当前版本"，前面的条目还没落库会解析失败。
	for index, entry := range seed.Packs {
		_, err := svc.SavePack(ctx, viewer, &service.SavePackInput{
			Slug: entry.Slug, Name: entry.Name, Description: entry.Description,
			Version: entry.Version, Visibility: entry.Visibility,
			Origin: entry.Origin, Labels: entry.Labels,
			AuthorUserID: viewer.UserID,
			SkillSlugs: entry.SkillSlugs, PresetSlugs: entry.PresetSlugs,
			WorkflowSlugs: entry.WorkflowSlugs, Overwrite: true,
		})
		if err != nil {
			return nil, fmt.Errorf("写入 packs[%d] (%s): %w", index, entry.Slug, err)
		}
		stats.Packs++
	}
	return stats, nil
}
