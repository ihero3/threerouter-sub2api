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

// SkillPreset 是云端技能库里的"提示词模板"条目，对应本地 `SkillPackPromptEntry`
// （id / name / text / category? / fields?）。
//
// 与 skill_definitions 分表而不是共用一张带 kind 判别列的表：提示词有 fields
// 这个结构化占位表、技能有 kind 两分法，挤一张表会有一半列长期为 NULL。
type SkillPreset struct {
	ent.Schema
}

// Annotations 指定表名。
func (SkillPreset) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{Table: "skill_presets"},
	}
}

// Fields 定义列。
func (SkillPreset) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").
			MaxLen(36).
			Immutable().
			NotEmpty().
			DefaultFunc(domain.NewSkillPresetID).
			Comment("行主键（uuid）"),
		field.String("slug").
			MaxLen(domain.MaxSkillSlugLength).
			Immutable().
			NotEmpty().
			Comment("稳定标识，进 URL 与本地包条目 id"),
		field.String("name").
			MaxLen(domain.MaxSkillNameLength).
			NotEmpty().
			Comment("模板名称"),
		field.String("text").
			SchemaType(map[string]string{dialect.Postgres: "text"}).
			NotEmpty().
			Comment("模板正文（≤ MaxSkillPresetTextLength）"),
		field.String("category").
			MaxLen(40).
			Optional().
			Nillable().
			Comment("分类（如 分镜 / 口播 / 修图）"),
		field.JSON("fields", map[string]string{}).
			Optional().
			SchemaType(map[string]string{dialect.Postgres: "jsonb"}).
			Comment("占位字段说明（≤ MaxSkillPresetFieldCount 个）"),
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
			Comment("可见性为 team 时必填"),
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

// Indexes 定义索引。
func (SkillPreset) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("slug", "version").Unique(),
		index.Fields("visibility", "team_id"),
		index.Fields("author_user_id"),
	}
}
