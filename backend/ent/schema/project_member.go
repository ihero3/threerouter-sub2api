package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// ProjectMember 是项目级权限（P2-3 L2）。
//
// 三档：owner（成员管理+删除）/ editor（提交/拉取）/ viewer（只读不能提交）。
// 不做字段级权限。owner 在建项目时同事务插入；非成员查项目返回 404，
// 既不泄露存在性，也不在该表查不到时挂掉。
type ProjectMember struct {
	ent.Schema
}

func (ProjectMember) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{Table: "project_members"},
	}
}

func (ProjectMember) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("id").
			Comment("行主键（自增）"),
		field.String("project_id").
			MaxLen(40).
			Immutable().
			NotEmpty().
			Comment("所属项目 id"),
		field.Int64("user_id").
			Comment("成员（www 用户 id）"),
		field.String("role").
			MaxLen(16).
			NotEmpty().
			Comment("owner / editor / viewer"),
		field.Time("created_at").
			Immutable().
			Default(time.Now).
			SchemaType(map[string]string{dialect.Postgres: "timestamptz"}),
	}
}

func (ProjectMember) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("project_id", "user_id").Unique(),
		index.Fields("user_id"),
	}
}
