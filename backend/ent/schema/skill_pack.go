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

// SkillPack 是一份"包"的元信息：名字 + 版本 + 归属。
//
// 为什么需要它而不让插件"勾选一批条目自己拼"：包是有版本的。用户订阅的是
// 「官方基础包 v1.2」，云端要在 v1.3 发布时告诉他"你手上是旧的"，这个比对
// 必须落在一条有版本号的记录上，不能靠条目各自的时间戳推。
//
// 包**不带 content_sha256**：包的 checksum 由插件用 buildSkillPack 现算
// （覆盖 skills/prompts/workflows 三段 + name/version），云端若也存一份
// 就会有两套口径，早晚对不上。
type SkillPack struct {
	ent.Schema
}

// Annotations 指定表名。
func (SkillPack) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{Table: "skill_packs"},
	}
}

// Fields 定义列。
func (SkillPack) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").
			MaxLen(36).
			Immutable().
			NotEmpty().
			DefaultFunc(domain.NewSkillPackID).
			Comment("行主键（uuid）"),
		field.String("slug").
			MaxLen(domain.MaxSkillSlugLength).
			Immutable().
			NotEmpty().
			Comment("稳定标识，进 URL（/skills/packs/:id 按 slug+version 取）"),
		field.String("name").
			MaxLen(domain.MaxSkillPackNameLength).
			NotEmpty().
			Comment("包名（原样写进 skill-pack 的 name 字段）"),
		field.String("description").
			SchemaType(map[string]string{dialect.Postgres: "text"}).
			Default("").
			Comment("包说明（≤ MaxSkillPackDescriptionLength）"),
		field.String("version").
			MaxLen(domain.MaxSkillVersionLength).
			NotEmpty().
			Comment("包版本（原样写进 skill-pack 的 version 字段）"),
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
		field.String("status").
			MaxLen(20).
			Default(domain.SkillPackStatusApproved).
			Comment("pending / approved / rejected（B5 投稿审核）"),
		field.String("review_note").
			SchemaType(map[string]string{dialect.Postgres: "text"}).
			Default("").
			Comment("审核意见（驳回原因给作者看）"),
		field.Int64("reviewed_by").
			Default(0).
			Comment("审核人 user_id（0 表示没审过）"),
		field.Time("reviewed_at").
			Optional().
			Nillable().
			SchemaType(map[string]string{dialect.Postgres: "timestamptz"}).
			Comment("审核时间"),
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

// Indexes 定义索引：同一 slug 的多个版本共存，但 (slug, version) 必须唯一。
func (SkillPack) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("slug", "version").Unique(),
		index.Fields("visibility", "team_id"),
		index.Fields("author_user_id"),
		// 待审区按 (团队, 状态) 翻页；B5 之前没有 status 列，这条索引跟着 282 一起加。
		index.Fields("status", "team_id"),
	}
}
