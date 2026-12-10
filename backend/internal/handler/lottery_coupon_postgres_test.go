package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/lottery"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestLotteryCouponPostgresHTTPDrawAndWallet(t *testing.T) {
	client, db := lotteryHTTPDatabase(t)
	_, err := db.Exec(`ALTER TABLE payment_orders ADD COLUMN id BIGSERIAL PRIMARY KEY`)
	require.NoError(t, err)
	for _, file := range []string{"324_lottery_guarantee.sql", "333_recharge_coupons.sql"} {
		raw, err := migrations.FS.ReadFile(file)
		require.NoError(t, err)
		_, err = db.Exec(string(raw))
		require.NoError(t, err)
	}
	svc := lottery.NewService(client, db, service.NewLotteryRewards(client, nil, nil, nil, nil))
	pay := service.NewPaymentService(client, nil, nil, nil, nil, nil, nil, nil, nil)
	template, err := pay.SaveCouponTemplate(t.Context(), 0, service.CouponTemplate{Name: "满100减10", Kind: "fixed", Currency: "CNY", MinAmount: 100, Value: 10, ValidDays: 7, Enabled: true, MaxIssues: 1})
	require.NoError(t, err)
	cfg, err := svc.Config(t.Context())
	require.NoError(t, err)
	cfg.Enabled = true
	cfg.Prizes = []lottery.Prize{{ID: "coupon", Name: "充值优惠券", Type: lottery.PrizeCoupon, CouponTemplateID: &template.ID, Probability: 100, Enabled: true}}
	_, err = svc.SaveConfig(t.Context(), 1, *cfg)
	require.NoError(t, err)
	_, err = svc.GrantChances(t.Context(), 1, "coupon-grant", lottery.GrantRequest{UserID: 2, Count: 2, Reason: "测试发券"})
	require.NoError(t, err)
	h := NewLotteryHandler(svc)
	router := gin.New()
	router.Use(func(c *gin.Context) { c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 2}) })
	router.POST("/draw", h.Draw)
	router.GET("/coupons", NewPaymentHandler(pay, nil).ListMyCoupons)
	draw := func(key string, status int) map[string]json.RawMessage {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/draw", bytes.NewBufferString(`{"count":1,"user_id":999}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", key)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		require.Equal(t, status, w.Code, w.Body.String())
		var envelope map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &envelope))
		return envelope
	}
	response := draw("coupon-draw", 200)
	var batch lottery.DrawBatch
	require.NoError(t, json.Unmarshal(response["data"], &batch))
	require.Equal(t, "fulfilled", batch.Results[0].Status)
	require.Equal(t, "满100减10", batch.Results[0].Prize.CouponName)
	require.Equal(t, int64(2), batch.Results[0].UserID)
	require.Equal(t, int64(1), batch.Account.AvailableChances)
	response = draw("coupon-draw", 200)
	require.NoError(t, json.Unmarshal(response["data"], &batch))
	require.True(t, batch.Replayed)
	response = draw("coupon-exhausted", 400)
	require.JSONEq(t, `"COUPON_ISSUE_LIMIT"`, string(response["reason"]))
	wallet := httptest.NewRecorder()
	router.ServeHTTP(wallet, httptest.NewRequest(http.MethodGet, "/coupons?user_id=999", nil))
	require.Equal(t, 200, wallet.Code, wallet.Body.String())
	var envelope struct {
		Data struct {
			Items []service.UserCoupon `json:"items"`
			Total int                  `json:"total"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(wallet.Body.Bytes(), &envelope))
	require.Equal(t, 1, envelope.Data.Total)
	require.Equal(t, int64(2), envelope.Data.Items[0].UserID)
	require.Equal(t, "lottery", envelope.Data.Items[0].Source)
	var used, issued int
	require.NoError(t, db.QueryRow(`SELECT used_chances FROM lottery_accounts WHERE user_id=2`).Scan(&used))
	require.NoError(t, db.QueryRow(`SELECT issued_count FROM recharge_coupon_templates WHERE id=$1`, template.ID).Scan(&issued))
	require.Equal(t, 1, used)
	require.Equal(t, 1, issued)
}
