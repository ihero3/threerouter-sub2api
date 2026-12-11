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

// ProjectMedia 是项目成片库的条目（P2-4 L3-A）。
//
// 与审片的区别只有一个但是关键：审片是 90 天 TTL 的临时评审链接，
// 成片是长期资产，所以单独一张表、不混 reviews。字节仍然在对象存储，
// 这里只存 key 与元数据（大小/时长/分辨率/对应版本），台账不复制正文。
type ProjectMedia struct {
	ent.Schema
}

func (ProjectMedia) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{Table: "project_media"},
	}
}

func (ProjectMedia) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").
			MaxLen(40).
			Immutable().
			NotEmpty().
			DefaultFunc(domain.NewProjectMediaID).
			Comment("行主键（uuid）"),
		field.String("project_id").
			MaxLen(40).
			Immutable().
			NotEmpty().
			Comment("所属项目 id"),
		field.String("media_kind").
			MaxLen(16).
			Immutable().
			NotEmpty().
			Comment("video | cover | subtitle"),
		field.String("object_key").
			SchemaType(map[string]string{dialect.Postgres: "text"}).
			Immutable().
			NotEmpty().
			Comment("对象存储 key（projects/<projectId>/media/<mediaId>.<ext>）"),
		field.String("file_name").
			SchemaType(map[string]string{dialect.Postgres: "text"}).
			Comment("展示名（压平路径分隔符后的原名）"),
		field.Int64("bytes").
			Default(0).
			Comment("对象字节数；0 = 已签直传地址但尚未确认"),
		field.Int64("duration_ms").
			Default(0).
			Comment("成片时长（毫秒），封面/字幕为 0"),
		field.Int("width").
			Default(0),
		field.Int("height").
			Default(0),
		field.Int64("revision").
			Default(0).
			Comment("上传时对应的云端项目版本；0 = 未关联"),
		field.String("account_name").
			SchemaType(map[string]string{dialect.Postgres: "text"}).
			Comment("上传者展示名"),
		field.Time("created_at").
			Immutable().
			Default(time.Now).
			SchemaType(map[string]string{dialect.Postgres: "timestamptz"}),
	}
}

func (ProjectMedia) Indexes() []ent.Index {
	return []ent.Index{
		// 列表按项目 + 时间倒序（要最新的在前面），索引与查询同序避免排序落盘。
		index.Fields("project_id", "created_at"),
	}
}
