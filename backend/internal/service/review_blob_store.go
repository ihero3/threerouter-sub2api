package service

import (
	"context"
	"errors"
	"time"
)

// ReviewProxyContentType 与本地插件 putFile 发出的 content-type 一致。
// 注意：aws-sdk-go-v2 的 PresignPutObject 只签 host，这个头是未签名头，
// 不参与 SigV4 校验；保持一致是为了对象元数据正确，不是为了避免 403。
// 出处：dsh-image-video/src/workbench/review-upload.ts 的 putFile。
const ReviewProxyContentType = "video/mp4"

// ReviewSubtitleContentType 是字幕原文（SRT）中转上传的 MIME 类型。
const ReviewSubtitleContentType = "text/plain; charset=utf-8"

// ErrReviewObjectNotFound 表示对象存储里没有这个 key。
// handler 用它区分"字幕没上传"和"存储故障"，前者是正常状态。
var ErrReviewObjectNotFound = errors.New("review blob: object not found")

// ReviewBlobStore 是审片媒体的可插拔对象存储抽象。
//
// 只有代理视频走直传（300MB 超过全局请求体上限），字幕走 Go 中转
// （≤2MB，且避免浏览器 <track> 跨域加载字幕时的 CORS 失败）。
// 仓库内自带 S3 兼容实现（repository.S3ReviewBlobStore）。
type ReviewBlobStore interface {
	// PresignProxyUpload 返回代理视频直传的 presigned PUT URL。
	// key 由 domain.ReviewProxyObjectKey 生成，调用方不得自己拼。
	PresignProxyUpload(ctx context.Context, key string, expiry time.Duration) (url string, err error)

	// PresignProxyDownload 返回评审用的 presigned GET URL。
	// 每次请求现签，不落库；SigV4 的 Range 是未签名头，播放器拖动正常。
	PresignProxyDownload(ctx context.Context, key string, expiry time.Duration) (url string, err error)

	// PutSubtitle 存字幕原文（SRT）。
	PutSubtitle(ctx context.Context, key string, data []byte) error

	// GetSubtitle 取字幕原文；不存在时返回 ErrReviewObjectNotFound。
	GetSubtitle(ctx context.Context, key string) ([]byte, error)

	// Delete 删除单个对象（过期清理逐 key 调用，最多三把）。
	Delete(ctx context.Context, key string) error

	// StatObject 返回对象字节数；不存在时返回 ErrReviewObjectNotFound。
	// 项目成片（P2-4）用它判断"直传地址签了但客户端还没 PUT 完"——
	// 不 HEAD 就回填 bytes，等于把没传的片子记成已上传。
	StatObject(ctx context.Context, key string) (int64, error)

	// HealthCheck 做一次真实往返：写入探针对象 → 现签读回 → Range 读 → 删除。
	// 后台"测试连接"用它，因为只构造 client 无法发现 endpoint/桶名/权限错误。
	HealthCheck(ctx context.Context) error
}

// ReviewBlobStoreConfig 描述构造 S3 兼容审片存储所需的参数。
// 与 ImageStorageConfig 同形，但独立一段配置：图片存储当前在现网是关闭的，
// 审片不能依赖它启用。
type ReviewBlobStoreConfig struct {
	Endpoint        string
	Region          string
	Bucket          string
	AccessKeyID     string
	SecretAccessKey string
	ForcePathStyle  bool
	// 慢网传 300MB 要留足时间，默认 2 小时；评审现签默认 12 小时。
	PresignPutExpiry time.Duration
	PresignGetExpiry time.Duration
}

// IsConfigured 检查最小可用配置。Endpoint 允许为空（AWS 自动选区）。
func (c *ReviewBlobStoreConfig) IsConfigured() bool {
	return c != nil && c.Bucket != "" && c.AccessKeyID != "" && c.SecretAccessKey != ""
}

// PutExpiry 返回签名 PUT 的有效期，非法值回落到 2 小时。
func (c *ReviewBlobStoreConfig) PutExpiry() time.Duration {
	if c == nil || c.PresignPutExpiry <= 0 {
		return 2 * time.Hour
	}
	return c.PresignPutExpiry
}

// GetExpiry 返回签名 GET 的有效期，非法值回落到 12 小时。
func (c *ReviewBlobStoreConfig) GetExpiry() time.Duration {
	if c == nil || c.PresignGetExpiry <= 0 {
		return 12 * time.Hour
	}
	return c.PresignGetExpiry
}

// unavailableReviewBlobStore 在配置缺失时顶替真实存储：所有调用都返回 503，
// 让路由仍能注册、日志有明确报错，而不是 nil pointer panic 或启动失败。
type unavailableReviewBlobStore struct{}

var errReviewStorageUnavailable = func() error {
	return NewReviewError(503, "REVIEW_STORAGE_UNAVAILABLE", "审片对象存储未配置（review_storage）")
}

func NewUnavailableReviewBlobStore() ReviewBlobStore { return unavailableReviewBlobStore{} }

func (unavailableReviewBlobStore) PresignProxyUpload(context.Context, string, time.Duration) (string, error) {
	return "", errReviewStorageUnavailable()
}

func (unavailableReviewBlobStore) PresignProxyDownload(context.Context, string, time.Duration) (string, error) {
	return "", errReviewStorageUnavailable()
}

func (unavailableReviewBlobStore) PutSubtitle(context.Context, string, []byte) error {
	return errReviewStorageUnavailable()
}

func (unavailableReviewBlobStore) GetSubtitle(context.Context, string) ([]byte, error) {
	return nil, errReviewStorageUnavailable()
}

func (unavailableReviewBlobStore) Delete(context.Context, string) error {
	return errReviewStorageUnavailable()
}

func (unavailableReviewBlobStore) StatObject(context.Context, string) (int64, error) {
	return 0, errReviewStorageUnavailable()
}

func (unavailableReviewBlobStore) HealthCheck(context.Context) error {
	return errReviewStorageUnavailable()
}
