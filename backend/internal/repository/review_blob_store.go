package repository

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pkg/servertiming"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

// errEmptyReviewKey 挡住非法 id 拼出来的空 key，避免对象落到桶根。
var errEmptyReviewKey = errors.New("review blob: empty object key")

// S3ReviewBlobStore 用 S3 兼容对象存储实现 service.ReviewBlobStore。
// 与 S3ImageStorage 共用 newS3Client，兼容 AWS S3 / R2 / 阿里云 OSS / MinIO。
type S3ReviewBlobStore struct {
	client    *s3.Client
	bucket    string
	putExpiry time.Duration
	getExpiry time.Duration
}

var _ service.ReviewBlobStore = (*S3ReviewBlobStore)(nil)

// NewS3ReviewBlobStore 依据独立配置构造审片存储。
// 不复用 image_storage：现网那一段是关闭的，审片不该被它牵连。
func NewS3ReviewBlobStore(ctx context.Context, cfg *service.ReviewBlobStoreConfig) (*S3ReviewBlobStore, error) {
	if !cfg.IsConfigured() {
		return nil, errors.New("review blob: bucket / access key / secret key are required")
	}
	client, err := newS3Client(ctx, s3ClientParams{
		Endpoint:        cfg.Endpoint,
		Region:          cfg.Region,
		AccessKeyID:     cfg.AccessKeyID,
		SecretAccessKey: cfg.SecretAccessKey,
		ForcePathStyle:  cfg.ForcePathStyle,
	})
	if err != nil {
		return nil, fmt.Errorf("review blob: create s3 client: %w", err)
	}
	return &S3ReviewBlobStore{
		client:    client,
		bucket:    cfg.Bucket,
		putExpiry: cfg.PutExpiry(),
		getExpiry: cfg.GetExpiry(),
	}, nil
}

// PresignProxyUpload 签一个只能 PUT 指定 key 的临时 URL。
// 实测 aws-sdk-go-v2 的 PresignPutObject 只签 host：content-type 属于未签名头，
// 不参与 SigV4 校验，因此客户端 putFile 带 video/mp4 不会 403。
// 反过来若强行把 content-type 签进去，客户端少带/带错才会失败——不要这么做。
func (s *S3ReviewBlobStore) PresignProxyUpload(ctx context.Context, key string, expiry time.Duration) (string, error) {
	if key == "" {
		return "", errEmptyReviewKey
	}
	if expiry <= 0 {
		expiry = s.putExpiry
	}
	contentType := service.ReviewProxyContentType
	result, err := s3.NewPresignClient(s.client).PresignPutObject(ctx, &s3.PutObjectInput{
		Bucket:      &s.bucket,
		Key:         &key,
		ContentType: &contentType,
	}, s3.WithPresignExpires(expiry))
	if err != nil {
		return "", fmt.Errorf("review blob: presign PUT %q: %w", key, err)
	}
	return result.URL, nil
}

// PresignProxyDownload 签一个只能 GET 指定 key 的临时 URL。
// 评审页每次请求都重新签，链接不落库，因此不存在"隔天 404"。
func (s *S3ReviewBlobStore) PresignProxyDownload(ctx context.Context, key string, expiry time.Duration) (string, error) {
	if key == "" {
		return "", errEmptyReviewKey
	}
	if expiry <= 0 {
		expiry = s.getExpiry
	}
	result, err := s3.NewPresignClient(s.client).PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket: &s.bucket,
		Key:    &key,
	}, s3.WithPresignExpires(expiry))
	if err != nil {
		return "", fmt.Errorf("review blob: presign GET %q: %w", key, err)
	}
	return result.URL, nil
}

// PutSubtitle 存字幕原文。字幕体小，走 Go 中转，不占全局请求体上限。
func (s *S3ReviewBlobStore) PutSubtitle(ctx context.Context, key string, data []byte) error {
	if key == "" {
		return errEmptyReviewKey
	}
	if len(data) > domain.MaxReviewSubtitleBytes {
		return fmt.Errorf("review blob: subtitle %q is %d bytes, over %d", key, len(data), domain.MaxReviewSubtitleBytes)
	}
	contentType := service.ReviewSubtitleContentType
	finish := servertiming.ObserveDependency(ctx, "s3")
	_, err := s.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:      &s.bucket,
		Key:         &key,
		Body:        bytes.NewReader(data),
		ContentType: &contentType,
	})
	finish()
	if err != nil {
		return fmt.Errorf("review blob: PutObject %q: %w", key, err)
	}
	return nil
}

// GetSubtitle 取字幕原文。NoSuchKey 归一成 ErrReviewObjectNotFound，
// 让上层能区分"没传字幕"和"存储挂了"。
func (s *S3ReviewBlobStore) GetSubtitle(ctx context.Context, key string) ([]byte, error) {
	if key == "" {
		return nil, errEmptyReviewKey
	}
	finish := servertiming.ObserveDependency(ctx, "s3")
	result, err := s.client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: &s.bucket,
		Key:    &key,
	})
	finish()
	if err != nil {
		var noSuchKey *types.NoSuchKey
		if errors.As(err, &noSuchKey) {
			return nil, service.ErrReviewObjectNotFound
		}
		return nil, fmt.Errorf("review blob: GetObject %q: %w", key, err)
	}
	defer func() { _ = result.Body.Close() }()

	// 多读一字节用于识别超大对象，不把整个畸形响应体读进内存。
	data, err := io.ReadAll(io.LimitReader(result.Body, int64(domain.MaxReviewSubtitleBytes)+1))
	if err != nil {
		return nil, fmt.Errorf("review blob: read subtitle %q: %w", key, err)
	}
	if len(data) > domain.MaxReviewSubtitleBytes {
		return nil, fmt.Errorf("review blob: subtitle %q is over %d bytes", key, domain.MaxReviewSubtitleBytes)
	}
	return data, nil
}

// Delete 删除单个对象。过期清理按 proxy / srt / vtt 三把逐调用，
// 不需要额外的 DeleteObjects 权限。
func (s *S3ReviewBlobStore) Delete(ctx context.Context, key string) error {
	if key == "" {
		return errEmptyReviewKey
	}
	finish := servertiming.ObserveDependency(ctx, "s3")
	_, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: &s.bucket,
		Key:    &key,
	})
	finish()
	if err != nil {
		return fmt.Errorf("review blob: DeleteObject %q: %w", key, err)
	}
	return nil
}
