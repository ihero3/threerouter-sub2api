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

// SkillSubscription 是"某个用户订阅了某个包"的开关记录（B4）。
//
// 为什么订阅的是**包**而不是单条目：用户心智是"我订阅官方基础包"，
// 包有版本，升级时比对的是包版本而不是逐条内容；单条目的取舍由包装配决定。
//
// 为什么用 pack_slug 而不是 pack_id 做业务键：slug 跨版本稳定，包发了 v2
// 之后 slug 不变，订阅关系不该因为换了行 id 就断。pack_id 只作参考（记下
// 订阅当时指向哪一行），不参与唯一约束。
//
// version 记录订阅时锁定的版本；空串表示"跟随最新"。同步时把云端当前版本
// 与它比对，就能判断"手上是旧的"。
type SkillSubscription struct {
	ent.Schema
}

// Annotations 指定表名。
func (SkillSubscription) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{Table: "skill_subscriptions"},
	}
}

// Fields 定义列。
func (SkillSubscription) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").
			MaxLen(36).
			Immutable().
			NotEmpty().
			DefaultFunc(domain.NewSkillSubscriptionID).
			Comment("行主键（uuid）"),
		field.Int64("user_id").
			Comment("订阅者（登录用户 id）"),
		field.String("pack_slug").
			MaxLen(domain.MaxSkillSlugLength).
			NotEmpty().
			Comment("被订阅包的 slug（跨版本稳定）"),
		field.String("pack_id").
			MaxLen(36).
			Default("").
			Comment("订阅当时包的行 id，仅作参考（包重建会变）"),
		field.String("version").
			MaxLen(domain.MaxSkillVersionLength).
			Default("").
			Comment("订阅时锁定的版本；空表示跟随最新"),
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

// Indexes 定义索引：同一用户对同一个包只能有一条订阅（重复订阅幂等）。
func (SkillSubscription) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("user_id", "pack_slug").Unique(),
		index.Fields("pack_slug"),
	}
}
