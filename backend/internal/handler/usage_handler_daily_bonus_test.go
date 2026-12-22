package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type dailyBonusServiceStub struct {
	result      *service.DailyBonusUsageResult
	gotUserID   int64
	gotPage     int
	gotPageSize int
}

func (s *dailyBonusServiceStub) Status(context.Context, int64) (service.PromotionDailyCreditStatus, error) {
	return service.PromotionDailyCreditStatus{}, nil
}

func (s *dailyBonusServiceStub) Claim(context.Context, int64) (service.PromotionDailyCreditStatus, error) {
	return service.PromotionDailyCreditStatus{}, nil
}

func (s *dailyBonusServiceStub) DailyUsage(_ context.Context, userID int64, page, pageSize int) (*service.DailyBonusUsageResult, error) {
	s.gotUserID = userID
	s.gotPage = page
	s.gotPageSize = pageSize
	return s.result, nil
}

func newDailyBonusRouter(svc service.PromotionDailyCreditService, userID int64) *gin.Engine {
	gin.SetMode(gin.TestMode)
	handler := NewUsageHandler(nil, nil, nil, nil)
	handler.SetPromotionDailyCreditService(svc)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set(string(middleware2.ContextKeyUser), middleware2.AuthSubject{UserID: userID})
		c.Next()
	})
	router.GET("/usage/daily-bonus", handler.GetMyDailyBonusUsage)
	return router
}

func TestGetMyDailyBonusUsage_ReturnsTodayOverviewAndRecords(t *testing.T) {
	stub := &dailyBonusServiceStub{result: &service.DailyBonusUsageResult{
		Global: service.DailyBonusUsage{
			Enabled: true, AmountUSD: 1, Currency: "USD", Timezone: "America/Los_Angeles",
			GrantDate: "2026-12-22", Claimed: true, RemainingUSD: 0.7,
			RequestCount: 1, CoveredTotal: 0.3,
		},
		Records: []service.DailyBonusUsageRecord{{
			UsageLog:       service.UsageLog{RequestID: "req-1", Model: "gpt-5", ActualCost: 0.3, DailyCreditCost: 0.3},
			CoveredAmount:  0.3,
			BalanceCharged: 0,
		}},
		Total: 1, Page: 1, PageSize: 20, Pages: 1,
	}}
	router := newDailyBonusRouter(stub, 7)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/usage/daily-bonus?page=1&page_size=50", nil)
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)

	var body struct {
		Data struct {
			Global struct {
				Enabled      bool    `json:"enabled"`
				AmountUSD    float64 `json:"amount_usd"`
				GrantDate    string  `json:"grant_date"`
				Claimed      bool    `json:"claimed"`
				RemainingUSD float64 `json:"remaining_usd"`
				RequestCount int64   `json:"request_count"`
				CoveredTotal float64 `json:"covered_total"`
			} `json:"global"`
			Records []struct {
				RequestID      string  `json:"request_id"`
				CoveredAmount  float64 `json:"covered_amount"`
				BalanceCharged float64 `json:"balance_charged"`
			} `json:"records"`
			Total    int64 `json:"total"`
			Page     int   `json:"page"`
			PageSize int   `json:"page_size"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.True(t, body.Data.Global.Enabled)
	require.Equal(t, "2026-12-22", body.Data.Global.GrantDate)
	require.InDelta(t, 0.7, body.Data.Global.RemainingUSD, 1e-9)
	require.Equal(t, int64(1), body.Data.Global.RequestCount)
	require.Len(t, body.Data.Records, 1)
	require.Equal(t, "req-1", body.Data.Records[0].RequestID)
	require.InDelta(t, 0.3, body.Data.Records[0].CoveredAmount, 1e-9)
	require.InDelta(t, 0.0, body.Data.Records[0].BalanceCharged, 1e-9)

	require.Equal(t, int64(7), stub.gotUserID, "只查当前登录用户")
	require.Equal(t, 1, stub.gotPage)
	require.Equal(t, 50, stub.gotPageSize)
}

func TestGetMyDailyBonusUsage_NilServiceReturnsDisabled(t *testing.T) {
	router := newDailyBonusRouter(nil, 7)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/usage/daily-bonus", nil)
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)

	var body struct {
		Data struct {
			Global struct {
				Enabled bool `json:"enabled"`
			} `json:"global"`
			Records []any `json:"records"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.False(t, body.Data.Global.Enabled)
	require.NotNil(t, body.Data.Records, "空列表必须序列化为 []，不能是 null")
	require.Empty(t, body.Data.Records)
}

func TestGetMyDailyBonusUsage_Unauthorized(t *testing.T) {
	gin.SetMode(gin.TestMode)
	handler := NewUsageHandler(nil, nil, nil, nil)
	handler.SetPromotionDailyCreditService(&dailyBonusServiceStub{})
	router := gin.New()
	router.GET("/usage/daily-bonus", handler.GetMyDailyBonusUsage)

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/usage/daily-bonus", nil))
	require.Equal(t, http.StatusUnauthorized, rec.Code)
}
