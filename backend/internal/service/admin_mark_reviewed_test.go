package service

import (
	"context"
	"testing"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// markReviewedUserRepo 用嵌入接口满足方法众多的 UserRepository，
// 并显式实现所有「复核放行」会碰的可选接口，用来断言「只盖章」路径
// 绝不会顺手退款 / 清风险标记 / 复活账号。
type markReviewedUserRepo struct {
	UserRepository
	user         *User
	getErr       error
	markErr      error
	markCalled   bool
	markedID     int64
	clearCalled  bool
	updateCalled bool
	refundCalled bool
}

func (m *markReviewedUserRepo) GetByID(_ context.Context, _ int64) (*User, error) {
	return m.user, m.getErr
}

func (m *markReviewedUserRepo) MarkUserReviewed(_ context.Context, id int64) error {
	m.markCalled = true
	m.markedID = id
	return m.markErr
}

func (m *markReviewedUserRepo) ClearUserRiskReview(_ context.Context, _ int64) error {
	m.clearCalled = true
	return nil
}

func (m *markReviewedUserRepo) Update(_ context.Context, _ *User, _ UserUpdateFields) error {
	m.updateCalled = true
	return nil
}

func (m *markReviewedUserRepo) RefundIPBalancePenalties(_ context.Context, _ int64) (float64, error) {
	m.refundCalled = true
	return 100, nil
}

type markReviewedExemptionInvalidator struct {
	RiskExemptionInvalidator
	ids []int64
}

func (m *markReviewedExemptionInvalidator) Invalidate(id int64) {
	m.ids = append(m.ids, id)
}

// TestAdminMarkUserReviewed_OnlyStampsExemption 覆盖「标记已复核」只写豁免凭据：
// 不退款、不清标记、不改 status、不失效认证缓存，但必须立即失效豁免缓存。
func TestAdminMarkUserReviewed_OnlyStampsExemption(t *testing.T) {
	repo := &markReviewedUserRepo{
		user: &User{ID: 42, Role: RoleUser, Status: StatusDisabled, RiskLevel: AffiliateRiskLevelNone},
	}
	exemption := &markReviewedExemptionInvalidator{}
	auth := &riskEnforceAuthCache{}
	s := &adminServiceImpl{
		userRepo:                 repo,
		riskExemptionInvalidator: exemption,
		authCacheInvalidator:     auth,
	}

	if err := s.AdminMarkUserReviewed(context.Background(), 42); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !repo.markCalled || repo.markedID != 42 {
		t.Fatalf("MarkUserReviewed called=%v id=%d, want true/42", repo.markCalled, repo.markedID)
	}
	if repo.refundCalled || repo.clearCalled || repo.updateCalled {
		t.Fatal("mark-reviewed must not refund, clear risk marks or reactivate the user")
	}
	if len(exemption.ids) != 1 || exemption.ids[0] != 42 {
		t.Fatalf("exemption cache invalidations = %v, want [42]", exemption.ids)
	}
	if len(auth.userIDs) != 0 {
		t.Fatalf("auth cache must not be invalidated (nothing about auth changed), got %v", auth.userIDs)
	}
	if repo.user.Status != StatusDisabled {
		t.Fatalf("disabled user must stay disabled after mark-reviewed, got %q", repo.user.Status)
	}
}

// TestAdminMarkUserReviewed_RejectsInvalidUserID 非法 id 必须在触碰仓储前被拒绝。
func TestAdminMarkUserReviewed_RejectsInvalidUserID(t *testing.T) {
	repo := &markReviewedUserRepo{user: &User{ID: 1}}
	s := &adminServiceImpl{userRepo: repo}

	err := s.AdminMarkUserReviewed(context.Background(), 0)
	if err == nil {
		t.Fatal("expected error for invalid user id, got nil")
	}
	if infraerrors.Reason(err) != "INVALID_USER_ID" {
		t.Fatalf("reason = %q, want INVALID_USER_ID", infraerrors.Reason(err))
	}
	if repo.markCalled {
		t.Fatal("MarkUserReviewed must not be called for an invalid user id")
	}
}

// TestAdminMarkUserReviewed_StopsOnRepoError 仓储失败时不得失效豁免缓存。
func TestAdminMarkUserReviewed_StopsOnRepoError(t *testing.T) {
	repo := &markReviewedUserRepo{user: &User{ID: 43}, markErr: context.Canceled}
	exemption := &markReviewedExemptionInvalidator{}
	s := &adminServiceImpl{userRepo: repo, riskExemptionInvalidator: exemption}

	if err := s.AdminMarkUserReviewed(context.Background(), 43); err == nil {
		t.Fatal("expected repository error, got nil")
	}
	if len(exemption.ids) != 0 {
		t.Fatalf("exemption cache must not be invalidated on failure, got %v", exemption.ids)
	}
}

// TestAdminMarkUserReviewed_RequiresMarkCapability 仓储未接入只盖章能力时必须显式报错，
// 不能静默退化成带退款+复活副作用的完整复核。
func TestAdminMarkUserReviewed_RequiresMarkCapability(t *testing.T) {
	repo := &riskEnforceUserRepo{user: &User{ID: 44}}
	s := &adminServiceImpl{userRepo: repo}

	err := s.AdminMarkUserReviewed(context.Background(), 44)
	if err == nil {
		t.Fatal("expected service unavailable error, got nil")
	}
	if infraerrors.Reason(err) != "REVIEW_MARK_UNAVAILABLE" {
		t.Fatalf("reason = %q, want REVIEW_MARK_UNAVAILABLE", infraerrors.Reason(err))
	}
}
