package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
)

// ReviewError 是对外可诊断的审片错误：status + code + message。
// 本地插件的 parseFailureBody 只读 error.code / error.message，
// 所以 handler 必须把这两个字段原样吐出，不能套面板的统一 Response 包装。
type ReviewError struct {
	Status  int
	Code    string
	Message string
}

func (e *ReviewError) Error() string { return e.Message }

func NewReviewError(status int, code, message string) *ReviewError {
	return &ReviewError{Status: status, Code: code, Message: message}
}

// 建包/写操作的常见错误，handler 用 errors.As 映射 HTTP 状态。
var (
	ErrReviewNotFound       = errors.New("review not found")
	ErrReviewNotReady       = errors.New("review is not ready")
	ErrReviewNotPending     = errors.New("review is not pending")
	ErrReviewBadManageToken = errors.New("bad manage token")
)

// Review 是一次审片，字段与 ent 生成实体一一对应。
type Review struct {
	ID               string
	ProjectName      string
	TimelineID       string
	TimelineName     string
	DurationMs       int64
	FrameRate        int
	ProxyWidth       int
	ProxyHeight      int
	ProxyBitrateKbps int
	ProxyKey         *string
	SubtitleKey      *string
	VttKey           *string
	Bytes            int64
	Status           string
	CreatedAt        time.Time
	ExpiresAt        time.Time
	ManageTokenHash  string
	TeamID           int64
	OwnerUserID      int64
}

// ReviewTarget 是时间轴上的一个锚点（分镜或片段）。
// json tag 与本地插件 buildReviewCreatePayload 的 targets 字段一致。
type ReviewTarget struct {
	ReviewID   string `json:"-"`
	TargetKind string `json:"targetKind"`
	TargetID   string `json:"targetId"`
	Idx        int    `json:"index"`
	StartMs    int64  `json:"startMs"`
	EndMs      int64  `json:"endMs"`
}

// ReviewNote 是一条已落库的评论。
type ReviewNote struct {
	ID         string
	ReviewID   string
	TargetKind string
	TargetID   string
	AtMs       *int64
	Author     string
	Body       string
	CreatedAt  time.Time
	Resolved   bool
	Source     string
	TeamID     int64
}

// ReviewRepository 是审片三表的数据访问抽象（在 service 层定义以避免循环依赖）。
type ReviewRepository interface {
	Create(ctx context.Context, review *Review) error
	Get(ctx context.Context, id string) (*Review, error)
	SetProxy(ctx context.Context, id, key string, bytes int64) error
	SetSubtitleKey(ctx context.Context, id, key string) error
	SetVttKey(ctx context.Context, id, key string) error
	SetReady(ctx context.Context, id string) error
	Delete(ctx context.Context, id string) error
	ListByTeam(ctx context.Context, teamID int64, limit int) ([]*Review, error)
	ListExpired(ctx context.Context, before time.Time) ([]*Review, error)

	CreateTargets(ctx context.Context, targets []*ReviewTarget) error
	ListTargets(ctx context.Context, reviewID string) ([]*ReviewTarget, error)
	CountNotes(ctx context.Context, reviewID string) (int, error)
	CreateNotes(ctx context.Context, notes []*ReviewNote) error
	ListNotes(ctx context.Context, reviewID string) ([]*ReviewNote, error)
}

// ReviewProxy 是建包时带的代理片参数。
type ReviewProxy struct {
	Width       int `json:"width"`
	Height      int `json:"height"`
	BitrateKbps int `json:"bitrateKbps"`
}

// CreateReviewInput 是 POST /v1/reviews 的请求体（字段名照抄本地插件）。
type CreateReviewInput struct {
	ProjectName  string                   `json:"projectName"`
	TimelineID   string                   `json:"timelineId"`
	TimelineName string                   `json:"timelineName"`
	DurationMs   int64                    `json:"durationMs"`
	FrameRate    int                      `json:"frameRate"`
	Proxy        ReviewProxy              `json:"proxy"`
	Targets      []*ReviewTarget          `json:"targets"`
	Notes        []domain.ReviewNoteInput `json:"notes"`
	TeamID       int64                    `json:"-"`
	OwnerUserID  int64                    `json:"-"`
}

// CreateReviewResult 是建包响应。manageToken 只在这里回一次。
type CreateReviewResult struct {
	ReviewID        string              `json:"reviewId"`
	ReviewURL       string              `json:"reviewUrl"`
	UploadURL       string              `json:"uploadUrl"`
	UploadExpiresAt string              `json:"uploadExpiresAt"`
	ManageToken     string              `json:"manageToken"`
	Import          *ReviewImportResult `json:"import,omitempty"`
}

type ReviewImportResult struct {
	Imported int                        `json:"imported"`
	Skipped  []domain.ReviewNoteSkipped `json:"skipped"`
	// Notes 只供 handler 回显网页留言那一条，不对外序列化。
	Notes []*ReviewNote `json:"-"`
}

// ReviewService 编排审片建包、上传、收尾、评论与清理。
type ReviewService struct {
	repo      ReviewRepository
	blob      ReviewBlobStore
	apiBase   string // 客户端 API base，例如 https://www.threevideo.com/api
	siteBase  string // 评审页 base，例如 https://www.threevideo.com
	putExpiry time.Duration
}

func NewReviewService(repo ReviewRepository, blob ReviewBlobStore, apiBase, siteBase string, putExpiry time.Duration) *ReviewService {
	return &ReviewService{
		repo:      repo,
		blob:      blob,
		apiBase:   strings.TrimRight(apiBase, "/"),
		siteBase:  strings.TrimRight(siteBase, "/"),
		putExpiry: putExpiry,
	}
}

// Create 建包：校验载荷 → 落 review + targets → 签代理片直传地址 → 可选随包评论。
func (s *ReviewService) Create(ctx context.Context, input *CreateReviewInput) (*CreateReviewResult, error) {
	if err := validateCreateInput(input); err != nil {
		return nil, err
	}

	manageToken := domain.NewReviewManageToken()
	now := time.Now()
	reviewID := domain.NewReviewID()
	// 直传地址在 Create 这一步就签发，对象 key 必须同时落库：
	// finalize 靠 ProxyKey 判断「代理片传没传」，漏写会让每次收尾都 409。
	proxyKey := domain.ReviewProxyObjectKey(reviewID)
	review := &Review{
		ID:               reviewID,
		ProxyKey:         &proxyKey,
		ProjectName:      strings.TrimSpace(input.ProjectName),
		TimelineID:       strings.TrimSpace(input.TimelineID),
		TimelineName:     strings.TrimSpace(input.TimelineName),
		DurationMs:       input.DurationMs,
		FrameRate:        input.FrameRate,
		ProxyWidth:       input.Proxy.Width,
		ProxyHeight:      input.Proxy.Height,
		ProxyBitrateKbps: input.Proxy.BitrateKbps,
		Status:           domain.ReviewStatusPending,
		CreatedAt:        now,
		ExpiresAt:        now.Add(domain.ReviewTTL),
		ManageTokenHash:  domain.HashReviewManageToken(manageToken),
		TeamID:           input.TeamID,
		OwnerUserID:      input.OwnerUserID,
	}
	if err := s.repo.Create(ctx, review); err != nil {
		return nil, fmt.Errorf("create review: %w", err)
	}

	targets := make([]*ReviewTarget, 0, len(input.Targets))
	for i, target := range input.Targets {
		idx := target.Idx
		if idx <= 0 {
			idx = i + 1 // 与 server.mjs 的 intOrNull(record.index) ?? index + 1 一致
		}
		targets = append(targets, &ReviewTarget{
			ReviewID:   review.ID,
			TargetKind: target.TargetKind,
			TargetID:   target.TargetID,
			Idx:        idx,
			StartMs:    target.StartMs,
			EndMs:      target.EndMs,
		})
	}
	if err := s.repo.CreateTargets(ctx, targets); err != nil {
		return nil, fmt.Errorf("create review targets: %w", err)
	}

	uploadURL, err := s.blob.PresignProxyUpload(ctx, proxyKey, s.putExpiry)
	if err != nil {
		return nil, fmt.Errorf("sign proxy upload: %w", err)
	}

	result := &CreateReviewResult{
		ReviewID:        review.ID,
		ReviewURL:       s.siteBase + "/review/" + review.ID,
		UploadURL:       uploadURL,
		UploadExpiresAt: now.Add(s.putExpiry).UTC().Format(time.RFC3339),
		ManageToken:     manageToken,
	}
	if len(input.Notes) > 0 {
		imported, err := s.ImportNotes(ctx, review, input.Notes, true)
		if err != nil {
			return nil, err
		}
		result.Import = imported
	}
	return result, nil
}

func validateCreateInput(input *CreateReviewInput) error {
	if input == nil {
		return NewReviewError(http.StatusUnprocessableEntity, "MISSING_FIELD", "请求体不能为空")
	}
	if strings.TrimSpace(input.ProjectName) == "" || strings.TrimSpace(input.TimelineID) == "" ||
		strings.TrimSpace(input.TimelineName) == "" {
		return NewReviewError(http.StatusUnprocessableEntity, "MISSING_FIELD", "projectName / timelineId / timelineName 必填")
	}
	if input.DurationMs <= 0 || input.FrameRate <= 0 {
		return NewReviewError(http.StatusUnprocessableEntity, "MISSING_FIELD", "durationMs / frameRate 必须是正数")
	}
	if input.Proxy.Width <= 0 || input.Proxy.Height <= 0 || input.Proxy.BitrateKbps <= 0 {
		return NewReviewError(http.StatusUnprocessableEntity, "MISSING_FIELD", "proxy.width / proxy.height / proxy.bitrateKbps 必填")
	}
	if len(input.Targets) == 0 {
		return NewReviewError(http.StatusUnprocessableEntity, "EMPTY_TIMELINE", "targets 为空：这条时间轴还没有画面片段")
	}
	for i, target := range input.Targets {
		if target == nil || !domain.IsValidReviewTargetKindForTarget(target.TargetKind) || strings.TrimSpace(target.TargetID) == "" {
			return NewReviewError(http.StatusUnprocessableEntity, "BAD_TARGET",
				fmt.Sprintf("targets[%d] 的 targetKind 只认 shot/clip，且 targetId 必填", i))
		}
		if target.StartMs < 0 || target.EndMs < target.StartMs {
			return NewReviewError(http.StatusUnprocessableEntity, "BAD_TARGET",
				fmt.Sprintf("targets[%d] 的 startMs/endMs 不合法", i))
		}
	}
	return nil
}

// ImportNotes 校验并落库一批评论；web 留言复用同一套，只是 allowResolved=false。
func (s *ReviewService) ImportNotes(ctx context.Context, review *Review, inputs []domain.ReviewNoteInput, allowResolved bool) (*ReviewImportResult, error) {
	targets, err := s.repo.ListTargets(ctx, review.ID)
	if err != nil {
		return nil, fmt.Errorf("list review targets: %w", err)
	}
	known := make(map[string]struct{}, len(targets))
	for _, target := range targets {
		known[target.TargetKind+":"+target.TargetID] = struct{}{}
	}
	stored, err := s.repo.CountNotes(ctx, review.ID)
	if err != nil {
		return nil, fmt.Errorf("count review notes: %w", err)
	}
	source := domain.ReviewNoteSourceImported
	if !allowResolved {
		source = domain.ReviewNoteSourceWeb
	}
	accepted, skipped := domain.ValidateReviewNotes(inputs, known, review.DurationMs, stored, source, allowResolved, time.Now())

	notes := make([]*ReviewNote, 0, len(accepted))
	for _, note := range accepted {
		notes = append(notes, &ReviewNote{
			ID:         note.ID,
			ReviewID:   review.ID,
			TargetKind: note.TargetKind,
			TargetID:   note.TargetID,
			AtMs:       note.AtMs,
			Author:     note.Author,
			Body:       note.Body,
			CreatedAt:  note.CreatedAt,
			Resolved:   note.Resolved,
			Source:     note.Source,
			TeamID:     review.TeamID,
		})
	}
	if len(notes) > 0 {
		if err := s.repo.CreateNotes(ctx, notes); err != nil {
			return nil, fmt.Errorf("create review notes: %w", err)
		}
	}
	result := &ReviewImportResult{Imported: len(accepted), Skipped: skipped, Notes: notes}
	return result, nil
}

// PutSubtitle 存字幕原文；只接受 pending 状态。
func (s *ReviewService) PutSubtitle(ctx context.Context, review *Review, data []byte) error {
	if review.Status != domain.ReviewStatusPending {
		return NewReviewError(http.StatusConflict, "REVIEW_NOT_PENDING", "只有还没就绪的审片能写字幕")
	}
	text := strings.TrimPrefix(string(data), "\uFEFF")
	if strings.TrimSpace(text) == "" {
		return NewReviewError(http.StatusUnprocessableEntity, "EMPTY_SUBTITLE", "字幕内容是空的")
	}
	key := domain.ReviewSubtitleObjectKey(review.ID)
	if err := s.blob.PutSubtitle(ctx, key, []byte(text)); err != nil {
		return fmt.Errorf("put review subtitle: %w", err)
	}
	if err := s.repo.SetSubtitleKey(ctx, review.ID, key); err != nil {
		return fmt.Errorf("set subtitle key: %w", err)
	}
	return nil
}

// Finalize 校验代理片已上传、把 SRT 转 VTT 落盘、状态转 ready。
func (s *ReviewService) Finalize(ctx context.Context, review *Review) error {
	if review.Status == domain.ReviewStatusReady {
		return nil // 幂等：客户端重试不应报错
	}
	if review.ProxyKey == nil || *review.ProxyKey == "" {
		return NewReviewError(http.StatusConflict, "NO_PROXY", "还没上传代理视频：先 PUT uploadUrl")
	}
	if review.SubtitleKey != nil && *review.SubtitleKey != "" {
		srt, err := s.blob.GetSubtitle(ctx, *review.SubtitleKey)
		if err != nil {
			return fmt.Errorf("read review subtitle: %w", err)
		}
		vttKey := domain.ReviewSubtitleVTTObjectKey(review.ID)
		if err := s.blob.PutSubtitle(ctx, vttKey, []byte(domain.SRTToVTT(string(srt)))); err != nil {
			return fmt.Errorf("put review vtt: %w", err)
		}
		if err := s.repo.SetVttKey(ctx, review.ID, vttKey); err != nil {
			return fmt.Errorf("set vtt key: %w", err)
		}
	}
	if err := s.repo.SetReady(ctx, review.ID); err != nil {
		return fmt.Errorf("set review ready: %w", err)
	}
	return nil
}

// Get 取一条审片；过期视为不存在。
func (s *ReviewService) Get(ctx context.Context, id string) (*Review, error) {
	review, err := s.repo.Get(ctx, id)
	if err != nil {
		if errors.Is(err, ErrReviewNotFound) {
			return nil, err
		}
		return nil, err
	}
	if time.Now().After(review.ExpiresAt) {
		return nil, ErrReviewNotFound
	}
	return review, nil
}

// ReviewURL 返回稳定的评审页地址（不随媒体地址变化）。
func (s *ReviewService) ReviewURL(reviewID string) string {
	return s.siteBase + "/review/" + reviewID
}

// ListTargets 返回审片锚点，评审页按 index 排序展示。
func (s *ReviewService) ListTargets(ctx context.Context, reviewID string) ([]*ReviewTarget, error) {
	return s.repo.ListTargets(ctx, reviewID)
}

// ListNotes 返回审片全部评论（评审页内联，回收时按当前时间轴重算锚点）。
func (s *ReviewService) ListNotes(ctx context.Context, reviewID string) ([]*ReviewNote, error) {
	return s.repo.ListNotes(ctx, reviewID)
}

// PresignProxyDownload 为评审页现签媒体地址，不落库。
func (s *ReviewService) PresignProxyDownload(ctx context.Context, key string) (string, error) {
	return s.blob.PresignProxyDownload(ctx, key, 0)
}

// VTTURL 返回评审页字幕地址。字幕由 Go 现读现出（小文件、同源），
// 不走 presigned GET：浏览器 <track> 跨域取字幕会撞 S3 的 CORS。
func (s *ReviewService) VTTURL(reviewID string) string {
	return s.apiBase + "/v1/reviews/" + reviewID + "/subtitle.vtt"
}

// GetVTT 取已转好的 WebVTT 正文，供 GET /v1/reviews/:id/subtitle.vtt 使用。
func (s *ReviewService) GetVTT(ctx context.Context, key string) ([]byte, error) {
	return s.blob.GetSubtitle(ctx, key)
}

// ListByTeam 供团队面板列出本团队审片（最多 limit 条，0 表示不限）。
func (s *ReviewService) ListByTeam(ctx context.Context, teamID int64, limit int) ([]*Review, error) {
	return s.repo.ListByTeam(ctx, teamID, limit)
}

// CountReviewNotes 供团队面板展示评论数，不把评论正文拉出来。
func (s *ReviewService) CountReviewNotes(ctx context.Context, reviewID string) (int, error) {
	return s.repo.CountNotes(ctx, reviewID)
}

// VerifyManageToken 校验作者侧写凭证。
func (s *ReviewService) VerifyManageToken(review *Review, token string) error {
	if !domain.ReviewManageTokenMatches(token, review.ManageTokenHash) {
		return NewReviewError(http.StatusForbidden, "BAD_MANAGE_TOKEN", "需要 manageToken（Authorization: Bearer）")
	}
	return nil
}

// Delete 删包：先删对象再删库行，避免留下孤儿对象。
func (s *ReviewService) Delete(ctx context.Context, review *Review) error {
	keys := []string{
		domain.ReviewProxyObjectKey(review.ID),
		domain.ReviewSubtitleObjectKey(review.ID),
		domain.ReviewSubtitleVTTObjectKey(review.ID),
	}
	for _, key := range keys {
		if err := s.blob.Delete(ctx, key); err != nil && !errors.Is(err, ErrReviewObjectNotFound) {
			return fmt.Errorf("delete review blob %q: %w", key, err)
		}
	}
	if err := s.repo.Delete(ctx, review.ID); err != nil {
		return fmt.Errorf("delete review row: %w", err)
	}
	return nil
}
