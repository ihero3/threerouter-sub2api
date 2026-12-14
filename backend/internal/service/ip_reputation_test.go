package service

import (
	"context"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

// stubIPReputationRepo 只实现被测路径需要的方法，其余保持零值。
type stubIPReputationRepo struct {
	entry       *RiskIPBlacklistEntry
	err         error
	hits        int
	targets     []RiskIPBackfillTarget
	networkIPs  []string
	linkReasons []string
}

func (r *stubIPReputationRepo) CollectUserNetworkIPs(context.Context, int64) ([]string, error) {
	return r.networkIPs, nil
}
func (r *stubIPReputationRepo) UpsertRiskIPBlacklist(context.Context, []RiskIPUpsert) error {
	return nil
}
func (r *stubIPReputationRepo) AddRiskIPUserLinks(_ context.Context, _ []string, _ int64, reason, _ string) error {
	r.linkReasons = append(r.linkReasons, reason)
	return nil
}
func (r *stubIPReputationRepo) RefreshRiskIPEvidenceCount(context.Context, []string) error {
	return nil
}
func (r *stubIPReputationRepo) GetRiskIPBlacklist(context.Context, string) (*RiskIPBlacklistEntry, error) {
	return r.entry, r.err
}
func (r *stubIPReputationRepo) IncrementRiskIPHit(context.Context, string) error {
	r.hits++
	return nil
}
func (r *stubIPReputationRepo) ListRiskIPBlacklist(context.Context, RiskIPListFilter) ([]RiskIPBlacklistEntry, int, error) {
	return nil, 0, nil
}
func (r *stubIPReputationRepo) UpdateRiskIPBlacklistStatus(context.Context, string, string, string) error {
	return nil
}
func (r *stubIPReputationRepo) ListRiskIPBackfillTargets(context.Context, int) ([]RiskIPBackfillTarget, error) {
	return r.targets, nil
}

func TestNormalizeRiskIP(t *testing.T) {
	cases := []struct {
		name  string
		raw   string
		want  string
		valid bool
	}{
		{name: "公网 IPv4", raw: "37.187.29.146", want: "37.187.29.146", valid: true},
		{name: "带空白", raw: "  37.187.29.146  ", want: "37.187.29.146", valid: true},
		{name: "IPv4 映射的 IPv6 归一成 IPv4", raw: "::ffff:37.187.29.146", want: "37.187.29.146", valid: true},
		{name: "公网 IPv6", raw: "2001:db8::1", want: "2001:db8::1", valid: true},
		// 下面这些一律不入库：入库会把内网/本机地址写成黑名单，配置异常时可能堵死整站注册。
		{name: "回环", raw: "127.0.0.1", valid: false},
		{name: "内网", raw: "10.0.0.8", valid: false},
		{name: "链路本地", raw: "169.254.1.1", valid: false},
		{name: "未指定", raw: "0.0.0.0", valid: false},
		{name: "空串", raw: "   ", valid: false},
		{name: "非法", raw: "not-an-ip", valid: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := NormalizeRiskIP(tc.raw)
			require.Equal(t, tc.valid, ok)
			require.Equal(t, tc.want, got)
		})
	}
}

func TestCheckRegistrationIP(t *testing.T) {
	ctx := context.Background()

	t.Run("命中 active 且证据数达标时拒绝", func(t *testing.T) {
		repo := &stubIPReputationRepo{entry: &RiskIPBlacklistEntry{
			IP: "37.187.29.146", Status: RiskIPStatusActive, EvidenceUsers: 1,
		}}
		svc := NewIPReputationService(repo, nil)
		require.ErrorIs(t, svc.CheckRegistrationIP(ctx, "37.187.29.146"), ErrRegistrationIPBlacklisted)
	})

	t.Run("released 放行", func(t *testing.T) {
		repo := &stubIPReputationRepo{entry: &RiskIPBlacklistEntry{
			IP: "37.187.29.146", Status: RiskIPStatusReleased, EvidenceUsers: 9,
		}}
		svc := NewIPReputationService(repo, nil)
		require.NoError(t, svc.CheckRegistrationIP(ctx, "37.187.29.146"))
	})

	t.Run("未入库的 IP 放行", func(t *testing.T) {
		repo := &stubIPReputationRepo{}
		svc := NewIPReputationService(repo, nil)
		require.NoError(t, svc.CheckRegistrationIP(ctx, "37.187.29.146"))
	})

	t.Run("存储异常 fail-open", func(t *testing.T) {
		repo := &stubIPReputationRepo{err: context.DeadlineExceeded}
		svc := NewIPReputationService(repo, nil)
		require.NoError(t, svc.CheckRegistrationIP(ctx, "37.187.29.146"))
	})

	t.Run("内网 IP 不查库直接放行", func(t *testing.T) {
		repo := &stubIPReputationRepo{entry: &RiskIPBlacklistEntry{
			IP: "10.0.0.8", Status: RiskIPStatusActive, EvidenceUsers: 5,
		}}
		svc := NewIPReputationService(repo, nil)
		require.NoError(t, svc.CheckRegistrationIP(ctx, "10.0.0.8"))
	})

	// 失败累计口径：即使这个 IP 名下从来没有被禁用的账号，只要在注册路径被拒够了次数，
	// 也要拦下来——这是代理池唯一绕不过去的信号。
	t.Run("无证据但失败次数达阈值时拒绝", func(t *testing.T) {
		repo := &stubIPReputationRepo{entry: &RiskIPBlacklistEntry{
			IP: "37.187.29.146", Status: RiskIPStatusActive,
			EvidenceUsers: 0, AttemptCount: riskIPAttemptDefaultLimit,
		}}
		svc := NewIPReputationService(repo, nil)
		require.ErrorIs(t, svc.CheckRegistrationIP(ctx, "37.187.29.146"), ErrRegistrationIPBlacklisted)
	})

	t.Run("失败次数未达阈值时放行", func(t *testing.T) {
		repo := &stubIPReputationRepo{entry: &RiskIPBlacklistEntry{
			IP: "37.187.29.146", Status: RiskIPStatusActive,
			EvidenceUsers: 0, AttemptCount: riskIPAttemptDefaultLimit - 1,
		}}
		svc := NewIPReputationService(repo, nil)
		require.NoError(t, svc.CheckRegistrationIP(ctx, "37.187.29.146"))
	})

	t.Run("人工放行的 IP 不因失败次数重新拦截", func(t *testing.T) {
		repo := &stubIPReputationRepo{entry: &RiskIPBlacklistEntry{
			IP: "37.187.29.146", Status: RiskIPStatusReleased,
			EvidenceUsers: 0, AttemptCount: 99,
		}}
		svc := NewIPReputationService(repo, nil)
		require.NoError(t, svc.CheckRegistrationIP(ctx, "37.187.29.146"))
	})
}

// TestBackfillRiskUsers 回溯范围覆盖「已禁用」与「判风险但仍 active」两类账号，
// 并按目标各自记录入库原因。
func TestBackfillRiskUsers(t *testing.T) {
	repo := &stubIPReputationRepo{
		networkIPs: []string{"37.187.29.146"},
		targets: []RiskIPBackfillTarget{
			{UserID: 11, Reason: RiskIPReasonDisabledUser},
			{UserID: 12, Reason: RiskIPReasonRiskUser},
		},
	}
	svc := NewIPReputationService(repo, nil)
	processed, err := svc.BackfillRiskUsers(context.Background(), 100)
	require.NoError(t, err)
	require.Equal(t, 2, processed)
	require.Equal(t, []string{RiskIPReasonDisabledUser, RiskIPReasonRiskUser}, repo.linkReasons)
}

// TestIPReputationWiringGuards 锁死「注册必查库 + 禁用必入库」的接线。
// IP 库服务本身再有单测，如果某次重构把这两条调用删掉，功能就会静默失效——
// 这正是生产上「代码写了但风控没生效」的教训，所以用静态哨兵兜住。
func TestIPReputationWiringGuards(t *testing.T) {
	read := func(path string) string {
		t.Helper()
		content, err := os.ReadFile(path)
		require.NoError(t, err, path)
		return string(content)
	}

	auth := read("auth_service.go")
	require.Contains(t, auth, "s.ipReputation.CheckRegistrationIP(ctx, registerIP)",
		"邮箱注册必须查垃圾 IP 库")
	require.Contains(t, auth, "s.ipReputation.CheckRegistrationIP(ctx, clientIPFromContext(ctx))",
		"发码前必须查垃圾 IP 库，避免继续消耗 SMTP 配额")

	adminSingle := read("admin_user.go")
	require.Contains(t, adminSingle, "s.ipReputation.IngestUserNetworkAsync(ctx, user.ID",
		"管理员单个禁用必须沉淀 IP")

	adminBatch := read("admin_user_email_blacklist.go")
	require.Contains(t, adminBatch, "s.ipReputation.IngestUserNetwork(ingestCtx, userID",
		"管理员批量禁用必须沉淀 IP（且必须单 goroutine 顺序处理，不能每用户一个 goroutine）")
	require.NotContains(t, adminBatch, "IngestUserNetworkAsync(ctx, userID",
		"批量禁用不能给每个用户起一个异步 goroutine")

	userSvc := read("user_service.go")
	require.Contains(t, userSvc, "s.ipReputation.IngestUserNetworkAsync(ctx, userID",
		"用户状态禁用路径必须沉淀 IP")

	wire := read("../../cmd/server/wire_gen.go")
	require.Contains(t, wire, "userService.SetIPReputationService(ipReputationService)")
	require.Contains(t, wire, "authService.SetIPReputationService(ipReputationService)")
	require.Contains(t, wire, "adminUserHandler.SetIPReputationService(ipReputationService)")
	require.Contains(t, wire, "SetIPReputationService(*service.IPReputationService)")

	repo := read("../repository/risk_ip_repo.go")
	require.Contains(t, repo, "u.risk_level IN ('suspect', 'abnormal')",
		"IP 库回溯必须覆盖 suspect / abnormal 账号，不能只回溯已禁用账号")
	require.NotContains(t, repo, "'ip_suspect'",
		"ip_suspect 是已废弃的轻标记，不得进入 IP 库回溯范围")
}
