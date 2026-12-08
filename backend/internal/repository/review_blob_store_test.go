package repository

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

func newTestReviewBlobStore(t *testing.T, handler http.HandlerFunc) *S3ReviewBlobStore {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	store, err := NewS3ReviewBlobStore(context.Background(), &service.ReviewBlobStoreConfig{
		Endpoint:        server.URL,
		Region:          "auto",
		Bucket:          "review-bucket",
		AccessKeyID:     "test-ak",
		SecretAccessKey: "test-sk",
		ForcePathStyle:  true,
	})
	require.NoError(t, err)
	return store
}

func TestNewS3ReviewBlobStore_RequiresConfig(t *testing.T) {
	t.Parallel()

	for _, cfg := range []*service.ReviewBlobStoreConfig{
		nil,
		{},
		{Bucket: "review-bucket"},
		{Bucket: "review-bucket", AccessKeyID: "ak"},
	} {
		_, err := NewS3ReviewBlobStore(context.Background(), cfg)
		require.Error(t, err, "config %+v should be rejected", cfg)
	}
}

func TestS3ReviewBlobStore_PresignUpload(t *testing.T) {
	t.Parallel()

	// presign 不发请求，占位 handler 只用于在配置里放一个可解析的 endpoint。
	store := newTestReviewBlobStore(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	key := domain.ReviewProxyObjectKey(domain.NewReviewID())
	require.NotEmpty(t, key)

	signed, err := store.PresignProxyUpload(context.Background(), key, 0)
	require.NoError(t, err)

	parsed, err := url.Parse(signed)
	require.NoError(t, err)
	require.Equal(t, "AWS4-HMAC-SHA256", parsed.Query().Get("X-Amz-Algorithm"))
	require.Equal(t, "7200", parsed.Query().Get("X-Amz-Expires"), "默认签名 2 小时，慢网传 300MB 要留足")
	require.NotEmpty(t, parsed.Query().Get("X-Amz-Signature"))
	// 实测：SDK 只签 host。content-type 是未签名头，不参与 SigV4 校验，
	// 所以客户端 putFile 带 video/mp4 不会 403；这个断言防止将来有人
	// 误改成签 content-type（那才会让客户端少带头时 403）。
	signedHeaders := parsed.Query().Get("X-Amz-SignedHeaders")
	require.Equal(t, "host", signedHeaders)
	require.Equal(t, key, strings.TrimPrefix(parsed.Path, "/review-bucket/"))

	override, err := store.PresignProxyUpload(context.Background(), key, 30*time.Minute)
	require.NoError(t, err)
	parsedOverride, err := url.Parse(override)
	require.NoError(t, err)
	require.Equal(t, "1800", parsedOverride.Query().Get("X-Amz-Expires"))

	_, err = store.PresignProxyUpload(context.Background(), "", 0)
	require.ErrorIs(t, err, errEmptyReviewKey)
	_, err = store.PresignProxyUpload(context.Background(), domain.ReviewProxyObjectKey("../../bad"), 0)
	require.ErrorIs(t, err, errEmptyReviewKey)
}

func TestS3ReviewBlobStore_PresignDownload(t *testing.T) {
	t.Parallel()

	store := newTestReviewBlobStore(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	key := domain.ReviewProxyObjectKey(domain.NewReviewID())

	signed, err := store.PresignProxyDownload(context.Background(), key, 0)
	require.NoError(t, err)
	parsed, err := url.Parse(signed)
	require.NoError(t, err)
	require.Equal(t, "43200", parsed.Query().Get("X-Amz-Expires"), "评审地址现签 12 小时")
	require.Equal(t, key, strings.TrimPrefix(parsed.Path, "/review-bucket/"))
	// GET 没有请求体，也不该签 content-type；签了反而会让部分 S3 兼容实现校验失败。
	require.NotContains(t, parsed.Query().Get("X-Amz-SignedHeaders"), "content-type")

	_, err = store.PresignProxyDownload(context.Background(), "", 0)
	require.ErrorIs(t, err, errEmptyReviewKey)
}

func TestS3ReviewBlobStore_SubtitleRoundTrip(t *testing.T) {
	t.Parallel()

	var seenMethod, seenPath, seenContentType string
	var seenBody []byte
	store := newTestReviewBlobStore(t, func(w http.ResponseWriter, r *http.Request) {
		seenMethod, seenPath, seenContentType = r.Method, r.URL.Path, r.Header.Get("Content-Type")
		body, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		seenBody = body
		if r.Method == http.MethodGet {
			w.Header().Set("Content-Type", service.ReviewSubtitleContentType)
			_, _ = w.Write([]byte("1\n00:00:00,000 --> 00:00:01,000\n你好\n"))
			return
		}
		w.WriteHeader(http.StatusOK)
	})

	key := domain.ReviewSubtitleObjectKey(domain.NewReviewID())
	content := []byte("1\n00:00:00,000 --> 00:00:01,000\n你好\n")
	require.NoError(t, store.PutSubtitle(context.Background(), key, content))
	require.Equal(t, http.MethodPut, seenMethod)
	require.Equal(t, "/review-bucket/"+key, seenPath)
	require.Equal(t, service.ReviewSubtitleContentType, seenContentType)
	require.Equal(t, content, seenBody)

	got, err := store.GetSubtitle(context.Background(), key)
	require.NoError(t, err)
	require.Equal(t, content, got)
	require.Equal(t, http.MethodGet, seenMethod)

	require.NoError(t, store.Delete(context.Background(), key))
	require.Equal(t, http.MethodDelete, seenMethod)

	require.ErrorIs(t, store.PutSubtitle(context.Background(), "", content), errEmptyReviewKey)
	_, err = store.GetSubtitle(context.Background(), "")
	require.ErrorIs(t, err, errEmptyReviewKey)
	require.ErrorIs(t, store.Delete(context.Background(), ""), errEmptyReviewKey)

	// 超 2MB 的字幕在发网络请求之前就被拒。
	oversized := make([]byte, domain.MaxReviewSubtitleBytes+1)
	require.Error(t, store.PutSubtitle(context.Background(), key, oversized))
}

func TestS3ReviewBlobStore_GetSubtitleNotFound(t *testing.T) {
	t.Parallel()

	store := newTestReviewBlobStore(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `<?xml version="1.0" encoding="UTF-8"?><Error><Code>NoSuchKey</Code><Message>The specified key does not exist.</Message><RequestId>test</RequestId></Error>`)
	})

	_, err := store.GetSubtitle(context.Background(), domain.ReviewSubtitleObjectKey(domain.NewReviewID()))
	require.ErrorIs(t, err, service.ErrReviewObjectNotFound)
}

func TestReviewBlobStoreConfig_Defaults(t *testing.T) {
	t.Parallel()

	cfg := &service.ReviewBlobStoreConfig{}
	require.Equal(t, 2*time.Hour, cfg.PutExpiry())
	require.Equal(t, 12*time.Hour, cfg.GetExpiry())
	cfg.PresignPutExpiry = 45 * time.Minute
	cfg.PresignGetExpiry = 6 * time.Hour
	require.Equal(t, 45*time.Minute, cfg.PutExpiry())
	require.Equal(t, 6*time.Hour, cfg.GetExpiry())

	var nilCfg *service.ReviewBlobStoreConfig
	require.Equal(t, 2*time.Hour, nilCfg.PutExpiry())
	require.Equal(t, 12*time.Hour, nilCfg.GetExpiry())
	require.False(t, nilCfg.IsConfigured())
}

// fakeReviewS3 是一个只够 HealthCheck 用的小 S3：PUT/GET(含 Range)/HEAD/DELETE。
// key 从路径里剥掉 bucket 前缀取，与 ForcePathStyle=true 的真实请求一致。
func fakeReviewS3(t *testing.T, denyPresignedGET bool) (http.HandlerFunc, func() map[string][]byte) {
	t.Helper()
	objects := map[string][]byte{}
	handler := func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimPrefix(r.URL.Path, "/review-bucket/")
		switch r.Method {
		case http.MethodPut:
			body, _ := io.ReadAll(r.Body)
			objects[key] = body
			w.WriteHeader(http.StatusOK)
		case http.MethodHead:
			if _, ok := objects[key]; !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Length", strconv.Itoa(len(objects[key])))
			w.WriteHeader(http.StatusOK)
		case http.MethodDelete:
			delete(objects, key)
			w.WriteHeader(http.StatusNoContent)
		case http.MethodGet:
			// 带签名参数的就是浏览器的现签 GET；不带的是 SDK 内部的 GetObject。
			if denyPresignedGET && r.URL.Query().Get("X-Amz-Signature") != "" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			body, ok := objects[key]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			if rangeHeader := r.Header.Get("Range"); rangeHeader != "" {
				if len(body) < 4 {
					w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
					return
				}
				w.Header().Set("Content-Range", "bytes 0-3/"+strconv.Itoa(len(body)))
				w.WriteHeader(http.StatusPartialContent)
				_, _ = w.Write(body[:4])
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(body)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}
	return handler, func() map[string][]byte { return objects }
}

func TestS3ReviewBlobStore_HealthCheckRoundTrip(t *testing.T) {
	t.Parallel()

	handler, objects := fakeReviewS3(t, false)
	store := newTestReviewBlobStore(t, handler)

	require.NoError(t, store.HealthCheck(context.Background()))
	// 探针必须自清理，不能在桶里留垃圾
	require.Empty(t, objects(), "健康检查后不应残留探针对象")
}

func TestS3ReviewBlobStore_HealthCheckFailsOnPresignedGET(t *testing.T) {
	t.Parallel()

	// 签名能生成、但 GET 被拒（典型：endpoint 不通公网、或桶策略只给写不给读）
	handler, _ := fakeReviewS3(t, true)
	store := newTestReviewBlobStore(t, handler)

	err := store.HealthCheck(context.Background())
	require.Error(t, err)
	require.Contains(t, err.Error(), "现签 GET 失败")
}
