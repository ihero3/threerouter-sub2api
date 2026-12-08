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

// Review 是一次审片分享。id 即公开评审链接的凭据（rv_ + base32），不可枚举。
//
// 数据来自 dsh-image-video/deploy/p2-3-server/server.mjs 的 review 表：
// 新增 team_id / owner_user_id 用于归属 www 的团队；其余字段逐列对应。
type Review struct {
	ent.Schema
}

func (Review) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{Table: "reviews"},
	}
}

func (Review) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").
			MaxLen(32).
			Immutable().
			NotEmpty().
			DefaultFunc(domain.NewReviewID).
			Comment("审片 id（公开链接凭据）"),
		field.String("project_name").
			SchemaType(map[string]string{dialect.Postgres: "text"}).
			NotEmpty().
			Comment("项目名"),
		field.String("timeline_id").
			SchemaType(map[string]string{dialect.Postgres: "text"}).
			NotEmpty().
			Comment("时间轴 id"),
		field.String("timeline_name").
			SchemaType(map[string]string{dialect.Postgres: "text"}).
			NotEmpty().
			Comment("时间轴名"),
		field.Int64("duration_ms").
			Positive().
			Comment("成片时长（毫秒）"),
		field.Int("frame_rate").
			Positive().
			Comment("帧率"),
		field.Int("proxy_width").
			Positive().
			Comment("代理片宽度"),
		field.Int("proxy_height").
			Positive().
			Comment("代理片高度"),
		field.Int("proxy_bitrate_kbps").
			Positive().
			Comment("代理片码率"),
		field.String("proxy_key").
			Optional().
			Nillable().
			SchemaType(map[string]string{dialect.Postgres: "text"}).
			Comment("S3 代理片 key"),
		field.String("subtitle_key").
			Optional().
			Nillable().
			SchemaType(map[string]string{dialect.Postgres: "text"}).
			Comment("S3 字幕原文 key"),
		field.String("vtt_key").
			Optional().
			Nillable().
			SchemaType(map[string]string{dialect.Postgres: "text"}).
			Comment("S3 VTT key"),
		field.Int64("bytes").
			Default(0).
			NonNegative().
			Comment("代理片字节数"),
		field.String("status").
			MaxLen(20).
			Default(domain.ReviewStatusPending).
			Comment("状态: pending / ready"),
		field.Time("created_at").
			Immutable().
			Default(time.Now).
			SchemaType(map[string]string{dialect.Postgres: "timestamptz"}),
		field.Time("expires_at").
			SchemaType(map[string]string{dialect.Postgres: "timestamptz"}).
			Comment("链接过期时间（创建后 90 天）"),
		field.String("manage_token_hash").
			SchemaType(map[string]string{dialect.Postgres: "text"}).
			NotEmpty().
			Comment("作者侧写凭证的 sha256（原文只回一次）"),
		field.Int64("team_id").
			Comment("归属团队 id"),
		field.Int64("owner_user_id").
			Comment("创建人用户 id"),
	}
}

func (Review) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("team_id", "created_at"),
		index.Fields("expires_at"),
	}
}
