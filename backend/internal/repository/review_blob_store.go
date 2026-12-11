package repository

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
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

// reviewHealthCheckPrefix 是探针对象的固定前缀，与真实 key 分开，
// 桶策略按 reviews/* 授权时它天然落在授权范围内。
const reviewHealthCheckPrefix = "reviews/_healthcheck/"

// StatObject 用 HEAD 取对象字节数。P2-4 项目成片确认上传时用它：
// 直传地址签了就一定有人传是错的假设，HEAD 拿不到就说明没传完。
// 不存在返回 service.ErrReviewObjectNotFound（调用方翻成 409），其它错误原样上抛。
func (s *S3ReviewBlobStore) StatObject(ctx context.Context, key string) (int64, error) {
	if key == "" {
		return 0, errEmptyReviewKey
	}
	finish := servertiming.ObserveDependency(ctx, "s3")
	out, err := s.client.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: &s.bucket,
		Key:    &key,
	})
	finish()
	if err != nil {
		var notFound *types.NotFound
		var noSuchKey *types.NoSuchKey
		if errors.As(err, &notFound) || errors.As(err, &noSuchKey) {
			return 0, service.ErrReviewObjectNotFound
		}
		return 0, fmt.Errorf("review blob: HeadObject %q: %w", key, err)
	}
	if out.ContentLength == nil {
		return 0, nil
	}
	return *out.ContentLength, nil
}

// HealthCheck 做一次真实往返，验证"能传、能读、能播"三件事。
//
// 每一步的失败都对应一个具体误配：写入失败多为 endpoint/桶名/AK；读回失败多为权限；
// 现签 GET 失败多为 endpoint 不通公网；Range 失败则直接影响评审页拖动进度条。
// 探针对象无论成败都会尽力删除，不留垃圾。
func (s *S3ReviewBlobStore) HealthCheck(ctx context.Context) error {
	key := fmt.Sprintf("%s%d.txt", reviewHealthCheckPrefix, time.Now().UnixNano())
	body := []byte("review storage health check " + time.Now().UTC().Format(time.RFC3339Nano))

	if err := s.PutSubtitle(ctx, key, body); err != nil {
		return fmt.Errorf("写入失败（检查 endpoint / 桶名 / AK 写权限）: %w", err)
	}
	// 用 WithoutCancel：即便请求被取消也要把探针删掉。
	defer func() { _ = s.Delete(context.WithoutCancel(ctx), key) }()

	read, err := s.GetSubtitle(ctx, key)
	if err != nil {
		return fmt.Errorf("读回失败（检查 GetObject 权限）: %w", err)
	}
	if !bytes.Equal(read, body) {
		return errors.New("读回内容与写入不一致")
	}

	url, err := s.PresignProxyDownload(ctx, key, 5*time.Minute)
	if err != nil {
		return fmt.Errorf("签名失败: %w", err)
	}
	probeCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := httpProbe(probeCtx, url, ""); err != nil {
		return fmt.Errorf("现签 GET 失败（endpoint 需公网可达）: %w", err)
	}
	if err := httpProbe(probeCtx, url, "bytes=0-3"); err != nil {
		return fmt.Errorf("Range 请求失败（评审页拖动进度条依赖）: %w", err)
	}
	return nil
}

// httpProbe 发一次 GET 并校验状态码：无 Range 期望 200，有 Range 期望 206。
func httpProbe(ctx context.Context, url, rangeHeader string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	if rangeHeader != "" {
		req.Header.Set("Range", rangeHeader)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))

	want := http.StatusOK
	if rangeHeader != "" {
		want = http.StatusPartialContent
	}
	if resp.StatusCode != want {
		return fmt.Errorf("期望 %d，实际 %d", want, resp.StatusCode)
	}
	return nil
}
