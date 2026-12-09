package repository

import (
	"context"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/review"
	"github.com/Wei-Shaw/sub2api/ent/reviewnote"
	"github.com/Wei-Shaw/sub2api/ent/reviewtarget"
	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

// reviewRepository 实现 service.ReviewRepository；所有查询都走 clientFromContext，
// 以便调用方用 ent.TxFromContext 把建包的多表写入放进一个事务。
type reviewRepository struct {
	client *dbent.Client
}

var _ service.ReviewRepository = (*reviewRepository)(nil)

func NewReviewRepository(client *dbent.Client) service.ReviewRepository {
	return &reviewRepository{client: client}
}

func (r *reviewRepository) Create(ctx context.Context, in *service.Review) error {
	client := clientFromContext(ctx, r.client)
	_, err := client.Review.Create().
		SetID(in.ID).
		SetProjectName(in.ProjectName).
		SetTimelineID(in.TimelineID).
		SetTimelineName(in.TimelineName).
		SetDurationMs(in.DurationMs).
		SetFrameRate(in.FrameRate).
		SetProxyWidth(in.ProxyWidth).
		SetProxyHeight(in.ProxyHeight).
		SetProxyBitrateKbps(in.ProxyBitrateKbps).
		SetStatus(in.Status).
		SetCreatedAt(in.CreatedAt).
		SetExpiresAt(in.ExpiresAt).
		SetManageTokenHash(in.ManageTokenHash).
		SetTeamID(in.TeamID).
		SetOwnerUserID(in.OwnerUserID).
		SetNillableProxyKey(in.ProxyKey).
		Save(ctx)
	return err
}

func (r *reviewRepository) Get(ctx context.Context, id string) (*service.Review, error) {
	client := clientFromContext(ctx, r.client)
	entity, err := client.Review.Get(ctx, id)
	if err != nil {
		if dbent.IsNotFound(err) {
			return nil, service.ErrReviewNotFound
		}
		return nil, err
	}
	return reviewFromEnt(entity), nil
}

func (r *reviewRepository) SetProxy(ctx context.Context, id, key string, bytes int64) error {
	client := clientFromContext(ctx, r.client)
	_, err := client.Review.UpdateOneID(id).SetProxyKey(key).SetBytes(bytes).Save(ctx)
	return err
}

func (r *reviewRepository) SetSubtitleKey(ctx context.Context, id, key string) error {
	client := clientFromContext(ctx, r.client)
	_, err := client.Review.UpdateOneID(id).SetSubtitleKey(key).Save(ctx)
	return err
}

func (r *reviewRepository) SetVttKey(ctx context.Context, id, key string) error {
	client := clientFromContext(ctx, r.client)
	_, err := client.Review.UpdateOneID(id).SetVttKey(key).Save(ctx)
	return err
}

func (r *reviewRepository) SetReady(ctx context.Context, id string) error {
	client := clientFromContext(ctx, r.client)
	_, err := client.Review.UpdateOneID(id).SetStatus(domain.ReviewStatusReady).Save(ctx)
	return err
}

func (r *reviewRepository) Delete(ctx context.Context, id string) error {
	client := clientFromContext(ctx, r.client)
	return client.Review.DeleteOneID(id).Exec(ctx)
}

func (r *reviewRepository) ListByTeam(ctx context.Context, teamID int64, limit int) ([]*service.Review, error) {
	client := clientFromContext(ctx, r.client)
	query := client.Review.Query().Where(review.TeamID(teamID)).Order(dbent.Desc(review.FieldCreatedAt))
	if limit > 0 {
		query = query.Limit(limit)
	}
	entities, err := query.All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*service.Review, 0, len(entities))
	for _, entity := range entities {
		out = append(out, reviewFromEnt(entity))
	}
	return out, nil
}

func (r *reviewRepository) ListExpired(ctx context.Context, before time.Time) ([]*service.Review, error) {
	client := clientFromContext(ctx, r.client)
	entities, err := client.Review.Query().Where(review.ExpiresAtLT(before)).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*service.Review, 0, len(entities))
	for _, entity := range entities {
		out = append(out, reviewFromEnt(entity))
	}
	return out, nil
}

func (r *reviewRepository) CreateTargets(ctx context.Context, targets []*service.ReviewTarget) error {
	if len(targets) == 0 {
		return nil
	}
	client := clientFromContext(ctx, r.client)
	builders := make([]*dbent.ReviewTargetCreate, 0, len(targets))
	for _, target := range targets {
		builders = append(builders, client.ReviewTarget.Create().
			SetID(domain.NewReviewTargetID(target.ReviewID, target.TargetKind, target.TargetID)).
			SetReviewID(target.ReviewID).
			SetTargetKind(target.TargetKind).
			SetTargetID(target.TargetID).
			SetIdx(target.Idx).
			SetStartMs(target.StartMs).
			SetEndMs(target.EndMs))
	}
	return client.ReviewTarget.CreateBulk(builders...).Exec(ctx)
}

func (r *reviewRepository) ListTargets(ctx context.Context, reviewID string) ([]*service.ReviewTarget, error) {
	client := clientFromContext(ctx, r.client)
	entities, err := client.ReviewTarget.Query().Where(reviewtarget.ReviewID(reviewID)).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*service.ReviewTarget, 0, len(entities))
	for _, entity := range entities {
		out = append(out, &service.ReviewTarget{
			ReviewID:   entity.ReviewID,
			TargetKind: entity.TargetKind,
			TargetID:   entity.TargetID,
			Idx:        entity.Idx,
			StartMs:    entity.StartMs,
			EndMs:      entity.EndMs,
		})
	}
	return out, nil
}

func (r *reviewRepository) CountNotes(ctx context.Context, reviewID string) (int, error) {
	client := clientFromContext(ctx, r.client)
	return client.ReviewNote.Query().Where(reviewnote.ReviewID(reviewID)).Count(ctx)
}

func (r *reviewRepository) CreateNotes(ctx context.Context, notes []*service.ReviewNote) error {
	if len(notes) == 0 {
		return nil
	}
	client := clientFromContext(ctx, r.client)
	builders := make([]*dbent.ReviewNoteCreate, 0, len(notes))
	for _, note := range notes {
		builder := client.ReviewNote.Create().
			SetID(note.ID).
			SetReviewID(note.ReviewID).
			SetTargetKind(note.TargetKind).
			SetTargetID(note.TargetID).
			SetAuthor(note.Author).
			SetBody(note.Body).
			SetCreatedAt(note.CreatedAt).
			SetResolved(note.Resolved).
			SetSource(note.Source).
			SetTeamID(note.TeamID)
		if note.AtMs != nil {
			builder.SetAtMs(*note.AtMs)
		}
		builders = append(builders, builder)
	}
	return client.ReviewNote.CreateBulk(builders...).Exec(ctx)
}

func (r *reviewRepository) ListNotes(ctx context.Context, reviewID string) ([]*service.ReviewNote, error) {
	client := clientFromContext(ctx, r.client)
	entities, err := client.ReviewNote.Query().Where(reviewnote.ReviewID(reviewID)).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*service.ReviewNote, 0, len(entities))
	for _, entity := range entities {
		note := &service.ReviewNote{
			ID:         entity.ID,
			ReviewID:   entity.ReviewID,
			TargetKind: entity.TargetKind,
			TargetID:   entity.TargetID,
			AtMs:       entity.AtMs,
			Author:     entity.Author,
			Body:       entity.Body,
			CreatedAt:  entity.CreatedAt,
			Resolved:   entity.Resolved,
			Source:     entity.Source,
			TeamID:     entity.TeamID,
		}
		out = append(out, note)
	}
	return out, nil
}

func reviewFromEnt(entity *dbent.Review) *service.Review {
	return &service.Review{
		ID:               entity.ID,
		ProjectName:      entity.ProjectName,
		TimelineID:       entity.TimelineID,
		TimelineName:     entity.TimelineName,
		DurationMs:       entity.DurationMs,
		FrameRate:        entity.FrameRate,
		ProxyWidth:       entity.ProxyWidth,
		ProxyHeight:      entity.ProxyHeight,
		ProxyBitrateKbps: entity.ProxyBitrateKbps,
		ProxyKey:         entity.ProxyKey,
		SubtitleKey:      entity.SubtitleKey,
		VttKey:           entity.VttKey,
		Bytes:            entity.Bytes,
		Status:           entity.Status,
		CreatedAt:        entity.CreatedAt,
		ExpiresAt:        entity.ExpiresAt,
		ManageTokenHash:  entity.ManageTokenHash,
		TeamID:           entity.TeamID,
		OwnerUserID:      entity.OwnerUserID,
	}
}
