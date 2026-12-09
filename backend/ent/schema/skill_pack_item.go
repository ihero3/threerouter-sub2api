package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// SkillPackItem 是"某条目属于某个包"的成员关系，一行一条。
//
// item_type 区分 skill / preset / workflow；item_id 指向对应表的主键。
// 不建 ent edge 而是显式列：与 reviews / review_targets 一致，且一张表就能
// 承载三类条目，拼包时一次查询按 (pack_id, sort_order) 取全量再分流。
//
// 不给 item_id 加外键约束：三类条目分属三张表，PostgreSQL 的外键只能指一张表。
// 删除条目时由 service 层按 (item_type, item_id) 清成员关系。
type SkillPackItem struct {
	ent.Schema
}

// Annotations 指定表名。
func (SkillPackItem) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{Table: "skill_pack_items"},
	}
}

// Fields 定义列。
func (SkillPackItem) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").
			MaxLen(36).
			Immutable().
			NotEmpty().
			Comment("行主键（uuid）"),
		field.String("pack_id").
			MaxLen(36).
			NotEmpty().
			Comment("所属包 id"),
		field.String("item_type").
			MaxLen(20).
			NotEmpty().
			Comment("skill / preset / workflow"),
		field.String("item_id").
			MaxLen(36).
			NotEmpty().
			Comment("被引用条目的主键"),
		field.Int("sort_order").
			NonNegative().
			Default(0).
			Comment("包内顺序（升序；同值按 item_id 兜底排序保证幂等）"),
	}
}

// Indexes 定义索引：同一条目在一个包里只能出现一次；按包取成员走 pack_id。
func (SkillPackItem) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("pack_id", "item_type", "item_id").Unique(),
		index.Fields("pack_id", "sort_order"),
		index.Fields("item_type", "item_id"),
	}
}
