package admin

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// TestUpdateSettingsMediaPaidQuotaMatrix 锁死后台媒体实付额度配置的校验与写库口径：
// 倍数范围 1~10、生效时间 RFC3339、生效时间写一次后不可改、省略字段保留旧值。
func TestUpdateSettingsMediaPaidQuotaMatrix(t *testing.T) {
	cases := []struct {
		name       string
		stored     map[string]string
		body       map[string]any
		wantStatus int
		wantMult   string
		wantEff    string
	}{
		{
			name:       "multiplier_3_saved",
			stored:     map[string]string{},
			body:       map[string]any{"media_paid_quota_multiplier": 3},
			wantStatus: http.StatusOK,
			wantMult:   "3",
			wantEff:    "",
		},
		{
			name:       "multiplier_0_rejected",
			stored:     map[string]string{},
			body:       map[string]any{"media_paid_quota_multiplier": 0},
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "multiplier_11_rejected",
			stored:     map[string]string{},
			body:       map[string]any{"media_paid_quota_multiplier": 11},
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "effective_at_invalid_rejected",
			stored:     map[string]string{},
			body:       map[string]any{"media_paid_only_effective_at": "2026-12-30 18:00:00"},
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "effective_at_normalized_to_utc",
			stored:     map[string]string{},
			body:       map[string]any{"media_paid_only_effective_at": "2026-12-30T10:00:00-08:00"},
			wantStatus: http.StatusOK,
			wantMult:   "1",
			wantEff:    "2026-12-30T18:00:00Z",
		},
		{
			name: "effective_at_write_once_rejects_change",
			stored: map[string]string{
				service.SettingKeyMediaPaidOnlyEffectiveAt: "2026-12-30T18:00:00Z",
			},
			body:       map[string]any{"media_paid_only_effective_at": "2026-12-31T00:00:00Z"},
			wantStatus: http.StatusBadRequest,
		},
		{
			name: "effective_at_write_once_accepts_same_value",
			stored: map[string]string{
				service.SettingKeyMediaPaidOnlyEffectiveAt: "2026-12-30T18:00:00Z",
				service.SettingKeyMediaPaidQuotaMultiplier: "2",
			},
			body:       map[string]any{"media_paid_only_effective_at": "2026-12-30T18:00:00Z"},
			wantStatus: http.StatusOK,
			wantMult:   "2",
			wantEff:    "2026-12-30T18:00:00Z",
		},
		{
			name: "omitted_fields_keep_previous_values",
			stored: map[string]string{
				service.SettingKeyMediaPaidQuotaMultiplier: "4",
				service.SettingKeyMediaPaidOnlyEffectiveAt: "2026-12-30T18:00:00Z",
			},
			body:       map[string]any{"site_name": "Example"},
			wantStatus: http.StatusOK,
			wantMult:   "4",
			wantEff:    "2026-12-30T18:00:00Z",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, repo := newStepUpSwitchTestHandler(t, tc.stored)
			rec := doUpdateSettings(t, h, tc.body, nil)
			require.Equal(t, tc.wantStatus, rec.Code, rec.Body.String())
			if tc.wantStatus != http.StatusOK {
				return
			}
			require.Equal(t, tc.wantMult, repo.values[service.SettingKeyMediaPaidQuotaMultiplier])
			require.Equal(t, tc.wantEff, repo.values[service.SettingKeyMediaPaidOnlyEffectiveAt])
		})
	}
}
