package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type registrationRiskTestSettings struct{}

func (registrationRiskTestSettings) GetIPConsistencySettingsCached(context.Context) IPConsistencySettings {
	return IPConsistencySettings{
		Enabled:       true,
		WindowSeconds: 3600,
		SchemaVersion: ipConsistencySettingsVersion,
	}
}

type registrationRiskTestCache struct{}

func (registrationRiskTestCache) RecordAndListIPs(_ context.Context, _, clientIP string, _ time.Time, _ time.Duration) ([]string, error) {
	return []string{clientIP}, nil
}

func (registrationRiskTestCache) Clear(context.Context, string) error { return nil }

type registrationRiskTestGuard struct {
	blocked bool
	called  bool
}

func (g *registrationRiskTestGuard) CheckRegistrationRiskFirstUse(context.Context, int64, string, string) bool {
	g.called = true
	return g.blocked
}

func TestCheckUserRegistrationRiskFirstUseBlocks(t *testing.T) {
	guard := &registrationRiskTestGuard{blocked: true}
	svc := NewIPConsistencyService(registrationRiskTestCache{}, registrationRiskTestSettings{})
	svc.SetRegistrationRiskGuard(guard)

	violation := svc.CheckUser(context.Background(), 42, RoleUser, "209.50.1.7")

	require.NotNil(t, violation)
	require.True(t, guard.called)
	require.Equal(t, IPConsistencyViolationReasonRegistrationRisk, violation.Reason)
}

func TestCheckUserRegistrationRiskFirstUseDoesNotBlockRegularUsers(t *testing.T) {
	guard := &registrationRiskTestGuard{blocked: false}
	svc := NewIPConsistencyService(registrationRiskTestCache{}, registrationRiskTestSettings{})
	svc.SetRegistrationRiskGuard(guard)

	violation := svc.CheckUser(context.Background(), 43, RoleUser, "209.50.1.7")

	require.Nil(t, violation)
	require.True(t, guard.called)
}
