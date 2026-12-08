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

// ReviewNote 是一条评审意见。网页留言与随包导入共用同一张表和同一套校验。
type ReviewNote struct {
	ent.Schema
}

func (ReviewNote) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{Table: "review_notes"},
	}
}

func (ReviewNote) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").
			MaxLen(48).
			Immutable().
			NotEmpty().
			DefaultFunc(domain.NewReviewNoteID).
			Comment("评论 id（nt_ + uuid）"),
		field.String("review_id").
			SchemaType(map[string]string{dialect.Postgres: "text"}).
			NotEmpty().
			Comment("所属审片 id"),
		field.String("target_kind").
			MaxLen(20).
			NotEmpty().
			Comment("shot / clip / timeline"),
		field.String("target_id").
			SchemaType(map[string]string{dialect.Postgres: "text"}).
			NotEmpty().
			Comment("锚点 id（timeline 时为空串）"),
		field.Int64("at_ms").
			Optional().
			Nillable().
			NonNegative().
			Comment("时间轴内毫秒位置；空表示针对整段"),
		field.String("author").
			MaxLen(domain.MaxReviewAuthor).
			NotEmpty().
			Comment("作者名"),
		field.String("body").
			SchemaType(map[string]string{dialect.Postgres: "text"}).
			NotEmpty().
			Comment("评论正文（服务层校验长度上限）"),
		field.Time("created_at").
			Immutable().
			Default(time.Now).
			SchemaType(map[string]string{dialect.Postgres: "timestamptz"}),
		field.Bool("resolved").
			Default(false).
			Comment("是否已解决（只有随包导入可带 true）"),
		field.String("source").
			MaxLen(20).
			Default(domain.ReviewNoteSourceWeb).
			Comment("imported / web"),
		field.Int64("team_id").
			Comment("冗余归属团队 id，便于团队维度统计"),
	}
}

func (ReviewNote) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("review_id", "at_ms"),
		index.Fields("team_id"),
	}
}
