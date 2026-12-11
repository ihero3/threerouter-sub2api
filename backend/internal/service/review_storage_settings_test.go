package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
)

// reviewSettingRepoStub 只实现本文件用到的四个方法。
// 仓库里已有的 mockSettingRepo 挂在 //go:build unit 下，默认测试跑不到，这里自带一个。
type reviewSettingRepoStub struct{ data map[string]string }

func newReviewSettingRepo() *reviewSettingRepoStub {
	return &reviewSettingRepoStub{data: map[string]string{}}
}

func (s *reviewSettingRepoStub) Get(context.Context, string) (*Setting, error) {
	return nil, ErrSettingNotFound
}

func (s *reviewSettingRepoStub) GetValue(_ context.Context, key string) (string, error) {
	return s.data[key], nil
}

func (s *reviewSettingRepoStub) Set(_ context.Context, key, value string) error {
	s.data[key] = value
	return nil
}

func (s *reviewSettingRepoStub) GetMultiple(_ context.Context, keys []string) (map[string]string, error) {
	out := make(map[string]string, len(keys))
	for _, k := range keys {
		out[k] = s.data[k]
	}
	return out, nil
}

func (s *reviewSettingRepoStub) SetMultiple(_ context.Context, settings map[string]string) error {
	for k, v := range settings {
		s.data[k] = v
	}
	return nil
}

func (s *reviewSettingRepoStub) GetAll(context.Context) (map[string]string, error) {
	out := make(map[string]string, len(s.data))
	for k, v := range s.data {
		out[k] = v
	}
	return out, nil
}

func (s *reviewSettingRepoStub) Delete(_ context.Context, key string) error {
	delete(s.data, key)
	return nil
}

// fakeReviewEncryptor 用固定前缀模拟加解密，只验证"存的是密文、用的是明文"这条契约。
type fakeReviewEncryptor struct{}

func (fakeReviewEncryptor) Encrypt(plaintext string) (string, error) { return "enc:" + plaintext, nil }

func (fakeReviewEncryptor) Decrypt(ciphertext string) (string, error) {
	if after, ok := strings.CutPrefix(ciphertext, "enc:"); ok {
		return after, nil
	}
	return "", errors.New("not encrypted")
}

// reviewBlobStub 只是占位，让工厂有东西可返回。
type reviewBlobStub struct{ tag string }

func (reviewBlobStub) PresignProxyUpload(context.Context, string, time.Duration) (string, error) {
	return "put://" + "stub", nil
}

func (reviewBlobStub) PresignProxyDownload(context.Context, string, time.Duration) (string, error) {
	return "get://stub", nil
}

func (reviewBlobStub) PutSubtitle(context.Context, string, []byte) error { return nil }

func (reviewBlobStub) GetSubtitle(context.Context, string) ([]byte, error) {
	return nil, ErrReviewObjectNotFound
}

func (reviewBlobStub) Delete(context.Context, string) error { return nil }
func (reviewBlobStub) StatObject(context.Context, string) (int64, error) {
	return 0, ErrReviewObjectNotFound
}
func (reviewBlobStub) HealthCheck(context.Context) error { return nil }

func seedReviewStorage(t *testing.T, repo *reviewSettingRepoStub, settings ReviewStorageSettings) {
	t.Helper()
	raw, err := json.Marshal(settings)
	if err != nil {
		t.Fatalf("marshal seed: %v", err)
	}
	repo.data[settingKeyReviewStorageConfig] = string(raw)
}

func TestReviewStorageStoreUnavailableWhenDisabled(t *testing.T) {
	repo := newReviewSettingRepo()
	seedReviewStorage(t, repo, ReviewStorageSettings{
		Enabled:     false,
		Endpoint:    "https://oss-cn-beijing.aliyuncs.com",
		Region:      "cn-beijing",
		Bucket:      "threevideo",
		AccessKeyID: "ak",
		// SecretAccessKey 没有也不该被使用：开关是关的
	})

	built := 0
	svc := NewReviewStorageSettingService(repo, fakeReviewEncryptor{}, nil, func(context.Context, *ReviewBlobStoreConfig) (ReviewBlobStore, error) {
		built++
		return reviewBlobStub{}, nil
	}, config.ReviewStorageConfig{})

	store := svc.Store()
	if built != 0 {
		t.Fatalf("开关关闭时不应构造客户端，实际构造了 %d 次", built)
	}
	if _, err := store.PresignProxyUpload(context.Background(), "reviews/rv_x/proxy.mp4", 0); err == nil {
		t.Fatal("未启用时 PresignProxyUpload 必须返回错误，不能静默成功")
	} else {
		var re *ReviewError
		if !errors.As(err, &re) || re.Status != 503 {
			t.Fatalf("期望 503 ReviewError，实际 %#v", err)
		}
	}
}

func TestReviewStorageStoreBuildsFromSavedSettingsAndDecrypts(t *testing.T) {
	repo := newReviewSettingRepo()
	seedReviewStorage(t, repo, ReviewStorageSettings{
		Enabled:         true,
		Endpoint:        "https://oss-cn-beijing.aliyuncs.com",
		Region:          "cn-beijing",
		Bucket:          "threevideo",
		AccessKeyID:     "LTAI-test",
		SecretAccessKey: "enc:secret-plain",
		PresignPutHours: 3,
		PresignGetHours: 9,
	})

	var got *ReviewBlobStoreConfig
	svc := NewReviewStorageSettingService(repo, fakeReviewEncryptor{}, nil, func(_ context.Context, cfg *ReviewBlobStoreConfig) (ReviewBlobStore, error) {
		got = cfg
		return reviewBlobStub{}, nil
	}, config.ReviewStorageConfig{})

	if _, err := svc.Store().PresignProxyUpload(context.Background(), "reviews/rv_x/proxy.mp4", 0); err != nil {
		t.Fatalf("已配置时不应报错: %v", err)
	}
	if got == nil {
		t.Fatal("工厂没有被调用")
	}
	if got.Bucket != "threevideo" || got.Region != "cn-beijing" || got.Endpoint != "https://oss-cn-beijing.aliyuncs.com" {
		t.Fatalf("工厂收到的配置不对: %#v", got)
	}
	if got.SecretAccessKey != "secret-plain" {
		t.Fatalf("工厂必须收到解密后的密钥，实际 %q", got.SecretAccessKey)
	}
	if got.PutExpiry() != 3*time.Hour || got.GetExpiry() != 9*time.Hour {
		t.Fatalf("签名有效期没有按设置生效: put=%v get=%v", got.PutExpiry(), got.GetExpiry())
	}

	// 缓存：再取一次不应重复构造
	svc.Store()
	// 这里只验证没有 panic 与配置稳定，构造次数由 Invalidate 用例覆盖
}

func TestReviewStorageInvalidateRebuildsAfterSettingsChange(t *testing.T) {
	repo := newReviewSettingRepo()
	seedReviewStorage(t, repo, ReviewStorageSettings{
		Enabled:         true,
		Bucket:          "bucket-a",
		AccessKeyID:     "ak",
		SecretAccessKey: "enc:sk",
	})

	var buckets []string
	svc := NewReviewStorageSettingService(repo, fakeReviewEncryptor{}, nil, func(_ context.Context, cfg *ReviewBlobStoreConfig) (ReviewBlobStore, error) {
		buckets = append(buckets, cfg.Bucket)
		return reviewBlobStub{}, nil
	}, config.ReviewStorageConfig{})

	svc.Store()
	if len(buckets) != 1 || buckets[0] != "bucket-a" {
		t.Fatalf("首次构造应使用 bucket-a，实际 %v", buckets)
	}

	// 改设置后必须 Invalidate 才重建——这就是后台保存后立即生效的机制
	seedReviewStorage(t, repo, ReviewStorageSettings{
		Enabled:         true,
		Bucket:          "bucket-b",
		AccessKeyID:     "ak",
		SecretAccessKey: "enc:sk",
	})
	svc.Store()
	if len(buckets) != 1 {
		t.Fatalf("未 Invalidate 时不应重建，实际构造 %d 次", len(buckets))
	}

	svc.Invalidate()
	svc.Store()
	if len(buckets) != 2 || buckets[1] != "bucket-b" {
		t.Fatalf("Invalidate 后应改用 bucket-b，实际 %v", buckets)
	}
}

func TestReviewStorageGetMasksSecretAndFillsDefaults(t *testing.T) {
	repo := newReviewSettingRepo()
	seedReviewStorage(t, repo, ReviewStorageSettings{
		Enabled:         true,
		Bucket:          "threevideo",
		AccessKeyID:     "ak",
		SecretAccessKey: "enc:sk",
	})

	svc := NewReviewStorageSettingService(repo, fakeReviewEncryptor{}, nil, nil, config.ReviewStorageConfig{})
	got, err := svc.Get(context.Background())
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.SecretAccessKey != "" {
		t.Fatal("Get 必须脱敏 SecretAccessKey")
	}
	if got.PresignPutHours != 2 || got.PresignGetHours != 12 {
		t.Fatalf("签名有效期默认值不对: put=%d get=%d", got.PresignPutHours, got.PresignGetHours)
	}
	if !svc.SecretConfigured(context.Background()) {
		t.Fatal("已存过密钥时 SecretConfigured 应为 true")
	}
}

func TestReviewStorageFallbackToConfigWhenNeverSaved(t *testing.T) {
	repo := newReviewSettingRepo() // 空库
	var got *ReviewBlobStoreConfig
	svc := NewReviewStorageSettingService(repo, fakeReviewEncryptor{}, nil, func(_ context.Context, cfg *ReviewBlobStoreConfig) (ReviewBlobStore, error) {
		got = cfg
		return reviewBlobStub{}, nil
	}, config.ReviewStorageConfig{
		Enabled:         true,
		Endpoint:        "https://oss-cn-beijing.aliyuncs.com",
		Region:          "cn-beijing",
		Bucket:          "from-yaml",
		AccessKeyID:     "ak-yaml",
		SecretAccessKey: "plaintext-yaml",
	})

	svc.Store()
	if got == nil || got.Bucket != "from-yaml" {
		t.Fatalf("从未保存设置时应回落到 config.yaml，实际 %#v", got)
	}
	if got.SecretAccessKey != "plaintext-yaml" {
		t.Fatalf("config.yaml 的明文密钥不应被解密改写，实际 %q", got.SecretAccessKey)
	}
}
