package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type topupReminderRepoStub struct {
	recipients []TopupReminderEmailRecipient
	calls      int
	lastStart  time.Time
	lastEnd    time.Time
}

func (r *topupReminderRepoStub) ListDailyUnpaidAPIUsers(_ context.Context, start, end time.Time) ([]TopupReminderEmailRecipient, error) {
	r.calls++
	r.lastStart = start
	r.lastEnd = end
	return r.recipients, nil
}

// 版本兼容：让 stub 满足 NewTopupReminderEmailService 的 UsageLogRepository 入参。
type topupReminderUsageRepoStub struct {
	UsageLogRepository
	list *topupReminderRepoStub
}

func (r *topupReminderUsageRepoStub) ListDailyUnpaidAPIUsers(ctx context.Context, start, end time.Time) ([]TopupReminderEmailRecipient, error) {
	return r.list.ListDailyUnpaidAPIUsers(ctx, start, end)
}

type topupReminderSent struct {
	to, subject, body string
}

func newTopupReminderTestService(t *testing.T, enabled bool, recipients []TopupReminderEmailRecipient, now time.Time) (*TopupReminderEmailService, *promoSettingRepoStub, *[]topupReminderSent) {
	t.Helper()
	repo := newPromoSettingRepoStub()
	if enabled {
		repo.values[SettingKeyTopupReminderEmail] = "true"
	}
	// site_name 走 GetSiteName，未配置时回退默认名。
	repo.values[SettingKeySiteName] = "Threerouter"
	settings := &SettingService{settingRepo: repo}

	stub := &topupReminderRepoStub{recipients: recipients}
	usageRepo := &topupReminderUsageRepoStub{list: stub}

	svc := NewTopupReminderEmailService(usageRepo, &EmailService{}, settings, nil, nil)
	svc.distributedLockOn = false
	svc.tryDayRunFn = func() bool { return true }
	svc.stopCtx, svc.stop = context.WithCancel(context.Background())
	t.Cleanup(func() { svc.stop() })

	svc.nowFn = func() time.Time { return now }
	var sent []topupReminderSent
	svc.sendFn = func(_ context.Context, to, subject, body string) error {
		sent = append(sent, topupReminderSent{to: to, subject: subject, body: body})
		return nil
	}
	return svc, repo, &sent
}

func TestTopupReminder_DisabledDoesNothing(t *testing.T) {
	now := time.Date(2026, 12, 25, 17, 0, 0, 0, time.UTC) // 美西 09:00
	svc, _, sent := newTopupReminderTestService(t, false, []TopupReminderEmailRecipient{{UserID: 1, Email: "a@example.com"}}, now)

	svc.runOnce()

	require.Len(t, *sent, 0, "开关关闭时不得发信")
	require.False(t, svc.completedDay("2026-12-25"), "关闭时不得标记已完成")
}

func TestTopupReminder_BeforeTriggerHourDoesNothing(t *testing.T) {
	// 2026-12-26 07:00 UTC = 2026-12-25 23:00 PST；再减一小时 = 22:00 PST，仍未到 16:00? 22:00 已过 16:00。
	// 取 2026-12-25 15:30 PST = 2026-12-25 23:30 UTC。
	now := time.Date(2026, 12, 25, 23, 30, 0, 0, time.UTC)
	svc, _, sent := newTopupReminderTestService(t, true, []TopupReminderEmailRecipient{{UserID: 1, Email: "a@example.com"}}, now)

	svc.runOnce()

	require.Len(t, *sent, 0, "未到美西 16:00 不得发信")
	require.False(t, svc.completedDay("2026-12-25"))
}

func TestTopupReminder_SendsAtTriggerHourWithSiteBranding(t *testing.T) {
	// 2026-12-25 16:00 PST = 2026-12-26 00:00 UTC。
	now := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	recipients := []TopupReminderEmailRecipient{
		{UserID: 1, Email: "a@example.com"},
		{UserID: 2, Email: "b@example.com"},
		{UserID: 3, Email: "  "}, // 空邮箱跳过
	}
	svc, _, sent := newTopupReminderTestService(t, true, recipients, now)

	svc.runOnce()

	require.Len(t, *sent, 2)
	for _, m := range *sent {
		require.Equal(t, "Welcome to Threerouter!", m.subject)
		require.NotContains(t, m.body, "{site}", "站点名占位符必须被替换")
		require.Contains(t, m.body, "Threerouter", "正文必须带站点名")
		require.Contains(t, strings.ToLower(m.body), "top", "正文必须是充值引导文案")
	}
	require.Equal(t, "a@example.com", (*sent)[0].to)
	require.Equal(t, "b@example.com", (*sent)[1].to)
	require.True(t, svc.completedDay("2026-12-25"), "完成后记录本运营日已处理")

	// 查询窗口必须是美西运营日 [00:00, 次日 00:00)。
	stub := svc.usageRepo.(*topupReminderUsageRepoStub).list
	require.Equal(t, "2026-12-25", stub.lastStart.In(topupReminderLocation()).Format("2006-01-02"))
	require.Equal(t, "2026-12-26", stub.lastEnd.In(topupReminderLocation()).Format("2006-01-02"))
	require.Equal(t, 24*time.Hour, stub.lastEnd.Sub(stub.lastStart))
}

func TestTopupReminder_SameDayRunsOnlyOnce(t *testing.T) {
	now := time.Date(2026, 12, 26, 0, 5, 0, 0, time.UTC) // 美西 2026-12-25 16:05
	svc, _, sent := newTopupReminderTestService(t, true, []TopupReminderEmailRecipient{{UserID: 1, Email: "a@example.com"}}, now)

	svc.runOnce()
	svc.runOnce()

	require.Len(t, *sent, 1, "同一运营日只发一轮")
}

func TestTopupReminder_NextDaySendsAgain(t *testing.T) {
	now := time.Date(2026, 12, 26, 0, 5, 0, 0, time.UTC) // 美西 2026-12-25 16:05
	svc, _, sent := newTopupReminderTestService(t, true, []TopupReminderEmailRecipient{{UserID: 1, Email: "a@example.com"}}, now)

	svc.runOnce()
	require.Len(t, *sent, 1)

	// 次运营日美西 16:05 = 2026-12-27 00:05 UTC。
	svc.nowFn = func() time.Time { return time.Date(2026, 12, 27, 0, 5, 0, 0, time.UTC) }
	svc.runOnce()
	require.Len(t, *sent, 2, "跨运营日应重新发送")
}

func TestTopupReminder_OperatingDayUsesPacificNotUTC(t *testing.T) {
	// 2026-12-26 05:00 UTC = 2026-12-25 21:00 PST：仍属美西 12-25 运营日（已过 16:00）。
	now := time.Date(2026, 12, 26, 5, 0, 0, 0, time.UTC)
	svc, _, sent := newTopupReminderTestService(t, true, []TopupReminderEmailRecipient{{UserID: 1, Email: "a@example.com"}}, now)

	svc.runOnce()

	require.Len(t, *sent, 1)
	require.True(t, svc.completedDay("2026-12-25"))
	// UTC 日期已是 12-26，不能按 UTC 算成次日。
	require.False(t, svc.completedDay("2026-12-26"))
}

func TestTopupReminder_TemplatesMatchFrontendAndBranding(t *testing.T) {
	require.Len(t, topupReminderEmailBodies, 10, "与前端 WELCOME_EMAIL_TEMPLATES 10 条保持一致")
	for i := range topupReminderEmailBodies {
		rendered := renderTopupReminderBody("MySite", i)
		require.NotContains(t, rendered, "{site}", "第 %d 条正文占位符必须被替换", i)
		require.Contains(t, rendered, "MySite")
		require.Contains(t, strings.ToLower(rendered), "top", "第 %d 条必须是充值引导文案", i)
	}
	require.Equal(t, "MySite", renderTopupReminderBody("MySite", 0)[strings.LastIndex(renderTopupReminderBody("MySite", 0), "BR\n")+3:])
	require.Equal(t, "Welcome to MySite!", buildTopupReminderSubject("MySite"))
	require.Equal(t, "Welcome to Sub2API!", buildTopupReminderSubject("  "))
}

func TestTopupReminder_SettingsRoundTrip(t *testing.T) {
	repo := newPromoSettingRepoStub()
	settings := &SettingService{settingRepo: repo}

	cfg, err := settings.GetTopupReminderEmailSettings(context.Background())
	require.NoError(t, err)
	require.False(t, cfg.Enabled, "默认关闭")

	require.NoError(t, settings.SetTopupReminderEmailSettings(context.Background(), &TopupReminderEmailSettings{Enabled: true}))
	cfg, err = settings.GetTopupReminderEmailSettings(context.Background())
	require.NoError(t, err)
	require.True(t, cfg.Enabled)

	require.NoError(t, settings.SetTopupReminderEmailSettings(context.Background(), &TopupReminderEmailSettings{Enabled: false}))
	cfg, err = settings.GetTopupReminderEmailSettings(context.Background())
	require.NoError(t, err)
	require.False(t, cfg.Enabled)
}
