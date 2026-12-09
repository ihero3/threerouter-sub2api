package schema

import (
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"

	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// SkillDefinition 是云端技能库里的"方法论"条目，对应本地 `SkillPackSkillEntry`
// （kind / id / name / description / prompt）。
//
// 为什么有 slug 而不直接用主键当包内 id：同一技能的多个版本共享同一个 slug，
// 插件拼包时用 slug 填 `id`，用 version 区分版本；主键（uuid）只做行标识。
//
// 不建 ent edge、只用普通外键列：与同仓库的 reviews / review_targets 保持一致，
// 关联关系由 skill_preset_ref / skill_workflow_ref 两张表承载，写入时显式配对。
type SkillDefinition struct {
	ent.Schema
}

// Annotations 指定表名。
func (SkillDefinition) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{Table: "skill_definitions"},
	}
}

// Fields 定义列。
func (SkillDefinition) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").
			MaxLen(36).
			Immutable().
			NotEmpty().
			Comment("行主键（uuid）"),
		field.String("slug").
			MaxLen(domain.MaxSkillSlugLength).
			Immutable().
			NotEmpty().
			Comment("稳定标识，进 URL 与本地包条目 id"),
		field.String("kind").
			MaxLen(20).
			NotEmpty().
			Comment("director / reverse（与本地 SKILL_KINDS 一致）"),
		field.String("name").
			SchemaType(map[string]string{dialect.Postgres: "text"}).
			NotEmpty().
			Comment("技能名称（≤ MaxSkillNameLength）"),
		field.String("description").
			SchemaType(map[string]string{dialect.Postgres: "text"}).
			Default("").
			Comment("技能说明（≤ MaxSkillDescriptionLength）"),
		field.String("prompt").
			SchemaType(map[string]string{dialect.Postgres: "text"}).
			NotEmpty().
			Comment("方法论正文（≤ MaxSkillPromptLength）"),
		field.String("version").
			MaxLen(domain.MaxSkillVersionLength).
			NotEmpty().
			Comment("版本号；同 slug 可多版本共存"),
		field.String("content_sha256").
			MaxLen(64).
			NotEmpty().
			Comment("内容指纹，判断是否真的改过"),
		field.String("visibility").
			MaxLen(20).
			Default(domain.SkillVisibilityPrivate).
			Comment("official / team / private"),
		field.Int64("team_id").
			Optional().
			Nillable().
			Comment("可见性为 team 时必填；official / private 可为空"),
		field.Int64("author_user_id").
			Comment("作者（署名与审计）"),
		field.String("origin").
			MaxLen(20).
			Default(domain.SkillOriginUser).
			Comment("builtin / user / liblib.tv"),
		field.String("source_url").
			SchemaType(map[string]string{dialect.Postgres: "text"}).
			Optional().
			Nillable().
			Comment("抓取来源原始 URL，用于版权追溯"),
		field.JSON("labels", []string{}).
			Optional().
			SchemaType(map[string]string{dialect.Postgres: "jsonb"}).
			Comment("标签（≤ MaxSkillLabels 个）"),
		field.Time("created_at").
			Immutable().
			Default(time.Now).
			SchemaType(map[string]string{dialect.Postgres: "timestamptz"}),
		field.Time("updated_at").
			Default(time.Now).
			UpdateDefault(time.Now).
			SchemaType(map[string]string{dialect.Postgres: "timestamptz"}),
	}
}

// Indexes 定义索引：同一 (kind, slug, version) 唯一，列表按可见性 + 团队过滤。
func (SkillDefinition) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("kind", "slug", "version").Unique(),
		index.Fields("visibility", "team_id"),
		index.Fields("kind", "visibility"),
		index.Fields("author_user_id"),
	}
}
