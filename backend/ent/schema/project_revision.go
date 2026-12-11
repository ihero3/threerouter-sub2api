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

// ProjectRevision 是一次提交的完整 sync.json 快照（P2-3 L2）。
//
// 不做字段级 patch、不做 CRDT：一次提交就是整份 syncJson，
// 冲突靠 (project_id, revision) 唯一 + 条件 UPDATE 乐观锁拦住。
// 只保留最近 10 个版本，超过在写新版本的同一事务里裁掉。
type ProjectRevision struct {
	ent.Schema
}

func (ProjectRevision) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{Table: "project_revisions"},
	}
}

func (ProjectRevision) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").
			MaxLen(40).
			Immutable().
			NotEmpty().
			DefaultFunc(domain.NewProjectRevisionID).
			Comment("行主键（uuid）"),
		field.String("project_id").
			MaxLen(40).
			Immutable().
			NotEmpty().
			Comment("所属项目 id"),
		field.Int64("revision").
			Immutable().
			Positive().
			Comment("版本号（项目内单调递增）"),
		field.String("content_hash").
			MaxLen(64).
			Immutable().
			NotEmpty().
			Comment("客户端算的 sha256(canonical syncJson)，服务端只存不校验"),
		field.String("summary_json").
			SchemaType(map[string]string{dialect.Postgres: "text"}).
			Comment("客户端自报的改动摘要（时间轴/分镜/资源各几条）"),
		field.String("sync_json").
			SchemaType(map[string]string{dialect.Postgres: "text"}).
			Comment("完整 sync.json 正文（≤2MB）"),
		field.String("account_name").
			SchemaType(map[string]string{dialect.Postgres: "text"}).
			Comment("提交者展示名；注销后写「已注销」而非留空"),
		field.Time("created_at").
			Immutable().
			Default(time.Now).
			SchemaType(map[string]string{dialect.Postgres: "timestamptz"}),
	}
}

func (ProjectRevision) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("project_id", "revision").Unique(),
		index.Fields("project_id"),
	}
}
