package repository

import (
	"context"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/project"
	"github.com/Wei-Shaw/sub2api/ent/projectmedia"
	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

// projectMediaRepository 实现 service.ProjectMediaRepository（P2-4 L3-A）。
//
// 台账只存 key 与元数据，字节在对象存储。裁剪放在仓储层是为了让
// "选哪些删"和"删行"在同一个查询/事务语义里，service 只负责拿 key 删对象。
type projectMediaRepository struct {
	client *dbent.Client
}

var _ service.ProjectMediaRepository = (*projectMediaRepository)(nil)

// NewProjectMediaRepository 构造。
func NewProjectMediaRepository(client *dbent.Client) service.ProjectMediaRepository {
	return &projectMediaRepository{client: client}
}

func (r *projectMediaRepository) Create(ctx context.Context, media *service.ProjectMedia) error {
	client := clientFromContext(ctx, r.client)
	_, err := client.ProjectMedia.Create().
		SetID(media.ID).
		SetProjectID(media.ProjectID).
		SetMediaKind(media.Kind).
		SetObjectKey(media.ObjectKey).
		SetFileName(media.FileName).
		SetBytes(media.Bytes).
		SetDurationMs(media.DurationMs).
		SetWidth(media.Width).
		SetHeight(media.Height).
		SetRevision(media.Revision).
		SetAccountName(media.AccountName).
		SetCreatedAt(media.CreatedAt).
		Save(ctx)
	return err
}

// Get 取一行；不存在返回 (nil, nil)，与 L2 仓储同风格（不把"没有"当错误）。
func (r *projectMediaRepository) Get(ctx context.Context, projectID, mediaID string) (*service.ProjectMedia, error) {
	client := clientFromContext(ctx, r.client)
	row, err := client.ProjectMedia.Query().
		Where(projectmedia.ID(mediaID), projectmedia.ProjectID(projectID)).
		Only(ctx)
	if err != nil {
		if dbent.IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	return projectMediaToService(row), nil
}

// ListByProject 按时间倒序（最新的成片排最前，网页端默认播它）。
func (r *projectMediaRepository) ListByProject(ctx context.Context, projectID string) ([]*service.ProjectMedia, error) {
	client := clientFromContext(ctx, r.client)
	rows, err := client.ProjectMedia.Query().
		Where(projectmedia.ProjectID(projectID)).
		// 与 PruneVideos 同序：列表首条就是"最新"，也是网页端默认播放的那条。
		Order(dbent.Desc(projectmedia.FieldCreatedAt), dbent.Desc(projectmedia.FieldID)).
		All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*service.ProjectMedia, 0, len(rows))
	for _, row := range rows {
		out = append(out, projectMediaToService(row))
	}
	return out, nil
}

// SetUploaded 回填真实字节数与上传者（待确认态 → 已确认）。
func (r *projectMediaRepository) SetUploaded(ctx context.Context, projectID, mediaID string, bytes int64, accountName string) error {
	client := clientFromContext(ctx, r.client)
	_, err := client.ProjectMedia.Update().
		Where(projectmedia.ID(mediaID), projectmedia.ProjectID(projectID)).
		SetBytes(bytes).
		SetAccountName(accountName).
		Save(ctx)
	return err
}

func (r *projectMediaRepository) Delete(ctx context.Context, projectID, mediaID string) error {
	client := clientFromContext(ctx, r.client)
	_, err := client.ProjectMedia.Delete().
		Where(projectmedia.ID(mediaID), projectmedia.ProjectID(projectID)).
		Exec(ctx)
	return err
}

// DeleteStalePending 清掉 before 之前仍是 bytes=0 的待确认行，返回它们的 object_key。
//
// bytes=0 的行在 List 里被跳过（不展示幽灵条目），所以它们永远不会被用户删掉；
// 不主动清就会一直堆着。只按 created_at 判断，不看 kind：成片 / 封面 / 字幕
// 都可能是"签了地址没传完"，而 PruneVideos 只裁 video，管不到另外两类。
//
// 返回 key 让 service 顺手删对象：PUT 成功但没调确认（客户端崩了）时对象是真存在的，
// 那才是真占存储的孤儿。没传过的 key 删起来对 OSS 也是 204，不会报错。
func (r *projectMediaRepository) DeleteStalePending(ctx context.Context, projectID string, before time.Time) ([]string, error) {
	client := clientFromContext(ctx, r.client)
	rows, err := client.ProjectMedia.Query().
		Where(
			projectmedia.ProjectID(projectID),
			projectmedia.BytesLTE(0),
			projectmedia.CreatedAtLT(before),
		).
		All(ctx)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	ids := make([]string, 0, len(rows))
	keys := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
		if row.ObjectKey != "" {
			keys = append(keys, row.ObjectKey)
		}
	}
	if _, err := client.ProjectMedia.Delete().
		Where(projectmedia.IDIn(ids...), projectmedia.ProjectID(projectID)).
		Exec(ctx); err != nil {
		return nil, err
	}
	return keys, nil
}

// SumBytesByOwner 汇总某账号（项目 owner）名下所有项目的成片占用字节。
//
// 账号级配额的口径：存储成本归 owner，所以按 owner 汇总，而不是按上传者——
// project_media 只记了 account_name（展示名），没有 uploader_user_id，
// 拿展示名当身份既可能撞名也会被改名绕过。项目成员表里有 owner，projects
// 表有 owner_user_id，这条路是准的。
//
// 两步查询（先取 owner 的项目 id 再求和）而不是 JOIN：一个账号的项目数是几十的量级，
// id 列表很小；而 bytes 全表求和必须走 project_id 索引，跨表 JOIN 反而容易让
// 优化器放弃索引。bytes=0 的待确认行本来就是 0，进不进汇总都不影响结果。
func (r *projectMediaRepository) SumBytesByOwner(ctx context.Context, ownerUserID int64) (int64, error) {
	client := clientFromContext(ctx, r.client)
	ids, err := client.Project.Query().
		Where(project.OwnerUserID(ownerUserID)).
		IDs(ctx)
	if err != nil {
		return 0, err
	}
	if len(ids) == 0 {
		return 0, nil
	}
	// SUM 用 Scan 收口（与 redeem_code_repo 同写法）：PostgreSQL 的 SUM(bigint)
	// 返回 numeric，直接 Int64 读不到，落成 int64 字段由驱动转换。
	var sums []struct {
		Sum int64 `json:"sum"`
	}
	if err := client.ProjectMedia.Query().
		Where(projectmedia.ProjectIDIn(ids...)).
		Aggregate(dbent.As(dbent.Sum(projectmedia.FieldBytes), "sum")).
		Scan(ctx, &sums); err != nil {
		return 0, err
	}
	if len(sums) == 0 {
		return 0, nil
	}
	return sums[0].Sum, nil
}

// PruneVideos 把超出 keep 的最老成片行删掉，返回它们的 object_key。
//
// 只裁 media_kind=video：封面 / 字幕跟着成片走，独立限额会让"删了视频留了封面"。
// 已确认的行才计入保留数（bytes=0 的待确认残留在 List 里本来就不展示，删不删都行，
// 这里一并裁掉——它们指向的对象要么不存在，要么是没确认的上传残留）。
func (r *projectMediaRepository) PruneVideos(ctx context.Context, projectID string, keep int) ([]string, error) {
	if keep <= 0 {
		keep = domain.ProjectMediaVideoKeep
	}
	client := clientFromContext(ctx, r.client)
	rows, err := client.ProjectMedia.Query().
		Where(
			projectmedia.ProjectID(projectID),
			projectmedia.MediaKind(domain.ProjectMediaKindVideo),
		).
		// created_at 同值（同一毫秒批量上传）时用 id 兜底，避免"最老"变成随机。
		Order(dbent.Desc(projectmedia.FieldCreatedAt), dbent.Desc(projectmedia.FieldID)).
		All(ctx)
	if err != nil {
		return nil, err
	}
	if len(rows) <= keep {
		return nil, nil
	}
	victims := rows[keep:]
	ids := make([]string, 0, len(victims))
	keys := make([]string, 0, len(victims))
	for _, row := range victims {
		ids = append(ids, row.ID)
		if row.ObjectKey != "" {
			keys = append(keys, row.ObjectKey)
		}
	}
	if _, err := client.ProjectMedia.Delete().
		Where(projectmedia.IDIn(ids...)).
		Exec(ctx); err != nil {
		return nil, err
	}
	return keys, nil
}

func projectMediaToService(row *dbent.ProjectMedia) *service.ProjectMedia {
	return &service.ProjectMedia{
		ID:          row.ID,
		ProjectID:   row.ProjectID,
		Kind:        row.MediaKind,
		ObjectKey:   row.ObjectKey,
		FileName:    row.FileName,
		Bytes:       row.Bytes,
		DurationMs:  row.DurationMs,
		Width:       row.Width,
		Height:      row.Height,
		Revision:    row.Revision,
		AccountName: row.AccountName,
		CreatedAt:   row.CreatedAt,
	}
}
