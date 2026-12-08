package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// ReviewTarget 是审片清单里的锚点（某一镜/某一段）。
//
// SQLite 原表用 (review_id, target_kind, target_id) 复合主键；ent 只支持单字段
// ID，因此 id 由 domain.NewReviewTargetID 稳定生成（targetId 做 hex 编码避免
// 分隔符撞键），同时在 SQL 层保留三列 UNIQUE 约束做双保险。
type ReviewTarget struct {
	ent.Schema
}

func (ReviewTarget) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{Table: "review_targets"},
	}
}

func (ReviewTarget) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").
			Immutable().
			NotEmpty().
			Comment("稳定 id = review_id|kind|hex(target_id)"),
		field.String("review_id").
			SchemaType(map[string]string{dialect.Postgres: "text"}).
			NotEmpty().
			Comment("所属审片 id"),
		field.String("target_kind").
			MaxLen(20).
			NotEmpty().
			Comment("shot / clip"),
		field.String("target_id").
			SchemaType(map[string]string{dialect.Postgres: "text"}).
			NotEmpty().
			Comment("分镜或片段 id"),
		field.Int("idx").
			Positive().
			Comment("第几个（从 1 开始，按时间轴起点排序）"),
		field.Int64("start_ms").
			NonNegative().
			Comment("起点（毫秒）"),
		field.Int64("end_ms").
			NonNegative().
			Comment("终点（毫秒）"),
	}
}

func (ReviewTarget) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("review_id", "target_kind", "target_id").Unique(),
		index.Fields("review_id"),
	}
}
