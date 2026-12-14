package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"math/big"
	"net"
	"net/smtp"
	"net/url"
	"strconv"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

var (
	ErrEmailNotConfigured    = infraerrors.ServiceUnavailable("EMAIL_NOT_CONFIGURED", "email service not configured")
	ErrInvalidVerifyCode     = infraerrors.BadRequest("INVALID_VERIFY_CODE", "invalid or expired verification code")
	ErrVerifyCodeTooFrequent = infraerrors.TooManyRequests("VERIFY_CODE_TOO_FREQUENT", "please wait before requesting a new code")
	ErrVerifyCodeMaxAttempts = infraerrors.TooManyRequests("VERIFY_CODE_MAX_ATTEMPTS", "too many failed attempts, please request a new code")

	// 每日发信额度已用尽：防止公开接口被刷导致 SMTP 服务商配额（如 Gmail 500/天）被打爆。
	ErrEmailDailyLimitReached = infraerrors.TooManyRequests("EMAIL_DAILY_LIMIT_REACHED", "daily email sending limit reached, please try again later")

	// Password reset errors
	ErrInvalidResetToken = infraerrors.BadRequest("INVALID_RESET_TOKEN", "invalid or expired password reset token")
)

// EmailCache defines cache operations for email service
type EmailCache interface {
	GetVerificationCode(ctx context.Context, email string) (*VerificationCodeData, error)
	SetVerificationCode(ctx context.Context, email string, data *VerificationCodeData, ttl time.Duration) error
	DeleteVerificationCode(ctx context.Context, email string) error
	// IncrVerificationCodeAttempts atomically increments the attempt counter of an
	// existing code and returns the new count. Returns an error if the code is missing.
	IncrVerificationCodeAttempts(ctx context.Context, email string) (int, error)

	// Notify email verification code methods
	GetNotifyVerifyCode(ctx context.Context, email string) (*VerificationCodeData, error)
	SetNotifyVerifyCode(ctx context.Context, email string, data *VerificationCodeData, ttl time.Duration) error
	DeleteNotifyVerifyCode(ctx context.Context, email string) error
	IncrNotifyVerifyCodeAttempts(ctx context.Context, email string) (int, error)

	// Password reset token methods
	GetPasswordResetToken(ctx context.Context, email string) (*PasswordResetTokenData, error)
	SetPasswordResetToken(ctx context.Context, email string, data *PasswordResetTokenData, ttl time.Duration) error
	DeletePasswordResetToken(ctx context.Context, email string) error
	// ConsumePasswordResetToken atomically compares the stored token hash with
	// tokenHash and deletes it on match. Only one concurrent caller can succeed.
	ConsumePasswordResetToken(ctx context.Context, email, tokenHash string) (bool, error)

	// Password reset email cooldown methods
	// Returns true if in cooldown period (email was sent recently)
	IsPasswordResetEmailInCooldown(ctx context.Context, email string) bool
	SetPasswordResetEmailCooldown(ctx context.Context, email string, ttl time.Duration) error

	// Notify code rate limiting per user
	IncrNotifyCodeUserRate(ctx context.Context, userID int64, window time.Duration) (int64, error)
	GetNotifyCodeUserRate(ctx context.Context, userID int64) (int64, error)

	// 每日发信计数（按 scopeKey 区分全局/单个收件人），返回当日累计次数。
	// 用于给公开邮件接口兜底，避免 SMTP 配额被刷爆。
	IncrEmailDailySendCount(ctx context.Context, scopeKey string) (int64, error)

	// SMTP 账号失败冷却：多账号轮换时跳过冷却中的账号。
	IsSMTPAccountInCooldown(ctx context.Context, accountKey string) bool
	SetSMTPAccountCooldown(ctx context.Context, accountKey string, ttl time.Duration) error
}

// VerificationCodeData represents verification code data
type VerificationCodeData struct {
	Code      string
	Attempts  int
	CreatedAt time.Time
	ExpiresAt time.Time // absolute expiry; used to preserve remaining TTL when updating attempts
}

// PasswordResetTokenData represents password reset token data
type PasswordResetTokenData struct {
	// Token holds the hex-encoded SHA-256 hash of the reset token (never the plaintext).
	Token     string
	CreatedAt time.Time
}

const (
	verifyCodeTTL         = 15 * time.Minute
	verifyCodeCooldown    = 1 * time.Minute
	maxVerifyCodeAttempts = 5

	// Password reset token settings
	passwordResetTokenTTL = 30 * time.Minute

	// Password reset email cooldown (prevent email bombing)
	passwordResetEmailCooldown = 30 * time.Second

	// 每日发信总量上限，防止公开接口被刷导致 SMTP 服务商日配额被打爆：
	// 单个收件人每天最多 10 封（验证码/重置邮件足够），全站每天最多 500 封
	// （对齐个人 Gmail 的 500/天；改用 Google Workspace 或专业 ESP 后可上调）。
	emailDailyRecipientSendLimit = 10
	emailDailyGlobalSendLimit    = 500

	// 多账号轮换相关：
	// - 每个账号默认 500 封/天（个人 Gmail 额度），可在后台按账号调整。
	// - 命中服务商额度/限流错误后冷却 6 小时；认证或连接错误冷却 15 分钟，
	//   冷却期内轮换直接跳过该账号，避免每次发信都先撞一次坏账号。
	smtpAccountDefaultDailyLimit = 500
	smtpAccountDailyLimitMin     = 1
	smtpAccountDailyLimitMax     = 5000
	smtpAccountQuotaCooldown     = 6 * time.Hour
	smtpAccountFailureCooldown   = 15 * time.Minute
)

// SMTPConfig SMTP配置
type SMTPConfig struct {
	Host     string
	Port     int
	Username string
	Password string
	From     string
	FromName string
	UseTLS   bool
}

// SMTPAccountSetting 一组可参与轮换的 SMTP 账号配置。
// 持久化为 smtp_accounts（JSON 数组）；非空时优先于单账号配置。
type SMTPAccountSetting struct {
	ID         string
	Host       string
	Port       int
	Username   string
	Password   string
	From       string
	FromName   string
	UseTLS     bool
	Enabled    bool
	DailyLimit int
}

// smtpAccountJSON 是 smtp_accounts 的持久化格式。
// Disabled 取反存储，保证老数据缺少该字段时默认启用。
type smtpAccountJSON struct {
	ID         string `json:"id,omitempty"`
	Host       string `json:"host"`
	Port       int    `json:"port"`
	Username   string `json:"username"`
	Password   string `json:"password"`
	From       string `json:"from"`
	FromName   string `json:"from_name"`
	UseTLS     bool   `json:"use_tls"`
	Disabled   bool   `json:"disabled"`
	DailyLimit int    `json:"daily_limit"`
}

// EmailService 邮件服务
type EmailService struct {
	settingRepo              SettingRepository
	cache                    EmailCache
	notificationEmailService *NotificationEmailService
}

// NewEmailService 创建邮件服务实例
func NewEmailService(settingRepo SettingRepository, cache EmailCache) *EmailService {
	return &EmailService{
		settingRepo: settingRepo,
		cache:       cache,
	}
}

func (s *EmailService) SetNotificationEmailService(notificationEmailService *NotificationEmailService) {
	s.notificationEmailService = notificationEmailService
}

func firstEmailLocale(locales []string) string {
	if len(locales) == 0 {
		return ""
	}
	return strings.TrimSpace(locales[0])
}

func emailRecipientName(email string) string {
	trimmed := strings.TrimSpace(email)
	if trimmed == "" {
		return ""
	}
	if at := strings.Index(trimmed, "@"); at > 0 {
		return trimmed[:at]
	}
	return trimmed
}

// GetSMTPConfig 从数据库获取SMTP配置
func (s *EmailService) GetSMTPConfig(ctx context.Context) (*SMTPConfig, error) {
	keys := []string{
		SettingKeySMTPHost,
		SettingKeySMTPPort,
		SettingKeySMTPUsername,
		SettingKeySMTPPassword,
		SettingKeySMTPFrom,
		SettingKeySMTPFromName,
		SettingKeySMTPUseTLS,
	}

	settings, err := s.settingRepo.GetMultiple(ctx, keys)
	if err != nil {
		return nil, fmt.Errorf("get smtp settings: %w", err)
	}

	host := strings.TrimSpace(settings[SettingKeySMTPHost])
	if host == "" {
		return nil, ErrEmailNotConfigured
	}

	port := 587 // 默认端口
	if portStr := settings[SettingKeySMTPPort]; portStr != "" {
		if p, err := strconv.Atoi(portStr); err == nil {
			port = p
		}
	}

	useTLS := settings[SettingKeySMTPUseTLS] == "true"

	return &SMTPConfig{
		Host:     host,
		Port:     port,
		Username: strings.TrimSpace(settings[SettingKeySMTPUsername]),
		Password: strings.TrimSpace(settings[SettingKeySMTPPassword]),
		From:     strings.TrimSpace(settings[SettingKeySMTPFrom]),
		FromName: strings.TrimSpace(settings[SettingKeySMTPFromName]),
		UseTLS:   useTLS,
	}, nil
}

// IsConfigured 判断当前是否已配置可用的发信后端，供同步接口在「入队前」快速失败。
//
// 背景：SendVerifyCodeAsync 只把任务丢进内存队列就返回成功，真正的配置错误发生在
// 异步 worker 里，用户拿到的仍是 200，于是「收不到验证码」变成不可诊断的静默故障。
// 这里复用 SendEmail 的判定口径（多账号轮换池优先，其次单账号 SMTP 配置），
// 保证「预检通过」和「真正发信」用的是同一套配置。
func (s *EmailService) IsConfigured(ctx context.Context) error {
	if s == nil || s.settingRepo == nil {
		return ErrEmailNotConfigured
	}
	accounts, err := s.GetSMTPAccounts(ctx)
	if err == nil && len(enabledSMTPAccounts(accounts)) > 0 {
		return nil
	}
	// 与 SendEmail 同一口径：轮换池为空时始终回落到单账号，
	// 不能因为「参与发信轮换」开关为 false 就判定成「邮件未配置」。
	if _, err := s.GetSMTPConfig(ctx); err != nil {
		return err
	}
	return nil
}

// SendEmail 发送邮件（使用数据库中保存的配置）。
// 配置了 smtp_accounts 时按账号轮换发信；否则回落到单账号配置。
func (s *EmailService) SendEmail(ctx context.Context, to, subject, body string) error {
	accounts, err := s.GetSMTPAccounts(ctx)
	if err != nil {
		return err
	}
	enabled := enabledSMTPAccounts(accounts)
	if len(enabled) == 0 {
		// 轮换池为空时**必须**回落到上方「SMTP 设置」的单账号。
		//
		// 2026-12-14 修复：原逻辑在这里用 singleSMTPInRotation 一票否决——
		// 「参与发信轮换」开关为 false 就直接返回 ErrEmailNotConfigured。结果是
		// smtp_host / username / password 全都配好了、后台 Test Connection 也显示
		// 成功，但真实发信一律失败：线上 47 次 EMAIL_NOT_CONFIGURED、10 天内没有
		// 一封验证码发出去，注册链路彻底静默中断。
		//
		// 「参与轮换」的语义只应该是「轮换池非空时，要不要把单账号也放进池子一起轮」。
		// 池子为空时连一个发信账号都没有，拒绝发信永远不是期望行为，所以这里始终回落。
		config, err := s.GetSMTPConfig(ctx)
		if err != nil {
			return err
		}
		if !s.singleSMTPInRotation(ctx) {
			slog.Warn("smtp rotation pool is empty and the single account is excluded from rotation; " +
				"falling back to the single SMTP account to keep mail deliverable")
		}
		if err := s.checkEmailDailySendQuota(ctx, to, emailDailyGlobalSendLimit); err != nil {
			return err
		}
		return s.SendEmailWithConfig(config, to, subject, body)
	}

	// 多账号与上方「SMTP 设置」的单账号**一起**参与轮换。此前只要列表非空就整组
	// 丢弃单账号配置（前端文案亦如此说明），导致最早配置的账号在加了多账号后
	// 再也不发信。现在把单账号作为池中普通成员，按 host+username 去重。
	pool := mergeSingleSMTPAccount(enabled, accounts, s.singleSMTPAccount(ctx))

	// 全站上限取池内各账号日额度的总和，既保留总量兜底，
	// 又不会因为固定的 500 把多账号的总容量压回单账号水平。
	globalLimit := 0
	for _, acc := range pool {
		globalLimit += acc.DailyLimit
	}
	if err := s.checkEmailDailySendQuota(ctx, to, globalLimit); err != nil {
		return err
	}
	return s.sendEmailWithRotation(ctx, pool, to, subject, body)
}

// GetSMTPAccounts 读取多账号轮换配置。未配置或解析失败时返回空切片，
// 调用方自动回落到单账号配置。
func (s *EmailService) GetSMTPAccounts(ctx context.Context) ([]SMTPAccountSetting, error) {
	if s == nil || s.settingRepo == nil {
		return nil, nil
	}
	raw, err := s.settingRepo.GetValue(ctx, SettingKeySMTPAccounts)
	if err != nil {
		if !errors.Is(err, ErrSettingNotFound) {
			slog.Warn("get smtp accounts failed; fallback to single smtp config", "error", err)
		}
		return nil, nil
	}
	return parseSMTPAccounts(raw), nil
}

// parseSMTPAccounts 解析 smtp_accounts JSON，并补全端口/额度默认值。
func parseSMTPAccounts(raw string) []SMTPAccountSetting {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "null" || trimmed == "[]" {
		return nil
	}
	var rows []smtpAccountJSON
	if err := json.Unmarshal([]byte(trimmed), &rows); err != nil {
		slog.Warn("parse smtp accounts failed", "error", err)
		return nil
	}
	accounts := make([]SMTPAccountSetting, 0, len(rows))
	for _, row := range rows {
		host := strings.TrimSpace(row.Host)
		if host == "" {
			continue
		}
		accounts = append(accounts, SMTPAccountSetting{
			ID:         strings.TrimSpace(row.ID),
			Host:       host,
			Port:       normalizeSMTPPort(row.Port),
			Username:   strings.TrimSpace(row.Username),
			Password:   strings.TrimSpace(row.Password),
			From:       strings.TrimSpace(row.From),
			FromName:   strings.TrimSpace(row.FromName),
			UseTLS:     row.UseTLS,
			Enabled:    !row.Disabled,
			DailyLimit: normalizeSMTPAccountDailyLimit(row.DailyLimit),
		})
	}
	return accounts
}

// marshalSMTPAccounts 序列化多账号配置，空列表序列化为 []。
func marshalSMTPAccounts(accounts []SMTPAccountSetting) (string, error) {
	rows := make([]smtpAccountJSON, 0, len(accounts))
	for _, acc := range accounts {
		host := strings.TrimSpace(acc.Host)
		if host == "" {
			continue
		}
		rows = append(rows, smtpAccountJSON{
			ID:         strings.TrimSpace(acc.ID),
			Host:       host,
			Port:       normalizeSMTPPort(acc.Port),
			Username:   strings.TrimSpace(acc.Username),
			Password:   strings.TrimSpace(acc.Password),
			From:       strings.TrimSpace(acc.From),
			FromName:   strings.TrimSpace(acc.FromName),
			UseTLS:     acc.UseTLS,
			Disabled:   !acc.Enabled,
			DailyLimit: normalizeSMTPAccountDailyLimit(acc.DailyLimit),
		})
	}
	raw, err := json.Marshal(rows)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func normalizeSMTPPort(port int) int {
	if port <= 0 || port > 65535 {
		return 587
	}
	return port
}

func normalizeSMTPAccountDailyLimit(limit int) int {
	if limit <= 0 {
		return smtpAccountDefaultDailyLimit
	}
	if limit > smtpAccountDailyLimitMax {
		return smtpAccountDailyLimitMax
	}
	return limit
}

func enabledSMTPAccounts(accounts []SMTPAccountSetting) []SMTPAccountSetting {
	enabled := make([]SMTPAccountSetting, 0, len(accounts))
	for _, acc := range accounts {
		if acc.Enabled && strings.TrimSpace(acc.Host) != "" {
			enabled = append(enabled, acc)
		}
	}
	return enabled
}

// singleSMTPInRotation 读取「上方单账号参与发信轮换」开关。
// 未设置或读取失败时按开启处理，保持旧行为；仅显式 "false" 才关闭。
func (s *EmailService) singleSMTPInRotation(ctx context.Context) bool {
	if s == nil || s.settingRepo == nil {
		return true
	}
	v, err := s.settingRepo.GetValue(ctx, SettingKeySMTPSingleInRotation)
	if err != nil {
		return true
	}
	return strings.TrimSpace(v) != "false"
}

// singleSMTPAccount 读取上方「SMTP 设置」并转成可参与轮换的账号。
// 未配置、读取失败或管理员已关闭「参与发信轮换」开关（smtp_single_in_rotation
// 显式为 "false"）时返回 nil，此时轮换池只含 smtp_accounts 列表（保持旧行为）。
//
// 每次发信会多一次轻量的设置查询：发信本身要连 SMTP，这个开销可忽略；刻意
// 不加缓存，让后台改密码 / 测试连接后立即生效。
func (s *EmailService) singleSMTPAccount(ctx context.Context) *SMTPAccountSetting {
	// 轮换开关：显式关闭时单账号彻底退出发信轮换。
	if !s.singleSMTPInRotation(ctx) {
		return nil
	}
	config, err := s.GetSMTPConfig(ctx)
	if err != nil || config == nil || strings.TrimSpace(config.Host) == "" {
		return nil
	}
	return &SMTPAccountSetting{
		// ID 留空：cacheKey() 会按 host+username 派生稳定标识，
		// 与列表里无 ID 的旧账号口径一致。
		Host:       config.Host,
		Port:       config.Port,
		Username:   config.Username,
		Password:   config.Password,
		From:       config.From,
		FromName:   config.FromName,
		UseTLS:     config.UseTLS,
		Enabled:    true,
		DailyLimit: smtpAccountDefaultDailyLimit,
	}
}

// mergeSingleSMTPAccount 把上方单账号追加到轮换池末尾（保持列表账号的相对顺序）。
// 去重基于**全量**列表、含被禁用的账号：管理员在列表里显式禁用某个账号时，
// 不应因为上方还留着单账号配置就把它重新启用；重复也会让同一邮箱被计数两次、
// 日额度翻倍。单账号与列表账号的 host+username 都相同即视为同一账号。
func mergeSingleSMTPAccount(enabled, all []SMTPAccountSetting, single *SMTPAccountSetting) []SMTPAccountSetting {
	pool := append([]SMTPAccountSetting(nil), enabled...)
	if single == nil {
		return pool
	}
	for _, acc := range all {
		if sameSMTPAccount(acc, *single) {
			return pool
		}
	}
	return append(pool, *single)
}

func sameSMTPAccount(a, b SMTPAccountSetting) bool {
	return strings.EqualFold(strings.TrimSpace(a.Host), strings.TrimSpace(b.Host)) &&
		strings.EqualFold(strings.TrimSpace(a.Username), strings.TrimSpace(b.Username))
}

// cacheKey 生成稳定的账号标识，用于按账号计数与冷却。
func (acc SMTPAccountSetting) cacheKey() string {
	if id := strings.TrimSpace(acc.ID); id != "" {
		return id
	}
	raw := HashFingerprint(acc.Host, acc.Username)
	if len(raw) > 16 {
		return raw[:16]
	}
	return raw
}

func (acc SMTPAccountSetting) toSMTPConfig() *SMTPConfig {
	from := acc.From
	if from == "" {
		from = acc.Username
	}
	return &SMTPConfig{
		Host:     strings.TrimSpace(acc.Host),
		Port:     normalizeSMTPPort(acc.Port),
		Username: strings.TrimSpace(acc.Username),
		Password: strings.TrimSpace(acc.Password),
		From:     from,
		FromName: strings.TrimSpace(acc.FromName),
		UseTLS:   acc.UseTLS,
	}
}

// sendEmailWithRotation 从游标位置开始轮询账号：
// 跳过冷却中的账号与额度已用尽的账号，失败自动切换到下一个。
func (s *EmailService) sendEmailWithRotation(ctx context.Context, accounts []SMTPAccountSetting, to, subject, body string) error {
	start := 0
	if s.cache != nil && len(accounts) > 0 {
		if seq, err := s.cache.IncrEmailDailySendCount(ctx, "smtp_rotation_cursor"); err == nil {
			start = int(seq % int64(len(accounts)))
		}
	}

	var lastErr error
	for i := 0; i < len(accounts); i++ {
		acc := accounts[(start+i)%len(accounts)]
		key := acc.cacheKey()
		if s.cache != nil {
			if s.cache.IsSMTPAccountInCooldown(ctx, key) {
				continue
			}
			if count, err := s.cache.IncrEmailDailySendCount(ctx, "smtp_account:"+key); err == nil && count > int64(acc.DailyLimit) {
				lastErr = ErrEmailDailyLimitReached
				continue
			}
		}
		if err := s.SendEmailWithConfig(acc.toSMTPConfig(), to, subject, body); err != nil {
			lastErr = err
			s.markSMTPAccountFailure(ctx, key, err)
			continue
		}
		return nil
	}
	if lastErr == nil {
		// 所有账号都在冷却或额度耗尽。
		lastErr = ErrEmailDailyLimitReached
	}
	return lastErr
}

// markSMTPAccountFailure 按错误类型给账号设置冷却，避免持续撞同一个坏账号：
// 服务商额度/限流错误冷却 6 小时；认证/连接类错误冷却 15 分钟。
// 收件人被拒（RCPT）等单封邮件问题不冷却账号，以免误伤正常账号。
func (s *EmailService) markSMTPAccountFailure(ctx context.Context, accountKey string, sendErr error) {
	if s == nil || s.cache == nil || sendErr == nil {
		return
	}
	ttl := smtpAccountCooldownFor(sendErr)
	if ttl <= 0 {
		return
	}
	_ = s.cache.SetSMTPAccountCooldown(ctx, accountKey, ttl)
}

func smtpAccountCooldownFor(sendErr error) time.Duration {
	if sendErr == nil {
		return 0
	}
	msg := strings.ToLower(sendErr.Error())
	for _, marker := range []string{
		"5.4.5",
		"daily user sending limit",
		"sending limit exceeded",
		"too many messages",
		"quota exceeded",
		"rate limit",
		"throttl",
	} {
		if strings.Contains(msg, marker) {
			return smtpAccountQuotaCooldown
		}
	}
	for _, marker := range []string{
		"smtp auth",
		"smtp dial",
		"tls dial",
		"starttls",
		"new smtp client",
		"connect",
	} {
		if strings.Contains(msg, marker) {
			return smtpAccountFailureCooldown
		}
	}
	return 0
}

// checkEmailDailySendQuota 在真正投递前校验每日发信额度。
// 目的：即使有人绕过前端直接调用公开邮件接口，也不能把 SMTP 服务商日配额打爆。
// globalLimit <= 0 时使用单账号默认上限；计数失败（Redis 不可用）时放行，优先保证邮件通道可用。
func (s *EmailService) checkEmailDailySendQuota(ctx context.Context, recipient string, globalLimit int) error {
	if s == nil || s.cache == nil {
		return nil
	}
	if globalLimit <= 0 {
		globalLimit = emailDailyGlobalSendLimit
	}
	if count, err := s.cache.IncrEmailDailySendCount(ctx, "global"); err == nil && count > int64(globalLimit) {
		return ErrEmailDailyLimitReached
	}
	normalized := strings.ToLower(strings.TrimSpace(recipient))
	if normalized == "" {
		return nil
	}
	if count, err := s.cache.IncrEmailDailySendCount(ctx, "recipient:"+normalized); err == nil && count > emailDailyRecipientSendLimit {
		return ErrEmailDailyLimitReached
	}
	return nil
}

const smtpDialTimeout = 10 * time.Second
const smtpIOTimeout = 20 * time.Second

// SendEmailWithConfig 使用指定配置发送邮件
func (s *EmailService) SendEmailWithConfig(config *SMTPConfig, to, subject, body string) error {
	message, err := buildSMTPMessage(config, to, subject, body)
	if err != nil {
		return err
	}

	client, err := s.connectSMTP(config)
	if err != nil {
		return err
	}
	defer func() { _ = client.Close() }()

	auth := smtp.PlainAuth("", config.Username, config.Password, config.Host)
	if err = client.Auth(auth); err != nil {
		return fmt.Errorf("smtp auth: %w", err)
	}
	if err = client.Mail(message.envelopeFrom); err != nil {
		return fmt.Errorf("smtp mail: %w", err)
	}
	if err = client.Rcpt(message.envelopeTo); err != nil {
		return fmt.Errorf("smtp rcpt: %w", err)
	}
	w, err := client.Data()
	if err != nil {
		return fmt.Errorf("smtp data: %w", err)
	}
	if _, err = w.Write(message.data); err != nil {
		return fmt.Errorf("write msg: %w", err)
	}
	if err = w.Close(); err != nil {
		return fmt.Errorf("close writer: %w", err)
	}
	// Email is sent successfully after w.Close(), ignore Quit errors
	// Some SMTP servers return non-standard responses on QUIT
	_ = client.Quit()
	return nil
}

// smtpTestRootCAs 仅供单元测试注入自签 CA，生产环境始终为 nil（走系统信任链）。
var smtpTestRootCAs *x509.CertPool

func smtpTLSConfig(host string) *tls.Config {
	return &tls.Config{
		ServerName: host,
		// 强制 TLS 1.2+，避免协议降级导致的弱加密风险。
		MinVersion: tls.VersionTLS12,
		RootCAs:    smtpTestRootCAs,
	}
}

// connectSMTP 按配置建立 SMTP 会话，发送与测试连接共用此路径，
// 保证"测试连接成功 ⇔ 实际发信可用"：
//   - UseTLS=true：先尝试隐式 TLS（465 语义）；若服务器以明文应答
//     （587/25 等提交端口的 STARTTLS 语义），自动改走"明文连接 + 强制 STARTTLS"。
//     两种方式都无法建立加密连接时报错，绝不明文继续。
//   - UseTLS=false：明文连接后若服务器支持 STARTTLS 则机会式升级，
//     与 smtp.SendMail 的默认行为一致。
func (s *EmailService) connectSMTP(config *SMTPConfig) (*smtp.Client, error) {
	addr := fmt.Sprintf("%s:%d", config.Host, config.Port)
	dialer := &net.Dialer{Timeout: smtpDialTimeout}
	tlsConfig := smtpTLSConfig(config.Host)

	if config.UseTLS {
		conn, err := tls.DialWithDialer(dialer, "tcp", addr, tlsConfig)
		if err == nil {
			return newSMTPClient(conn, config.Host)
		}
		var recordErr tls.RecordHeaderError
		if !errors.As(err, &recordErr) {
			return nil, fmt.Errorf("tls dial: %w", err)
		}
		// SMTP 服务器先发问候语：明文问候会让 TLS 握手立刻返回
		// RecordHeaderError，据此可靠判定对端期望 STARTTLS。
		return s.connectSMTPStartTLS(dialer, addr, config.Host, tlsConfig, true)
	}

	return s.connectSMTPStartTLS(dialer, addr, config.Host, tlsConfig, false)
}

// connectSMTPStartTLS 建立明文连接并按需升级 STARTTLS。
// mandatory 为 true 时服务器必须支持 STARTTLS，否则报错。
func (s *EmailService) connectSMTPStartTLS(dialer *net.Dialer, addr, host string, tlsConfig *tls.Config, mandatory bool) (*smtp.Client, error) {
	conn, err := dialer.Dial("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("smtp dial: %w", err)
	}
	client, err := newSMTPClient(conn, host)
	if err != nil {
		return nil, err
	}
	if ok, _ := client.Extension("STARTTLS"); !ok {
		if mandatory {
			_ = client.Close()
			return nil, errors.New("smtp server does not support STARTTLS")
		}
		return client, nil
	}
	if err := client.StartTLS(tlsConfig); err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("starttls: %w", err)
	}
	return client, nil
}

func newSMTPClient(conn net.Conn, host string) (*smtp.Client, error) {
	_ = conn.SetDeadline(time.Now().Add(smtpIOTimeout))
	client, err := smtp.NewClient(conn, host)
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("new smtp client: %w", err)
	}
	return client, nil
}

// GenerateVerifyCode 生成6位数字验证码
func (s *EmailService) GenerateVerifyCode() (string, error) {
	// Use alphanumeric chars excluding visually-confusing ones (I, O, 0, l)
	const chars = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"
	code := make([]byte, 6)
	for i := range code {
		num, err := rand.Int(rand.Reader, big.NewInt(int64(len(chars))))
		if err != nil {
			return "", err
		}
		code[i] = chars[num.Int64()]
	}
	return string(code), nil
}

// SendVerifyCode 发送验证码邮件
func (s *EmailService) SendVerifyCode(ctx context.Context, email, siteName string, locale ...string) error {
	// 检查是否在冷却期内
	existing, err := s.cache.GetVerificationCode(ctx, email)
	if err == nil && existing != nil {
		if time.Since(existing.CreatedAt) < verifyCodeCooldown {
			return ErrVerifyCodeTooFrequent
		}
	}

	// 生成验证码
	code, err := s.GenerateVerifyCode()
	if err != nil {
		return fmt.Errorf("generate code: %w", err)
	}

	// 保存验证码到 Redis
	data := &VerificationCodeData{
		Code:      code,
		Attempts:  0,
		CreatedAt: time.Now(),
		ExpiresAt: time.Now().Add(verifyCodeTTL),
	}
	if err := s.cache.SetVerificationCode(ctx, email, data, verifyCodeTTL); err != nil {
		return fmt.Errorf("save verify code: %w", err)
	}

	if s.notificationEmailService != nil {
		err := s.notificationEmailService.Send(ctx, NotificationEmailSendInput{
			Event:          NotificationEmailEventAuthVerifyCode,
			Locale:         firstEmailLocale(locale),
			RecipientEmail: email,
			RecipientName:  emailRecipientName(email),
			Variables: map[string]string{
				"verification_code":  code,
				"expires_in_minutes": strconv.Itoa(int(verifyCodeTTL / time.Minute)),
			},
		})
		if err == nil {
			return nil
		}
		if !shouldFallbackNotificationEmail(err) {
			return err
		}
		slog.Warn("failed to send templated verification email, falling back to legacy template", "recipient_hash", notificationEmailHash(email), "error", err)
	}

	// 构建邮件内容
	subject := fmt.Sprintf("[%s] Email Verification Code", siteName)
	body := s.buildVerifyCodeEmailBody(code, siteName)

	// 发送邮件
	if err := s.SendEmail(ctx, email, subject, body); err != nil {
		return fmt.Errorf("send email: %w", err)
	}

	return nil
}

// VerifyCode 验证验证码
func (s *EmailService) VerifyCode(ctx context.Context, email, code string) error {
	return verifyCodeWithAttempts(ctx, email, code,
		s.cache.GetVerificationCode, s.cache.IncrVerificationCodeAttempts,
		func() {
			if err := s.cache.DeleteVerificationCode(ctx, email); err != nil {
				slog.Error("failed to delete verification code after success", "email", email, "error", err)
			}
		})
}

// verifyCodeWithAttempts checks a verification code while enforcing the attempt cap
// atomically: each check first reserves an attempt via an atomic increment, so
// concurrent guesses can never evaluate more than maxVerifyCodeAttempts codes.
func verifyCodeWithAttempts(
	ctx context.Context, email, code string,
	get func(context.Context, string) (*VerificationCodeData, error),
	incr func(context.Context, string) (int, error),
	onSuccess func(),
) error {
	data, err := get(ctx, email)
	if err != nil || data == nil {
		return ErrInvalidVerifyCode
	}
	if data.Attempts >= maxVerifyCodeAttempts {
		return ErrVerifyCodeMaxAttempts
	}
	attempts, err := incr(ctx, email)
	if err != nil {
		return ErrInvalidVerifyCode
	}
	if attempts > maxVerifyCodeAttempts {
		return ErrVerifyCodeMaxAttempts
	}

	// 验证码不匹配 (constant-time comparison to prevent timing attacks)
	// Normalize both to uppercase so user input is case-insensitive
	if subtle.ConstantTimeCompare([]byte(strings.ToUpper(data.Code)), []byte(strings.ToUpper(code))) != 1 {
		if attempts >= maxVerifyCodeAttempts {
			return ErrVerifyCodeMaxAttempts
		}
		return ErrInvalidVerifyCode
	}

	if onSuccess != nil {
		onSuccess()
	}
	return nil
}

// buildVerifyCodeEmailBody 构建验证码邮件HTML内容
func (s *EmailService) buildVerifyCodeEmailBody(code, siteName string) string {
	return fmt.Sprintf(`
<!DOCTYPE html>
<html>
<head>
    <meta charset="UTF-8">
    <style>
        body { font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, Oxygen, Ubuntu, sans-serif; background-color: #f5f5f5; margin: 0; padding: 20px; }
        .container { max-width: 600px; margin: 0 auto; background-color: #ffffff; border-radius: 8px; overflow: hidden; box-shadow: 0 2px 8px rgba(0,0,0,0.1); }
        .header { background: linear-gradient(135deg, #667eea 0%%, #764ba2 100%%); color: white; padding: 30px; text-align: center; }
        .header h1 { margin: 0; font-size: 24px; }
        .content { padding: 40px 30px; text-align: center; }
        .code { font-size: 36px; font-weight: bold; letter-spacing: 8px; color: #333; background-color: #f8f9fa; padding: 20px 30px; border-radius: 8px; display: inline-block; margin: 20px 0; font-family: monospace; }
        .info { color: #666; font-size: 14px; line-height: 1.6; margin-top: 20px; }
        .footer { background-color: #f8f9fa; padding: 20px; text-align: center; color: #999; font-size: 12px; }
    </style>
</head>
<body>
    <div class="container">
        <div class="header">
            <h1>%s</h1>
        </div>
        <div class="content">
            <p style="font-size: 18px; color: #333;">Your verification code is:</p>
            <div class="code">%s</div>
            <div class="info">
                <p>This code will expire in <strong>15 minutes</strong>.</p>
                <p>If you did not request this code, please ignore this email.</p>
            </div>
        </div>
        <div class="footer">
            <p>This is an automated message, please do not reply.</p>
        </div>
    </div>
</body>
</html>
`, html.EscapeString(siteName), code)
}

// TestSMTPConnectionWithConfig 使用指定配置测试SMTP连接。
// 与 SendEmailWithConfig 共用 connectSMTP 建连（含 STARTTLS 升级逻辑），
// 避免出现"测试连接失败但实际发信成功"的不一致。
func (s *EmailService) TestSMTPConnectionWithConfig(config *SMTPConfig) error {
	client, err := s.connectSMTP(config)
	if err != nil {
		return fmt.Errorf("smtp connection failed: %w", err)
	}
	defer func() { _ = client.Close() }()

	auth := smtp.PlainAuth("", config.Username, config.Password, config.Host)
	if err := client.Auth(auth); err != nil {
		return fmt.Errorf("smtp authentication failed: %w", err)
	}

	// 认证成功即视为连接可用；与发送路径一致，忽略 QUIT 的非标准响应。
	_ = client.Quit()
	return nil
}

// GeneratePasswordResetToken generates a secure 32-byte random token (64 hex characters)
func (s *EmailService) GeneratePasswordResetToken() (string, error) {
	bytes := make([]byte, 32)
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}
	return hex.EncodeToString(bytes), nil
}

// SendPasswordResetEmail sends a password reset email with a reset link
func (s *EmailService) SendPasswordResetEmail(ctx context.Context, email, siteName, resetURL string, locale ...string) error {
	// Only the SHA-256 hash of the token is stored, so an existing token cannot be
	// re-sent; always issue a fresh token (the email cooldown bounds resend frequency).
	token, err := s.GeneratePasswordResetToken()
	if err != nil {
		return fmt.Errorf("generate token: %w", err)
	}
	data := &PasswordResetTokenData{
		Token:     hashPasswordResetToken(token),
		CreatedAt: time.Now(),
	}
	if err := s.cache.SetPasswordResetToken(ctx, email, data, passwordResetTokenTTL); err != nil {
		return fmt.Errorf("save reset token: %w", err)
	}

	// Build full reset URL with URL-encoded token and email
	fullResetURL := fmt.Sprintf("%s?email=%s&token=%s", resetURL, url.QueryEscape(email), url.QueryEscape(token))

	if s.notificationEmailService != nil {
		err := s.notificationEmailService.Send(ctx, NotificationEmailSendInput{
			Event:          NotificationEmailEventAuthPasswordReset,
			Locale:         firstEmailLocale(locale),
			RecipientEmail: email,
			RecipientName:  emailRecipientName(email),
			Variables: map[string]string{
				"reset_url":          fullResetURL,
				"expires_in_minutes": strconv.Itoa(int(passwordResetTokenTTL / time.Minute)),
			},
		})
		if err == nil {
			return nil
		}
		if !shouldFallbackNotificationEmail(err) {
			return err
		}
		slog.Warn("failed to send templated password reset email, falling back to legacy template", "recipient_hash", notificationEmailHash(email), "error", err)
	}

	// Build email content
	subject := fmt.Sprintf("[%s] 密码重置请求", siteName)
	body := s.buildPasswordResetEmailBody(fullResetURL, siteName)

	// Send email
	if err := s.SendEmail(ctx, email, subject, body); err != nil {
		return fmt.Errorf("send email: %w", err)
	}

	return nil
}

// SendPasswordResetEmailWithCooldown sends password reset email with cooldown check (called by queue worker)
// This method wraps SendPasswordResetEmail with email cooldown to prevent email bombing
func (s *EmailService) SendPasswordResetEmailWithCooldown(ctx context.Context, email, siteName, resetURL string, locale ...string) error {
	// Check email cooldown to prevent email bombing
	if s.cache.IsPasswordResetEmailInCooldown(ctx, email) {
		slog.Info("password reset email skipped due to cooldown", "email", email)
		return nil // Silent success to prevent revealing cooldown to attackers
	}

	// Send email using core method
	if err := s.SendPasswordResetEmail(ctx, email, siteName, resetURL, firstEmailLocale(locale)); err != nil {
		return err
	}

	// Set cooldown marker (Redis TTL handles expiration)
	if err := s.cache.SetPasswordResetEmailCooldown(ctx, email, passwordResetEmailCooldown); err != nil {
		slog.Error("failed to set password reset cooldown", "email", email, "error", err)
	}

	return nil
}

// hashPasswordResetToken returns the hex-encoded SHA-256 of a reset token.
func hashPasswordResetToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// VerifyPasswordResetToken verifies the password reset token without consuming it
func (s *EmailService) VerifyPasswordResetToken(ctx context.Context, email, token string) error {
	data, err := s.cache.GetPasswordResetToken(ctx, email)
	if err != nil || data == nil || token == "" {
		return ErrInvalidResetToken
	}

	// Use constant-time comparison to prevent timing attacks
	if subtle.ConstantTimeCompare([]byte(data.Token), []byte(hashPasswordResetToken(token))) != 1 {
		return ErrInvalidResetToken
	}

	return nil
}

// ConsumePasswordResetToken verifies and deletes the token atomically (one-time use).
func (s *EmailService) ConsumePasswordResetToken(ctx context.Context, email, token string) error {
	// Constant-time pre-check in Go; the atomic compare-and-delete below is authoritative.
	if err := s.VerifyPasswordResetToken(ctx, email, token); err != nil {
		return err
	}
	ok, err := s.cache.ConsumePasswordResetToken(ctx, email, hashPasswordResetToken(token))
	if err != nil {
		slog.Error("failed to consume password reset token", "email", email, "error", err)
		return ErrInvalidResetToken
	}
	if !ok {
		return ErrInvalidResetToken
	}
	return nil
}

// buildPasswordResetEmailBody builds the HTML content for password reset email
func (s *EmailService) buildPasswordResetEmailBody(resetURL, siteName string) string {
	return fmt.Sprintf(`
<!DOCTYPE html>
<html>
<head>
    <meta charset="UTF-8">
    <style>
        body { font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, Oxygen, Ubuntu, sans-serif; background-color: #f5f5f5; margin: 0; padding: 20px; }
        .container { max-width: 600px; margin: 0 auto; background-color: #ffffff; border-radius: 8px; overflow: hidden; box-shadow: 0 2px 8px rgba(0,0,0,0.1); }
        .header { background: linear-gradient(135deg, #667eea 0%%, #764ba2 100%%); color: white; padding: 30px; text-align: center; }
        .header h1 { margin: 0; font-size: 24px; }
        .content { padding: 40px 30px; text-align: center; }
        .button { display: inline-block; background: linear-gradient(135deg, #667eea 0%%, #764ba2 100%%); color: white; padding: 14px 32px; text-decoration: none; border-radius: 8px; font-size: 16px; font-weight: 600; margin: 20px 0; }
        .button:hover { opacity: 0.9; }
        .info { color: #666; font-size: 14px; line-height: 1.6; margin-top: 20px; }
        .link-fallback { color: #666; font-size: 12px; word-break: break-all; margin-top: 20px; padding: 15px; background-color: #f8f9fa; border-radius: 4px; }
        .footer { background-color: #f8f9fa; padding: 20px; text-align: center; color: #999; font-size: 12px; }
        .warning { color: #e74c3c; font-weight: 500; }
    </style>
</head>
<body>
    <div class="container">
        <div class="header">
            <h1>%s</h1>
        </div>
        <div class="content">
            <p style="font-size: 18px; color: #333;">密码重置请求</p>
            <p style="color: #666;">您已请求重置密码。请点击下方按钮设置新密码：</p>
            <a href="%s" class="button">重置密码</a>
            <div class="info">
                <p>此链接将在 <strong>30 分钟</strong>后失效。</p>
                <p class="warning">如果您没有请求重置密码，请忽略此邮件。您的密码将保持不变。</p>
            </div>
            <div class="link-fallback">
                <p>如果按钮无法点击，请复制以下链接到浏览器中打开：</p>
                <p>%s</p>
            </div>
        </div>
        <div class="footer">
            <p>这是一封自动发送的邮件，请勿回复。</p>
        </div>
    </div>
</body>
</html>
`, html.EscapeString(siteName), html.EscapeString(resetURL), html.EscapeString(resetURL))
}
