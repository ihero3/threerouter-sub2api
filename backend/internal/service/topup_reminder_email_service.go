package service

import (
	"context"
	"fmt"
	"log"
	"log/slog"
	"math/rand"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

// 每日 16:00（美西）充值引导邮件（2026-12-25 用户拍板）。
//
// 规则：
//   - 每天在运营时区（默认 America/Los_Angeles）的 16:00 触发一次；
//     错过 16:00（重启等）时当天 23:59 前补发，跨运营日重新开始；
//   - 收件人 = 「当天」用过 API 并且「从未充值过」的用户；
//   - 邮件正文 = 管理员手动发信时随机取的那套欢迎+充值引导文案（前端
//     WELCOME_EMAIL_TEMPLATES 的后端镜像，10 条随机一条），站点名走 GetSiteName；
//   - 每用户每运营日最多一封（Redis SETNX 去重 + 运营日已处理标记），多节点用 leader lock；
//   - 默认关闭：后台开关打开后才发；关闭时不发、也不写入任何已完成标记。
const (
	topupReminderEmailJobName = "user_topup_reminder_email"

	// topupReminderTimezone 默认美西；邮件调度与「当天」口径都用它（与每日赠送运营日对齐）。
	topupReminderTimezone = DefaultPromotionDailyCreditTimezone
	// topupReminderTriggerHour 每日 16:00（运营时区）触发。
	topupReminderTriggerHour = 16

	topupReminderTickInterval = 1 * time.Minute

	topupReminderLockKeyDefault = "promotion:topup_reminder_email:leader"
	topupReminderLockTTLDefault = 5 * time.Minute

	topupReminderDoneKeyPrefix    = "promotion:topup_reminder_email:done:"
	topupReminderPerUserKeyPrefix = "promotion:topup_reminder_email:sent:"
	topupReminderDoneTTL          = 7 * 24 * time.Hour
	topupReminderPerUserTTL       = 48 * time.Hour

	// topupReminderDefaultSubject 与前端手动发信的默认主题一致（会替换为站点名）。
	topupReminderDefaultSubject = "Welcome to {site}!"
)

// TopupReminderEmailRecipient 是一个收件人。
type TopupReminderEmailRecipient struct {
	UserID int64
	Email  string
}

// topupReminderEmailRepository 是发信所需的窄查询接口，由 *usageLogRepository 实现；
// 刻意不塞进 UsageLogRepository 大接口，避免改动所有单测替身。
type topupReminderEmailRepository interface {
	// ListDailyUnpaidAPIUsers 返回 [start, end) 内用过 API、且从未真实付费的用户
	// （未软删、非管理员、有非空邮箱），按 user_id 升序。
	ListDailyUnpaidAPIUsers(ctx context.Context, start, end time.Time) ([]TopupReminderEmailRecipient, error)
}

// TopupReminderEmailService 负责每日美西 16:00 的充值引导邮件任务。
type TopupReminderEmailService struct {
	usageRepo    topupReminderEmailRepository
	emailService *EmailService
	settingSvc   *SettingService
	redisClient  *redis.Client
	cfg          *config.Config

	instanceID string

	distributedLockOn bool
	warnNoRedisOnce   sync.Once

	// 进程内已完成运营日（无 Redis 时也保证一天只跑一次整批）。
	dayRunMu      sync.Mutex
	completedDate string

	startOnce sync.Once
	stopOnce  sync.Once
	stopCtx   context.Context
	stop      context.CancelFunc
	wg        sync.WaitGroup

	// 可注入测试钩子。
	nowFn  func() time.Time
	sendFn func(ctx context.Context, to, subject, body string) error
	// tryDayRunFn 可替换进程内防重入锁（默认 TryLock，单测可注入无锁版本）。
	tryDayRunFn func() bool
}

// sendEmail 走真实 EmailService.SendEmail；测试可注入 sendFn 替换。
func (s *TopupReminderEmailService) sendEmail(ctx context.Context, to, subject, body string) error {
	if s.sendFn != nil {
		return s.sendFn(ctx, to, subject, body)
	}
	return s.emailService.SendEmail(ctx, to, subject, body)
}

// TopupReminderEmailSettings 是后台可配的开关。
// 默认关闭；后台打开后需等缓存刷新（≤60s）或重启后生效。
type TopupReminderEmailSettings struct {
	Enabled bool `json:"enabled"`
}

// NewTopupReminderEmailService 构造任务服务（不启动）。
func NewTopupReminderEmailService(
	usageRepo UsageLogRepository,
	emailService *EmailService,
	settingSvc *SettingService,
	redisClient *redis.Client,
	cfg *config.Config,
) *TopupReminderEmailService {
	lockOn := cfg == nil || strings.TrimSpace(cfg.RunMode) != config.RunModeSimple
	var repo topupReminderEmailRepository
	if typed, ok := usageRepo.(topupReminderEmailRepository); ok {
		repo = typed
	}
	return &TopupReminderEmailService{
		usageRepo:         repo,
		emailService:      emailService,
		settingSvc:        settingSvc,
		redisClient:       redisClient,
		cfg:               cfg,
		instanceID:        uuid.NewString(),
		distributedLockOn: lockOn,
		nowFn:             time.Now,
	}
}

// Start 启动后台循环（与 OpsScheduledReportService 同款模式）。
func (s *TopupReminderEmailService) Start() {
	s.StartWithContext(context.Background())
}

func (s *TopupReminderEmailService) StartWithContext(ctx context.Context) {
	if s == nil {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if s.emailService == nil || s.usageRepo == nil || s.settingSvc == nil {
		return
	}
	s.startOnce.Do(func() {
		s.stopCtx, s.stop = context.WithCancel(ctx)
		s.wg.Add(1)
		go s.run()
	})
}

// Stop 停止后台循环并等待当前轮结束。
func (s *TopupReminderEmailService) Stop() {
	if s == nil {
		return
	}
	s.stopOnce.Do(func() {
		if s.stop != nil {
			s.stop()
		}
	})
	s.wg.Wait()
}

func (s *TopupReminderEmailService) run() {
	defer s.wg.Done()
	ticker := time.NewTicker(topupReminderTickInterval)
	defer ticker.Stop()

	s.runOnce()
	for {
		select {
		case <-ticker.C:
			s.runOnce()
		case <-s.stopCtx.Done():
			return
		}
	}
}

// runOnce 是任务调度入口：判断是否已到点、是否已处理过、抢 leader lock 后发送。
func (s *TopupReminderEmailService) runOnce() {
	if s == nil || s.emailService == nil || s.usageRepo == nil || s.settingSvc == nil {
		return
	}
	if s.stopCtx == nil {
		return
	}

	cfg, err := s.settingSvc.GetTopupReminderEmailSettings(s.stopCtx)
	if err != nil {
		log.Printf("[TopupReminderEmail] read settings failed: %v", err)
		return
	}
	if !cfg.Enabled {
		return
	}

	now := s.now()
	opDayStart, opDayEnd, grantDate := topupReminderOperatingDay(now, topupReminderTimezone)
	// 还没到 16:00：不动（运营时区当天 16:00 起触发，23:59 前补发）。
	loc := topupReminderLocation()
	local := now.In(loc)
	triggerAt := time.Date(local.Year(), local.Month(), local.Day(), topupReminderTriggerHour, 0, 0, 0, loc)
	if now.Before(triggerAt) {
		return
	}
	// 已在当前进程内完整处理过本运营日：直接返回。
	if s.completedDay(grantDate) {
		return
	}
	if !s.tryLockDayRun() {
		return
	}
	if s.tryDayRunFn == nil {
		defer s.dayRunMu.Unlock()
	}

	release, ok := s.tryAcquireLeaderLock(s.stopCtx)
	if !ok {
		return
	}
	if release != nil {
		defer release()
	}

	// 锁内再查一次运营日已处理标记：防止其它节点刚跑完 / 本进程刚释放锁的瞬间重复执行。
	if s.isDayDone(s.stopCtx, grantDate) {
		return
	}

	recipients, err := s.usageRepo.ListDailyUnpaidAPIUsers(s.stopCtx, opDayStart, opDayEnd)
	if err != nil {
		log.Printf("[TopupReminderEmail] list recipients failed date=%s: %v", grantDate, err)
		return
	}

	siteName := s.settingSvc.GetSiteName(s.stopCtx)
	subject := buildTopupReminderSubject(siteName)
	body := renderTopupReminderBody(siteName, rand.Intn(len(topupReminderEmailBodies)))

	sent, failed := s.sendBatch(s.stopCtx, grantDate, recipients, subject, body)
	if s.stopCtx.Err() != nil {
		// 进程退出导致中途中断：不标记已完成，重启后当天继续补发。
		return
	}
	s.markDayDone(s.stopCtx, grantDate)
	s.setCompletedDay(grantDate)
	slog.Info("topup reminder email run finished",
		"job", topupReminderEmailJobName,
		"date", grantDate,
		"candidates", len(recipients),
		"sent", sent,
		"failed", failed,
	)
}

// sendBatch 逐封发送；每用户每天最多一封（Redis SETNX 去重）。返回成功/失败数。
func (s *TopupReminderEmailService) sendBatch(ctx context.Context, grantDate string, recipients []TopupReminderEmailRecipient, subject, body string) (sent, failed int) {
	for _, r := range recipients {
		addr := strings.TrimSpace(r.Email)
		if r.UserID <= 0 || addr == "" {
			continue
		}
		if s.stopCtx.Err() != nil {
			break
		}
		// 每封独立超时：避免单封 SMTP 卡住整批。
		sendCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
		ok := s.claimRecipientSend(sendCtx, grantDate, r.UserID)
		if !ok {
			cancel()
			continue
		}
		err := s.sendEmail(sendCtx, addr, subject, body)
		cancel()
		if err != nil {
			failed++
			log.Printf("[TopupReminderEmail] send failed date=%s user=%d: %v", grantDate, r.UserID, err)
			// 发送失败也保留占位：本运营日不再重发该用户（避免 SMTP 抖动时反复轰炸同一批收件人）。
			continue
		}
		sent++
	}
	return sent, failed
}

// claimRecipientSend 按「运营日 + 用户」SETNX 占位，占位成功才发送，保证每用户每天最多一封。
func (s *TopupReminderEmailService) claimRecipientSend(ctx context.Context, grantDate string, userID int64) bool {
	if s.redisClient == nil {
		return true // 单机/无 Redis：由 leader lock 与 dayDone 保证不重复
	}
	key := topupReminderPerUserKeyPrefix + grantDate + ":" + strconv.FormatInt(userID, 10)
	ok, err := s.redisClient.SetNX(ctx, key, "1", topupReminderPerUserTTL).Result()
	if err != nil {
		// Redis 异常时宁可跳过也不重复发给同一用户；下个 tick 会重试到当天结束。
		return false
	}
	return ok
}

func (s *TopupReminderEmailService) isDayDone(ctx context.Context, grantDate string) bool {
	if s.redisClient == nil {
		return false
	}
	n, err := s.redisClient.Exists(ctx, topupReminderDoneKeyPrefix+grantDate).Result()
	return err == nil && n > 0
}

func (s *TopupReminderEmailService) markDayDone(ctx context.Context, grantDate string) {
	if s.redisClient == nil {
		return
	}
	_ = s.redisClient.Set(ctx, topupReminderDoneKeyPrefix+grantDate, "1", topupReminderDoneTTL).Err()
}

func (s *TopupReminderEmailService) now() time.Time {
	if s.nowFn != nil {
		return s.nowFn()
	}
	return time.Now()
}

// tryLockDayRun 进程内防重入：同一时刻只允许一轮 sendBatch（tick 与启动并发时）。
func (s *TopupReminderEmailService) tryLockDayRun() bool {
	if s.tryDayRunFn != nil {
		return s.tryDayRunFn()
	}
	return s.dayRunMu.TryLock()
}

func (s *TopupReminderEmailService) completedDay(date string) bool {
	s.dayRunMu.Lock()
	defer s.dayRunMu.Unlock()
	return s.completedDate == date
}

func (s *TopupReminderEmailService) setCompletedDay(date string) {
	s.dayRunMu.Lock()
	s.completedDate = date
	s.dayRunMu.Unlock()
}

// tryAcquireLeaderLock 抢 Redis leader lock；未配置 Redis 或 simple 模式直接放行。
func (s *TopupReminderEmailService) tryAcquireLeaderLock(ctx context.Context) (func(), bool) {
	if s == nil || !s.distributedLockOn {
		return nil, true
	}
	if s.redisClient == nil {
		s.warnNoRedisOnce.Do(func() {
			log.Printf("[TopupReminderEmail] redis not configured; running without distributed lock")
		})
		return nil, true
	}
	ok, err := s.redisClient.SetNX(ctx, topupReminderLockKeyDefault, s.instanceID, topupReminderLockTTLDefault).Result()
	if err != nil {
		log.Printf("[TopupReminderEmail] leader lock SetNX failed; skipping: %v", err)
		return nil, false
	}
	if !ok {
		return nil, false
	}
	return func() {
		_, _ = opsScheduledReportReleaseScript.Run(context.Background(), s.redisClient, []string{topupReminderLockKeyDefault}, s.instanceID).Result()
	}, true
}

func topupReminderLocation() *time.Location {
	return loadPromotionTimezoneLocation(topupReminderTimezone)
}

// topupReminderOperatingDay 返回运营日 [dayStart, dayEnd) 与运营日字符串（YYYY-MM-DD）。
func topupReminderOperatingDay(now time.Time, timezone string) (dayStart, dayEnd time.Time, grantDate string) {
	loc := loadPromotionTimezoneLocation(timezone)
	local := now.In(loc)
	dayStart = time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
	return dayStart, dayStart.AddDate(0, 0, 1), dayStart.Format("2006-01-02")
}

// GetTopupReminderEmailSettings 后台读取开关（直读 DB，缺失按关闭处理）。
func (s *SettingService) GetTopupReminderEmailSettings(ctx context.Context) (TopupReminderEmailSettings, error) {
	if s == nil || s.settingRepo == nil {
		return TopupReminderEmailSettings{}, nil
	}
	value, err := s.settingRepo.GetValue(ctx, SettingKeyTopupReminderEmail)
	if err != nil {
		if err == ErrSettingNotFound {
			return TopupReminderEmailSettings{}, nil
		}
		return TopupReminderEmailSettings{}, fmt.Errorf("get topup reminder email settings: %w", err)
	}
	enabled := strings.EqualFold(strings.TrimSpace(value), "true") || strings.TrimSpace(value) == "1"
	return TopupReminderEmailSettings{Enabled: enabled}, nil
}

// SetTopupReminderEmailSettings 保存开关。
func (s *SettingService) SetTopupReminderEmailSettings(ctx context.Context, settings *TopupReminderEmailSettings) error {
	if settings == nil {
		return fmt.Errorf("settings cannot be nil")
	}
	if s == nil || s.settingRepo == nil {
		return fmt.Errorf("setting repository is nil")
	}
	value := "false"
	if settings.Enabled {
		value = "true"
	}
	return s.settingRepo.Set(ctx, SettingKeyTopupReminderEmail, value)
}

// ---- 邮件模板（前端 WELCOME_EMAIL_TEMPLATES 的后端镜像） ----
//
// 内容与 frontend/src/utils/userEmailTemplates.ts 保持一致：管理员手动给用户发信
// 时随机取一条，自动发送复用同一套文案；占位符 {site} 运行时替换为站点名。
var topupReminderEmailBodies = []string{
	`Hey there, welcome to {site}! 👋

Glad you're here. If you ever find the free tier a bit limiting, topping up is the easiest fix — your concurrency goes up right away and the usage caps come off, so you can just use it however you like without constantly watching the numbers. And if anything ever comes up, just open a ticket. A real person will get back to you as soon as we see it. We're here to make sure you have a smooth ride.

BR
{site}`,
	`Welcome to {site}! Really glad to have you with us. 😊

A quick tip: once you top up, your concurrency gets a nice boost and your usage limits are lifted — no more stopping halfway or worrying about quotas. It's the easiest way to actually enjoy the service. And don't hesitate to submit a ticket if you need anything; we read every one and reply as soon as we can. Thanks for being here.

BR
{site}`,
	`Hi, and welcome to {site}! 🎉

We want you to get the most out of this. If the free limits start feeling tight, a top-up unlocks higher concurrency and removes the usage caps entirely — you'll feel the difference right away. And we're not hard to reach: open a ticket anytime and we'll get back to you once we've seen it. Enjoy the ride!

BR
{site}`,
	`Welcome to {site}! So happy you're here. 🙌

Here's the thing — a lot of users tell us the free limits slow them down. The fix is simple: top up, and your concurrency goes up while the usage caps disappear, so you can just focus on what you're doing. And if you ever need a hand, just open a ticket. We actually read them and reply as soon as we see them. Thanks for trusting us.

BR
{site}`,
	`Hey, welcome aboard {site}! 👋

We're glad to have you. If you're enjoying the service and want more room to breathe, topping up is the way to go — higher concurrency, no usage caps, and you can use it as much as you need. And remember, we're always one ticket away. Submit one anytime and we'll reply as soon as we see it. Thanks for being part of this.

BR
{site}`,
	`Welcome to {site}! Really appreciate you being here. 😊

Want to get the full experience? A top-up raises your concurrency and opens up your usage limits completely — no more hitting walls mid-task. It's a small step that makes a big difference. And if anything comes up, just open a ticket. We'll get back to you as soon as we see it. Enjoy!

BR
{site}`,
	`Hi there, welcome to {site}! 🎈

We're here to make things easy for you. If the free tier starts holding you back, a quick top-up boosts your concurrency and lifts the usage caps — so you can just use the service without the hassle. And we're always listening: open a ticket whenever you need, and we'll reply as soon as we see it. Thanks for choosing us.

BR
{site}`,
	`Welcome to {site}! Glad you found us. 🙏

Quick tip from us: topping up is the easiest way to unlock the full experience — your concurrency goes up and the usage limits come off, so you can use it freely and without interruption. And if you ever need help, just submit a ticket. We read every one and reply as soon as we can. Enjoy your time here!

BR
{site}`,
	`Hey, welcome to {site}! 👋

We want you to really enjoy the service. When you're ready for more, a top-up gives you higher concurrency and removes the usage caps — no more waiting or watching limits. It's worth it. And if anything ever comes up, just open a ticket; we'll get back to you as soon as we see it. Thanks for being with us.

BR
{site}`,
	`Welcome to {site}! So glad you're here. 😊

Here's a friendly heads-up: if the free limits ever feel tight, topping up is the simplest way to unlock more — higher concurrency, no usage caps, and you can use it to your heart's content. And we're always here if you need us: open a ticket anytime and we'll reply as soon as we see it. Thanks for trusting {site}.

BR
{site}`,
}

// buildTopupReminderSubject 组装邮件主题（替换站点名）。
func buildTopupReminderSubject(siteName string) string {
	name := strings.TrimSpace(siteName)
	if name == "" {
		name = "Sub2API"
	}
	return strings.ReplaceAll(topupReminderDefaultSubject, "{site}", name)
}

// renderTopupReminderBody 取第 idx（取模）条正文并替换站点名。
func renderTopupReminderBody(siteName string, idx int) string {
	if len(topupReminderEmailBodies) == 0 {
		return ""
	}
	if idx < 0 {
		idx = -idx
	}
	body := topupReminderEmailBodies[idx%len(topupReminderEmailBodies)]
	name := strings.TrimSpace(siteName)
	if name == "" {
		name = "Sub2API"
	}
	return strings.ReplaceAll(body, "{site}", name)
}
