package service

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// stubEmailDomainRepo 同时实现 IP 库与域库两套仓储能力，
// 因为域库服务挂在 *IPReputationService 上，需要它能被断言成域库接口。
type stubEmailDomainRepo struct {
	*stubIPReputationRepo

	domainEntry *RiskEmailDomainEntry
	domainErr   error
	hits        int
	attempts    int
	attemptErr  error
	upserts     []RiskEmailDomainUpsert
	links       []string
	refreshed   []string
	email       string
	backfillIDs []int64
	statusSet   string
}

func (r *stubEmailDomainRepo) GetRiskEmailDomain(context.Context, string) (*RiskEmailDomainEntry, error) {
	return r.domainEntry, r.domainErr
}
func (r *stubEmailDomainRepo) UpsertRiskEmailDomains(_ context.Context, entries []RiskEmailDomainUpsert) error {
	r.upserts = append(r.upserts, entries...)
	return nil
}
func (r *stubEmailDomainRepo) AddRiskEmailDomainUserLinks(_ context.Context, domains []string, _ int64, _, _ string) error {
	r.links = append(r.links, domains...)
	return nil
}
func (r *stubEmailDomainRepo) RefreshRiskEmailDomainEvidence(_ context.Context, domains []string) error {
	r.refreshed = append(r.refreshed, domains...)
	return nil
}
func (r *stubEmailDomainRepo) IncrementRiskEmailDomainHit(context.Context, string) error {
	r.hits++
	return nil
}
func (r *stubEmailDomainRepo) ListRiskEmailDomains(context.Context, RiskEmailDomainFilter) ([]RiskEmailDomainEntry, int, error) {
	return nil, 0, nil
}
func (r *stubEmailDomainRepo) UpdateRiskEmailDomainStatus(_ context.Context, _ string, status, _ string) error {
	r.statusSet = status
	return nil
}
func (r *stubEmailDomainRepo) GetUserEmail(context.Context, int64) (string, error) {
	return r.email, nil
}
func (r *stubEmailDomainRepo) ListRiskEmailDomainBackfillUserIDs(context.Context, int) ([]int64, error) {
	return r.backfillIDs, nil
}
func (r *stubEmailDomainRepo) IncrementRiskIPAttempt(context.Context, string, string) (int, error) {
	r.attempts++
	return r.attempts, r.attemptErr
}

func newStubEmailDomainRepo() *stubEmailDomainRepo {
	return &stubEmailDomainRepo{stubIPReputationRepo: &stubIPReputationRepo{}}
}

func TestNormalizeRiskEmailDomain(t *testing.T) {
	cases := []struct {
		name  string
		email string
		want  string
		valid bool
	}{
		{name: "普通域", email: "dbfs2wne@hotmail.college", want: "hotmail.college", valid: true},
		{name: "大写归一", email: "A@Example.COM", want: "example.com", valid: true},
		{name: "带空白", email: "  a@example.com  ", want: "example.com", valid: true},
		{name: "无 @", email: "example.com", valid: false},
		{name: "只有主机名无 TLD", email: "a@localhost", valid: false},
		{name: "空域", email: "a@", valid: false},
		{name: "空串", email: "", valid: false},
		{name: "域里带斜杠", email: "a@exa/mple.com", valid: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := NormalizeRiskEmailDomain(tc.email)
			require.Equal(t, tc.valid, ok)
			require.Equal(t, tc.want, got)
		})
	}
}

func TestCheckRegistrationEmailDomain(t *testing.T) {
	ctx := context.Background()

	t.Run("命中 active 且证据数达标时拒绝", func(t *testing.T) {
		repo := newStubEmailDomainRepo()
		repo.domainEntry = &RiskEmailDomainEntry{
			Domain: "fineshyt.id", Status: RiskEmailDomainStatusActive,
			Reason: RiskEmailDomainReasonDisabledUser, EvidenceUsers: 2,
		}
		svc := NewIPReputationService(repo, nil)
		require.ErrorIs(t, svc.CheckRegistrationEmailDomain(ctx, "abc@fineshyt.id"), ErrRegistrationEmailDomainBlocked)
	})

	t.Run("证据数不足阈值时放行", func(t *testing.T) {
		repo := newStubEmailDomainRepo()
		repo.domainEntry = &RiskEmailDomainEntry{
			Domain: "fineshyt.id", Status: RiskEmailDomainStatusActive,
			Reason: RiskEmailDomainReasonDisabledUser, EvidenceUsers: 1,
		}
		svc := NewIPReputationService(repo, nil)
		require.NoError(t, svc.CheckRegistrationEmailDomain(ctx, "abc@fineshyt.id"))
	})

	t.Run("确定性原因无需累计证据即拦截", func(t *testing.T) {
		repo := newStubEmailDomainRepo()
		repo.domainEntry = &RiskEmailDomainEntry{
			Domain: "temp-mail-pro.com", Status: RiskEmailDomainStatusActive,
			Reason: RiskEmailDomainReasonTempMailMX, EvidenceUsers: 0,
		}
		svc := NewIPReputationService(repo, nil)
		require.ErrorIs(t, svc.CheckRegistrationEmailDomain(ctx, "abc@temp-mail-pro.com"), ErrRegistrationEmailDomainBlocked)
	})

	t.Run("released 放行", func(t *testing.T) {
		repo := newStubEmailDomainRepo()
		repo.domainEntry = &RiskEmailDomainEntry{
			Domain: "fineshyt.id", Status: RiskEmailDomainStatusReleased, EvidenceUsers: 9,
		}
		svc := NewIPReputationService(repo, nil)
		require.NoError(t, svc.CheckRegistrationEmailDomain(ctx, "abc@fineshyt.id"))
	})

	t.Run("公共邮箱域即使入库也不拦", func(t *testing.T) {
		repo := newStubEmailDomainRepo()
		repo.domainEntry = &RiskEmailDomainEntry{
			Domain: "gmail.com", Status: RiskEmailDomainStatusActive, EvidenceUsers: 99,
		}
		svc := NewIPReputationService(repo, nil)
		require.NoError(t, svc.CheckRegistrationEmailDomain(ctx, "abc@gmail.com"))
	})

	t.Run("未入库的域放行", func(t *testing.T) {
		repo := newStubEmailDomainRepo()
		svc := NewIPReputationService(repo, nil)
		require.NoError(t, svc.CheckRegistrationEmailDomain(ctx, "abc@example.com"))
	})

	t.Run("存储异常 fail-open", func(t *testing.T) {
		repo := newStubEmailDomainRepo()
		repo.domainErr = context.DeadlineExceeded
		svc := NewIPReputationService(repo, nil)
		require.NoError(t, svc.CheckRegistrationEmailDomain(ctx, "abc@example.com"))
	})

	t.Run("仓储未实现域库能力时整体降级", func(t *testing.T) {
		// 只实现 IP 库的桩：域库必须静默关闭，不能因为类型断言失败 panic。
		svc := NewIPReputationService(&stubIPReputationRepo{}, nil)
		require.NoError(t, svc.CheckRegistrationEmailDomain(ctx, "abc@fineshyt.id"))
	})
}

func TestIngestUserEmailDomain(t *testing.T) {
	ctx := context.Background()

	t.Run("普通域入库并登记证据", func(t *testing.T) {
		repo := newStubEmailDomainRepo()
		repo.email = "dbfs2wne@fineshyt.id"
		svc := NewIPReputationService(repo, nil)
		require.NoError(t, svc.IngestUserEmailDomain(ctx, 7144, RiskEmailDomainReasonDisabledUser, RiskEmailDomainSourceAdminDisable))
		require.Len(t, repo.upserts, 1)
		require.Equal(t, "fineshyt.id", repo.upserts[0].Domain)
		require.Equal(t, []string{"fineshyt.id"}, repo.links)
		require.Equal(t, []string{"fineshyt.id"}, repo.refreshed)
	})

	t.Run("公共邮箱域不入库", func(t *testing.T) {
		// 一旦把 gmail.com 写进域库，误伤的是全站大部分人。
		repo := newStubEmailDomainRepo()
		repo.email = "someone@gmail.com"
		svc := NewIPReputationService(repo, nil)
		require.NoError(t, svc.IngestUserEmailDomain(ctx, 1, RiskEmailDomainReasonDisabledUser, RiskEmailDomainSourceBackfill))
		require.Empty(t, repo.upserts)
		require.Empty(t, repo.links)
	})
}

func TestRecordRegistrationReject(t *testing.T) {
	ctx := context.Background()

	t.Run("合法公网 IP 累计失败次数", func(t *testing.T) {
		repo := newStubEmailDomainRepo()
		svc := NewIPReputationService(repo, nil)
		svc.RecordRegistrationReject(ctx, "37.187.29.146", "email_domain_blocked")
		require.Equal(t, 1, repo.attempts)
	})

	t.Run("内网/非法 IP 不累计", func(t *testing.T) {
		repo := newStubEmailDomainRepo()
		svc := NewIPReputationService(repo, nil)
		svc.RecordRegistrationReject(ctx, "127.0.0.1", "email_risk")
		svc.RecordRegistrationReject(ctx, "", "email_risk")
		require.Zero(t, repo.attempts)
	})
}

func TestSetRiskEmailDomainStatus(t *testing.T) {
	ctx := context.Background()

	t.Run("非法状态拒绝", func(t *testing.T) {
		repo := newStubEmailDomainRepo()
		svc := NewIPReputationService(repo, nil)
		require.Error(t, svc.SetRiskEmailDomainStatus(ctx, "fineshyt.id", "bogus", ""))
	})

	t.Run("放行只改状态", func(t *testing.T) {
		repo := newStubEmailDomainRepo()
		svc := NewIPReputationService(repo, nil)
		require.NoError(t, svc.SetRiskEmailDomainStatus(ctx, "@fineshyt.id", RiskEmailDomainStatusReleased, "误伤"))
		require.Equal(t, RiskEmailDomainStatusReleased, repo.statusSet)
		require.Empty(t, repo.upserts, "放行不应该新建记录")
	})

	t.Run("手工封禁先落行再改状态", func(t *testing.T) {
		repo := newStubEmailDomainRepo()
		svc := NewIPReputationService(repo, nil)
		require.NoError(t, svc.SetRiskEmailDomainStatus(ctx, "fineshyt.id", RiskEmailDomainStatusActive, ""))
		require.Len(t, repo.upserts, 1)
		require.Equal(t, RiskEmailDomainReasonManual, repo.upserts[0].Reason)
		require.Equal(t, RiskEmailDomainStatusActive, repo.statusSet)
	})
}

// TestEmailDomainReputationWiringGuards 锁死域库的接线：少一条，功能就静默失效。
func TestEmailDomainReputationWiringGuards(t *testing.T) {
	read := func(path string) string {
		t.Helper()
		content, err := os.ReadFile(path)
		require.NoError(t, err, path)
		return string(content)
	}

	auth := read("auth_service.go")
	require.Contains(t, auth, "s.ipReputation.CheckRegistrationEmailDomain(ctx, email)",
		"注册/发码必须查垃圾邮箱域库")
	require.GreaterOrEqual(t, strings.Count(auth, "CheckRegistrationEmailDomain(ctx, email)"), 3,
		"注册、同步发码、异步发码三个入口都要查域库，漏一个就留了后门")
	require.Contains(t, auth, "s.ipReputation.RecordTempMailDomain(ctx, email)",
		"MX 命中一次性邮箱时必须把域写进域库")

	adminSingle := read("admin_user.go")
	require.Contains(t, adminSingle, "s.ipReputation.IngestUserEmailDomainAsync(ctx, user.ID",
		"管理员单个禁用必须沉淀邮箱域")

	adminBatch := read("admin_user_email_blacklist.go")
	require.Contains(t, adminBatch, "s.ipReputation.IngestUserEmailDomain(ingestCtx, userID",
		"批量禁用必须沉淀邮箱域（顺序处理，不能每用户一个 goroutine）")
	require.NotContains(t, adminBatch, "IngestUserEmailDomainAsync(ctx, userID",
		"批量禁用不能给每个用户起一个异步 goroutine")

	userSvc := read("user_service.go")
	require.Contains(t, userSvc, "s.ipReputation.IngestUserEmailDomainAsync(ctx, userID",
		"用户状态禁用路径必须沉淀邮箱域")

	routes := read("../server/routes/admin.go")
	require.Contains(t, routes, `admin.Group("/risk/email-domains")`,
		"管理端必须能查/放行邮箱域库，否则一次误伤无法纠正")
}
