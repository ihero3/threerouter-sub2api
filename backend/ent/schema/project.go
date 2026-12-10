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

// Project 是云端元数据镜像的"当前版本指针"（P2-3 L2）。
//
// 只存指针与归属，不存 sync.json 正文——正文只在 project_revisions 里有一份，
// 两处各存一份迟早会漂（这是 L2 复核时修掉的第一处设计错误）。
// revision 初始为 0（还没提交过任何 syncJson），每次成功提交 +1。
//
// 业务键是 (owner_user_id, client_key)：client_key 就是本地 ProjectRecord.id，
// 同一账号重装/换机后靠它找回同一个云端项目，建项目天然幂等。
type Project struct {
	ent.Schema
}

func (Project) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{Table: "projects"},
	}
}

func (Project) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").
			MaxLen(40).
			Immutable().
			NotEmpty().
			DefaultFunc(domain.NewProjectID).
			Comment("行主键（uuid）"),
		field.Int64("owner_user_id").
			Comment("项目所有者（www 用户 id）"),
		field.String("client_key").
			MaxLen(domain.MaxProjectClientKeyLength).
			NotEmpty().
			Comment("本地 ProjectRecord.id，同一 owner 内唯一"),
		field.String("name").
			MaxLen(domain.MaxProjectNameLength).
			SchemaType(map[string]string{dialect.Postgres: "text"}).
			Comment("项目名（客户端已保证非空，服务端只做长度兜底）"),
		field.Int64("revision").
			Default(0).
			NonNegative().
			Comment("当前已提交的最大版本号；0 = 尚无提交"),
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

func (Project) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("owner_user_id", "client_key").Unique(),
		index.Fields("owner_user_id"),
	}
}
