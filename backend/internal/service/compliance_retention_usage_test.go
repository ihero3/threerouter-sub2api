package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type complianceRetentionTestRepo struct {
	profile *UserComplianceProfile
}

func (r *complianceRetentionTestRepo) GetByUserID(context.Context, int64) (*UserComplianceProfile, error) {
	return r.profile, nil
}
func (r *complianceRetentionTestRepo) Create(context.Context, *UserComplianceProfile) error {
	return nil
}
func (r *complianceRetentionTestRepo) Update(context.Context, *UserComplianceProfile) error {
	return nil
}
func (r *complianceRetentionTestRepo) Upsert(context.Context, *UserComplianceProfile) error {
	return nil
}

func TestApplyComplianceRetentionAuditMode(t *testing.T) {
	profileSvc := NewUserComplianceProfileService(&complianceRetentionTestRepo{
		profile: &UserComplianceProfile{
			UserID:              42,
			ZDRMode:             "audit",
			DetailRetentionDays: 30,
		},
	})
	log := &UsageLog{}
	before := time.Now()
	applyComplianceRetention(context.Background(), profileSvc, 42, log)

	require.False(t, log.AggregateOnly)
	require.NotNil(t, log.RetentionExpiresAt)
	require.False(t, log.RetentionExpiresAt.Before(before.AddDate(0, 0, 30)))
}

func TestApplyComplianceRetentionAggregateOnlyMode(t *testing.T) {
	profileSvc := NewUserComplianceProfileService(&complianceRetentionTestRepo{
		profile: &UserComplianceProfile{
			UserID:              43,
			ZDRMode:             "aggregate_only",
			DetailRetentionDays: 7,
		},
	})
	log := &UsageLog{}
	applyComplianceRetention(context.Background(), profileSvc, 43, log)

	require.True(t, log.AggregateOnly)
	require.Nil(t, log.RetentionExpiresAt)
}

func TestApplyComplianceRetentionMissingServiceIsBestEffort(t *testing.T) {
	log := &UsageLog{}
	require.NotPanics(t, func() {
		applyComplianceRetention(context.Background(), nil, 44, log)
	})
	require.False(t, log.AggregateOnly)
	require.Nil(t, log.RetentionExpiresAt)
}
