package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"go.uber.org/zap"
)

// settingKeyReviewStorageConfig 是审片对象存储设置的 settings 表键。
const settingKeyReviewStorageConfig = "review_storage_config"

// ErrReviewStorageIncomplete 表示开关已打开但桶/凭证不全。
var ErrReviewStorageIncomplete = errors.New("review storage is enabled but bucket/access_key_id/secret_access_key are incomplete")

// ReviewStorageFactory 由 repository 层提供，把配置变成可用的 ReviewBlobStore。
// 与 ImageStorageFactory 同样的注入方式，避免 service 反向依赖 repository。
type ReviewStorageFactory func(ctx context.Context, cfg *ReviewBlobStoreConfig) (ReviewBlobStore, error)

// ReviewStorageSettings 是后台可编辑的审片对象存储配置。
//
// 刻意不复用 image_storage：那一段在现网是关闭的（走 URL 透传），审片不能依赖它启用。
// 两套配置各自独立，代价只是多填一次；收益是审片存储挂了不会连带异步生图。
type ReviewStorageSettings struct {
	Enabled bool `json:"enabled"`

	Endpoint        string `json:"endpoint"`
	Region          string `json:"region"`
	Bucket          string `json:"bucket"`
	AccessKeyID     string `json:"access_key_id"`
	SecretAccessKey string `json:"secret_access_key,omitempty"` //nolint:revive // field name follows AWS convention
	ForcePathStyle  bool   `json:"force_path_style"`

	// 签名有效期。慢网传 300MB 要留足，默认 PUT 2 小时、GET 12 小时。
	PresignPutHours int `json:"presign_put_hours"`
	PresignGetHours int `json:"presign_get_hours"`
}

// ReviewStorageSettingService 读写后台设置，并把结果解析成可直接用的存储实现。
//
// 解析结果带缓存：审片每个请求都要拿存储，不能每次都查库。保存设置时 Invalidate，
// 下一次调用即重建客户端——这就是"后台改完立即生效、无需重启"的实现。
type ReviewStorageSettingService struct {
	settingRepo SettingRepository
	encryptor   SecretEncryptor
	backup      *BackupService
	factory     ReviewStorageFactory

	// fallback 是 config.yaml 里的 review_storage。后台从未保存过设置时沿用它，
	// 保证只用配置文件部署的环境不被打断。
	fallback config.ReviewStorageConfig

	mu       sync.Mutex
	resolved bool
	store    ReviewBlobStore
}

func NewReviewStorageSettingService(
	settingRepo SettingRepository,
	encryptor SecretEncryptor,
	backup *BackupService,
	factory ReviewStorageFactory,
	fallback config.ReviewStorageConfig,
) *ReviewStorageSettingService {
	return &ReviewStorageSettingService{
		settingRepo: settingRepo,
		encryptor:   encryptor,
		backup:      backup,
		factory:     factory,
		fallback:    fallback,
	}
}

// Store 返回当前生效的存储实现。未启用/未配置时返回降级实现：
// 审片路由照常注册，调用方得到明确的 503，而不是 nil panic。
//
// 注意返回的永远是同一个对象（设置未变时），调用方可安全地在循环里反复取用。
func (s *ReviewStorageSettingService) Store() ReviewBlobStore {
	if s == nil {
		return NewUnavailableReviewBlobStore()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.resolved {
		return s.store
	}

	s.resolved = true
	s.store = NewUnavailableReviewBlobStore()

	settings, err := s.load(context.Background())
	if err != nil {
		logger.L().Warn("review_storage.settings_load_failed; review upload/download stays unavailable", zap.Error(err))
		return s.store
	}
	var cfg *ReviewBlobStoreConfig
	if settings == nil {
		// 从未保存过后台设置：沿用 config.yaml（明文密钥，不解密）。
		if !s.fallback.Enabled {
			return s.store
		}
		cfg = cfgFromConfig(s.fallback)
	} else {
		if !settings.Enabled {
			return s.store
		}
		cfg, err = s.toConfig(context.Background(), settings)
		if err != nil {
			logger.L().Warn("review_storage.settings_invalid; review upload/download stays unavailable", zap.Error(err))
			return s.store
		}
	}
	if !cfg.IsConfigured() {
		logger.L().Warn("review_storage is enabled but not fully configured")
		return s.store
	}
	store, err := s.factory(context.Background(), cfg)
	if err != nil {
		logger.L().Error("review_storage.client_build_failed; review upload/download stays unavailable", zap.Error(err))
		return s.store
	}
	s.store = store
	return s.store
}

// Invalidate 丢弃缓存，使下一次调用按最新设置重建。
func (s *ReviewStorageSettingService) Invalidate() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.resolved = false
	s.store = nil
	s.mu.Unlock()
}

// Get 返回后台设置（SecretAccessKey 已脱敏）。从未保存过时返回 config.yaml 的等价值。
// 返回值经过 normalize：前端直接显示生效值（签名有效期 2h/12h），不必自己补默认。
func (s *ReviewStorageSettingService) Get(ctx context.Context) (*ReviewStorageSettings, error) {
	settings, err := s.load(ctx)
	if err != nil {
		return nil, err
	}
	if settings == nil {
		settings = reviewSettingsFromConfig(s.fallback)
	}
	normalizeReviewStorageSettings(settings)
	settings.SecretAccessKey = ""
	return settings, nil
}

// SecretConfigured 供前端展示"已配置"占位符。
func (s *ReviewStorageSettingService) SecretConfigured(ctx context.Context) bool {
	settings, err := s.load(ctx)
	if err != nil || settings == nil {
		return s.fallback.SecretAccessKey != ""
	}
	return settings.SecretAccessKey != ""
}

// Update 保存设置并立即生效。SecretAccessKey 留空表示沿用已保存的值。
func (s *ReviewStorageSettingService) Update(ctx context.Context, in ReviewStorageSettings) (*ReviewStorageSettings, error) {
	normalizeReviewStorageSettings(&in)

	switch {
	case in.SecretAccessKey == "":
		if old, err := s.load(ctx); err == nil && old != nil {
			in.SecretAccessKey = old.SecretAccessKey
		}
	default:
		// 拒绝用自动生成的临时密钥加密：重启后密文无法解密。与备份/图片存储共用同一把密钥。
		if s.backup == nil || !s.backup.EncryptionKeyConfigured() {
			return nil, ErrSecretEncryptionKeyNotConfigured
		}
		encrypted, err := s.encryptor.Encrypt(in.SecretAccessKey)
		if err != nil {
			return nil, fmt.Errorf("encrypt review storage secret: %w", err)
		}
		in.SecretAccessKey = encrypted
	}

	data, err := json.Marshal(in)
	if err != nil {
		return nil, fmt.Errorf("marshal review storage settings: %w", err)
	}
	if err := s.settingRepo.Set(ctx, settingKeyReviewStorageConfig, string(data)); err != nil {
		return nil, fmt.Errorf("save review storage settings: %w", err)
	}
	s.Invalidate()

	in.SecretAccessKey = ""
	return &in, nil
}

// TestConnection 用给定设置做一次真实往返：写一个探针对象、现签读回、Range 读、再删掉。
//
// 刻意不学 image_storage 的"只构造 client"——那里 endpoint 写错、桶名不存在、AK 没权限
// 都返回成功，是个假绿灯。审片要的是"能传能播"，必须真跑一遍。
// 与 Update 一样，SecretAccessKey 留空表示沿用已保存的值。
func (s *ReviewStorageSettingService) TestConnection(ctx context.Context, in ReviewStorageSettings) error {
	normalizeReviewStorageSettings(&in)
	if in.SecretAccessKey == "" {
		old, err := s.load(ctx)
		if err == nil && old != nil {
			in.SecretAccessKey = old.SecretAccessKey
		}
	}
	cfg, err := s.toConfig(ctx, &in)
	if err != nil {
		return err
	}
	if !cfg.IsConfigured() {
		return ErrReviewStorageIncomplete
	}
	store, err := s.factory(ctx, cfg)
	if err != nil {
		return err
	}
	return store.HealthCheck(ctx)
}

// cfgFromConfig 把 config.yaml 的原始配置映射成运行时配置。
// 走这条路的密钥是明文（未经过后台保存），不解密。
func cfgFromConfig(cfg config.ReviewStorageConfig) *ReviewBlobStoreConfig {
	return &ReviewBlobStoreConfig{
		Endpoint:         cfg.Endpoint,
		Region:           cfg.Region,
		Bucket:           cfg.Bucket,
		AccessKeyID:      cfg.AccessKeyID,
		SecretAccessKey:  cfg.SecretAccessKey,
		ForcePathStyle:   cfg.ForcePathStyle,
		PresignPutExpiry: hoursToDuration(cfg.PresignPutHours, 2),
		PresignGetExpiry: hoursToDuration(cfg.PresignGetHours, 12),
	}
}

func (s *ReviewStorageSettingService) toConfig(ctx context.Context, in *ReviewStorageSettings) (*ReviewBlobStoreConfig, error) {
	cfg := &ReviewBlobStoreConfig{
		Endpoint:         in.Endpoint,
		Region:           in.Region,
		Bucket:           in.Bucket,
		AccessKeyID:      in.AccessKeyID,
		SecretAccessKey:  in.SecretAccessKey,
		ForcePathStyle:   in.ForcePathStyle,
		PresignPutExpiry: hoursToDuration(in.PresignPutHours, 2),
		PresignGetExpiry: hoursToDuration(in.PresignGetHours, 12),
	}
	if cfg.SecretAccessKey != "" {
		decrypted, err := s.encryptor.Decrypt(cfg.SecretAccessKey)
		if err != nil {
			// 兼容未加密的旧值（例如直接写在 config.yaml 的明文），与备份配置一致。
			logger.L().Warn("review_storage secret decrypt failed; treating the stored value as plaintext", zap.Error(err))
		} else {
			cfg.SecretAccessKey = decrypted
		}
	}
	return cfg, nil
}

// load 读出后台设置；从未保存过时返回 nil。
func (s *ReviewStorageSettingService) load(ctx context.Context) (*ReviewStorageSettings, error) {
	if s.settingRepo == nil {
		return nil, nil //nolint:nilnil // no repository means no stored settings
	}
	raw, err := s.settingRepo.GetValue(ctx, settingKeyReviewStorageConfig)
	if err != nil || strings.TrimSpace(raw) == "" {
		return nil, nil //nolint:nilnil // never configured is a valid state
	}
	var settings ReviewStorageSettings
	if err := json.Unmarshal([]byte(raw), &settings); err != nil {
		return nil, fmt.Errorf("parse review storage settings: %w", err)
	}
	return &settings, nil
}

func reviewSettingsFromConfig(cfg config.ReviewStorageConfig) *ReviewStorageSettings {
	return &ReviewStorageSettings{
		Enabled:         cfg.Enabled,
		Endpoint:        cfg.Endpoint,
		Region:          cfg.Region,
		Bucket:          cfg.Bucket,
		AccessKeyID:     cfg.AccessKeyID,
		SecretAccessKey: cfg.SecretAccessKey,
		ForcePathStyle:  cfg.ForcePathStyle,
		PresignPutHours: cfg.PresignPutHours,
		PresignGetHours: cfg.PresignGetHours,
	}
}

func normalizeReviewStorageSettings(in *ReviewStorageSettings) {
	in.Endpoint = strings.TrimSpace(in.Endpoint)
	in.Region = strings.TrimSpace(in.Region)
	in.Bucket = strings.TrimSpace(in.Bucket)
	in.AccessKeyID = strings.TrimSpace(in.AccessKeyID)
	in.SecretAccessKey = strings.TrimSpace(in.SecretAccessKey)
	if in.PresignPutHours <= 0 {
		in.PresignPutHours = 2
	}
	if in.PresignGetHours <= 0 {
		in.PresignGetHours = 12
	}
}

func hoursToDuration(hours, fallback int) time.Duration {
	if hours <= 0 {
		hours = fallback
	}
	return time.Duration(hours) * time.Hour
}

// dynamicReviewBlobStore 把"每次调用都解析一次当前设置"伪装成普通 ReviewBlobStore。
//
// 这样 ReviewService 与 handler 完全不用知道设置是运行时可变的，wire 也不必来回改签名；
// 后台保存新设置后 Invalidate，下一个请求自然用上新桶。
type dynamicReviewBlobStore struct {
	settings *ReviewStorageSettingService
}

var _ ReviewBlobStore = dynamicReviewBlobStore{}

// NewDynamicReviewBlobStore 返回一个跟随后台设置变化的存储门面。
func NewDynamicReviewBlobStore(settings *ReviewStorageSettingService) ReviewBlobStore {
	return dynamicReviewBlobStore{settings: settings}
}

func (d dynamicReviewBlobStore) current() ReviewBlobStore {
	if d.settings == nil {
		return NewUnavailableReviewBlobStore()
	}
	return d.settings.Store()
}

func (d dynamicReviewBlobStore) PresignProxyUpload(ctx context.Context, key string, expiry time.Duration) (string, error) {
	return d.current().PresignProxyUpload(ctx, key, expiry)
}

func (d dynamicReviewBlobStore) PresignProxyDownload(ctx context.Context, key string, expiry time.Duration) (string, error) {
	return d.current().PresignProxyDownload(ctx, key, expiry)
}

func (d dynamicReviewBlobStore) PutSubtitle(ctx context.Context, key string, data []byte) error {
	return d.current().PutSubtitle(ctx, key, data)
}

func (d dynamicReviewBlobStore) GetSubtitle(ctx context.Context, key string) ([]byte, error) {
	return d.current().GetSubtitle(ctx, key)
}

func (d dynamicReviewBlobStore) Delete(ctx context.Context, key string) error {
	return d.current().Delete(ctx, key)
}

func (d dynamicReviewBlobStore) StatObject(ctx context.Context, key string) (int64, error) {
	return d.current().StatObject(ctx, key)
}

func (d dynamicReviewBlobStore) HealthCheck(ctx context.Context) error {
	return d.current().HealthCheck(ctx)
}
