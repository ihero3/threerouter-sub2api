// Package domain 的云端技能库规则：可见性、来源、版本与长度上限。
//
// 这里的常量与本地插件 `src/workbench/skill-pack.ts` / `skills.ts` **逐一对应**。
// 云端的职责只是"存条目"，不生成 skill-pack JSON——包由插件用 buildSkillPack 拼，
// 这样 checksum 的 stableStringify 语义天然一致，不需要在 Go 里复刻 JS 的序列化。
// 但只要云端存的字段超出本地校验上限，插件拼包时就会被逐条拒收，所以上限必须同源。
package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"
)

// SkillVisibility 是条目的可见范围。
const (
	// SkillVisibilityOfficial 共享官方库：所有登录用户可读，只有管理员能写入。
	SkillVisibilityOfficial = "official"
	// SkillVisibilityTeam 团队库：严格按 team_id 隔离，非本团队成员知道 id 也拒。
	SkillVisibilityTeam = "team"
	// SkillVisibilityPrivate 私有：仅 author_user_id 本人可读。
	SkillVisibilityPrivate = "private"
)

// SkillOrigin 标记条目的内容来源，用于版权追溯与批量下架。
const (
	SkillOriginBuiltin = "builtin"
	SkillOriginUser    = "user"
	// SkillOriginLiblibTV 抓取自 liblib.tv 的方法论，保留 source_url 便于逐条授权。
	SkillOriginLiblibTV = "liblib.tv"
)

// 技能 kind，与本地 SKILL_KINDS 一致。顺序即包的排序依据。
const (
	SkillKindDirector = "director"
	SkillKindReverse  = "reverse"
)

// 长度上限，与 skill-pack.ts / skills.ts 同源。超了插件会拒收，因此在这里拦。
const (
	MaxSkillNameLength        = 100
	MaxSkillDescriptionLength = 500
	MaxSkillPromptLength      = 40_000
	MaxSkillPresetTextLength  = 40_000
	MaxSkillVersionLength     = 20
	MaxSkillSlugLength        = 64
	MaxSkillSourceURLLength   = 2_000
	// MaxSkillLabelLength 是标签单个长度上限（标签数量另限 MaxSkillLabels）。
	MaxSkillLabelLength = 40
	// MaxSkillLabels 是单个条目可挂的标签数。
	MaxSkillLabels = 20
)

// SkillPackItemKind 是技能包（bundle）里三类条目的判别值。
//
// 为什么用一张 pack_items 表而不给三类各建一张关联表：条目在包里的**顺序**是
// 包的一部分（技能先导演后反推、提示词按工作阶段排），顺序只能有一处真源。
// 三张表就得三处维护 sort_order，且拼包时还要跨表归并排序，白白引入不一致。
const (
	SkillPackItemSkill    = "skill"
	SkillPackItemPreset   = "preset"
	SkillPackItemWorkflow = "workflow"
)

// 包与工作流模板的长度上限。节点/边是插件画布的自由结构，云端不解析，
// 只按字节数与条数封顶，挡住"上传一坨 10MB 东西当工作流"。
const (
	MaxSkillPackNameLength        = 80
	MaxSkillPackDescriptionLength = 500
	MaxSkillWorkflowNodes         = 500
	MaxSkillWorkflowEdges         = 2_000
	MaxSkillWorkflowBytes         = 512 * 1024
	MaxSkillPresetFieldCount      = 40
	MaxSkillPresetFieldLength     = 2_000
	// MaxSkillSubscriptions 是单个用户能订阅的包数上限。订阅本身只是一行开关，
	// 但同步接口要逐包装配成员，放开数量等于给自己留一个 O(n) 的慢查询。
	MaxSkillSubscriptions = 200
)

// skillVersionPattern 与本地 VERSION_PATTERN 一致：`1` / `1.0` / `2026.12.04` / `1.0.0-beta`。
var skillVersionPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,19}$`)

// skillSlugPattern 与本地 PACK_ID_PATTERN 一致：字母数字开头，只含字母数字下划线连字符。
var skillSlugPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

// IsSkillKind 判断 kind 是否属于两种已知类型。
func IsSkillKind(kind string) bool {
	return kind == SkillKindDirector || kind == SkillKindReverse
}

// IsSkillVisibility 判断可见性取值是否合法。
func IsSkillVisibility(value string) bool {
	switch value {
	case SkillVisibilityOfficial, SkillVisibilityTeam, SkillVisibilityPrivate:
		return true
	default:
		return false
	}
}

// IsSkillOrigin 判断来源取值是否合法。
func IsSkillOrigin(value string) bool {
	switch value {
	case SkillOriginBuiltin, SkillOriginUser, SkillOriginLiblibTV:
		return true
	default:
		return false
	}
}

// ValidateSkillVersion 校验版本号形状。
func ValidateSkillVersion(version string) error {
	if version == "" {
		return fmt.Errorf("版本号不能为空")
	}
	if !skillVersionPattern.MatchString(version) {
		return fmt.Errorf("版本号只能是 1–%d 个字母/数字/._-（收到 %q）", MaxSkillVersionLength, version)
	}
	return nil
}

// ValidateSkillSlug 校验 slug 形状（slug 会进 URL 与本地包条目 id）。
func ValidateSkillSlug(slug string) error {
	if slug == "" {
		return fmt.Errorf("slug 不能为空")
	}
	if !skillSlugPattern.MatchString(slug) {
		return fmt.Errorf("slug 只能是 1–%d 个字母/数字/_/-，且以字母或数字开头（收到 %q）", MaxSkillSlugLength, slug)
	}
	return nil
}

// NormalizeSkillLabels 去空、去重并保持首次出现顺序，同时校验总数与单条长度。
func NormalizeSkillLabels(labels []string) ([]string, error) {
	if len(labels) == 0 {
		return nil, nil
	}
	seen := make(map[string]struct{}, len(labels))
	out := make([]string, 0, len(labels))
	for _, raw := range labels {
		label := strings.TrimSpace(raw)
		if label == "" {
			continue
		}
		// 按字符数而非字节数限长：中文标签 40 字远比 40 字节合理。
		if len([]rune(label)) > MaxSkillLabelLength {
			return nil, fmt.Errorf("单个标签最多 %d 个字符（收到 %q）", MaxSkillLabelLength, label)
		}
		if _, ok := seen[label]; ok {
			continue
		}
		seen[label] = struct{}{}
		out = append(out, label)
	}
	if len(out) > MaxSkillLabels {
		return nil, fmt.Errorf("一个条目最多 %d 个标签（收到 %d）", MaxSkillLabels, len(out))
	}
	return out, nil
}

// SkillContentHash 计算条目正文的 sha256，用于判断"内容是否真的变了"。
//
// 只覆盖**内容**字段、不覆盖归属与时间：换个团队、改个可见性不算内容变更，
// 不该让版本对不上。字段顺序固定，避免调用方传入顺序影响结果。
func SkillContentHash(parts ...string) string {
	joined := strings.Join(parts, "\x00")
	sum := sha256.Sum256([]byte(joined))
	return hex.EncodeToString(sum[:])
}

// SkillSlugFromName 从名称派生一个 slug，供没有显式 id 的条目（如工作流模板）使用。
//
// 保留中文字符：slug 只用于 URL 与本地包条目 id，本地 `PACK_ID_PATTERN` 不允许中文，
// 所以这里把非 ASCII 字母数字一律折成 `-`，折完为空则返回空串由调用方报错。
func SkillSlugFromName(name string) string {
	var builder strings.Builder
	lastDash := true
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			builder.WriteRune(r)
			lastDash = false
		case r == '_':
			builder.WriteRune(r)
			lastDash = false
		default:
			if !lastDash {
				builder.WriteRune('-')
				lastDash = true
			}
		}
		if builder.Len() >= MaxSkillSlugLength {
			break
		}
	}
	slug := strings.Trim(builder.String(), "-")
	if slug == "" {
		return ""
	}
	// 必须以字母数字开头（PACK_ID_PATTERN 的要求）。
	if slug[0] == '_' {
		slug = "s" + slug
	}
	if len(slug) > MaxSkillSlugLength {
		slug = strings.Trim(slug[:MaxSkillSlugLength], "-_")
	}
	return slug
}

// IsSkillPackItemKind 判断包内条目类型是否合法。
func IsSkillPackItemKind(kind string) bool {
	switch kind {
	case SkillPackItemSkill, SkillPackItemPreset, SkillPackItemWorkflow:
		return true
	default:
		return false
	}
}

// NormalizeSkillPresetFields 校验提示词模板的占位字段表（`{{角色}}` → 说明）。
//
// 本地 `SkillPackPromptEntry.fields` 是自由 `Record<string,string>`，云端照样不限定
// 键名，只封顶数量与单值长度，避免一份模板带几百个字段把面板撑爆。
func NormalizeSkillPresetFields(fields map[string]string) (map[string]string, error) {
	if len(fields) == 0 {
		return nil, nil
	}
	if len(fields) > MaxSkillPresetFieldCount {
		return nil, fmt.Errorf("一个提示词最多 %d 个字段（收到 %d）", MaxSkillPresetFieldCount, len(fields))
	}
	out := make(map[string]string, len(fields))
	for rawKey, rawValue := range fields {
		key := strings.TrimSpace(rawKey)
		if key == "" {
			continue
		}
		value := strings.TrimSpace(rawValue)
		if len([]rune(value)) > MaxSkillPresetFieldLength {
			return nil, fmt.Errorf("字段 %q 的说明最多 %d 个字符", key, MaxSkillPresetFieldLength)
		}
		out[key] = value
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// 条目主键统一用 uuid：slug 才是业务标识，主键只做行标识，二者不能混。
//
// 包内条目 id 与包 id 分开命名空间，避免"技能 id 恰好等于包 id"时拼包串味。

// NewSkillDefinitionID 生成技能条目主键。
func NewSkillDefinitionID() string { return uuid.NewString() }

// NewSkillPresetID 生成提示词条目主键。
func NewSkillPresetID() string { return uuid.NewString() }

// NewSkillWorkflowID 生成工作流模板条目主键。
func NewSkillWorkflowID() string { return uuid.NewString() }

// NewSkillPackID 生成技能包主键。
func NewSkillPackID() string { return uuid.NewString() }

// NewSkillPackItemID 生成包内成员关系主键。
func NewSkillPackItemID() string { return uuid.NewString() }

// NewSkillSubscriptionID 生成订阅关系主键。
func NewSkillSubscriptionID() string { return uuid.NewString() }
