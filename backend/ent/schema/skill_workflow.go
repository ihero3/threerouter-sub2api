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

// SkillWorkflow 是云端技能库里的"工作流模板"条目，对应本地 `SkillPackWorkflowEntry`
// （name / nodes / edges）。
//
// nodes / edges 是插件画布的自由结构，云端**不解析**：只按条数与字节数封顶，
// 原样存 JSONB 原样返回。在这里理解节点类型就要跟着插件版本一起改，得不偿失。
type SkillWorkflow struct {
	ent.Schema
}

// Annotations 指定表名。
func (SkillWorkflow) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{Table: "skill_workflows"},
	}
}

// Fields 定义列。
func (SkillWorkflow) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").
			MaxLen(36).
			Immutable().
			NotEmpty().
			DefaultFunc(domain.NewSkillWorkflowID).
			Comment("行主键（uuid）"),
		field.String("slug").
			MaxLen(domain.MaxSkillSlugLength).
			Immutable().
			NotEmpty().
			Comment("稳定标识，进 URL"),
		field.String("name").
			MaxLen(domain.MaxSkillNameLength).
			NotEmpty().
			Comment("模板名称（本地按名去重，所以名称也算业务键）"),
		field.String("description").
			SchemaType(map[string]string{dialect.Postgres: "text"}).
			Default("").
			Comment("用途说明"),
		field.JSON("nodes", []any{}).
			SchemaType(map[string]string{dialect.Postgres: "jsonb"}).
			Comment("画布节点（≤ MaxSkillWorkflowNodes 个，结构由插件定义）"),
		field.JSON("edges", []any{}).
			SchemaType(map[string]string{dialect.Postgres: "jsonb"}).
			Comment("画布连线（≤ MaxSkillWorkflowEdges 条）"),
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
func (SkillWorkflow) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("slug", "version").Unique(),
		index.Fields("visibility", "team_id"),
		index.Fields("author_user_id"),
	}
}
