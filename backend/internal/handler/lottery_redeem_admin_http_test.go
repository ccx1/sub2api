package handler

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/lottery"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestLotteryRedeemPostgresAdminGenerateUserRedeemAndDraw(t *testing.T) {
	client, db := lotteryHTTPDatabase(t)
	repo := repository.NewRedeemCodeRepository(client)
	adminSvc := service.NewAdminService(nil, nil, nil, nil, nil, nil, repo,
		nil, nil, nil, nil, nil, nil, client,
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	redeemSvc := service.NewRedeemService(repo, lotteryChanceRedeemUserReader{db: db}, nil, nil, nil, client, nil, nil)
	lotto := lottery.NewService(client, db, nil)
	cfg, err := lotto.Config(context.Background())
	require.NoError(t, err)
	cfg.Enabled = true
	cfg.Prizes = []lottery.Prize{{ID: "none", Name: "谢谢参与", Type: lottery.PrizeNone, Enabled: true, Probability: 100}}
	_, err = lotto.SaveConfig(context.Background(), 1, *cfg)
	require.NoError(t, err)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		userID := int64(2)
		if strings.Contains(c.Request.URL.Path, "/admin/") {
			userID = 1
		}
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: userID})
	})
	adminHandler := admin.NewRedeemHandler(adminSvc, redeemSvc)
	userHandler := NewLotteryHandler(lotto)
	router.POST("/api/v1/admin/redeem-codes/generate", adminHandler.Generate)
	router.POST("/api/v1/redeem", NewRedeemHandler(redeemSvc).Redeem)
	router.POST("/api/v1/lottery/draw", userHandler.Draw)
	request := func(path, body string, status int) json.RawMessage {
		t.Helper()
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Idempotency-Key", path+body)
		router.ServeHTTP(w, r)
		require.Equal(t, status, w.Code, w.Body.String())
		var result struct {
			Data json.RawMessage `json:"data"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &result))
		return result.Data
	}
	var codes []struct {
		Code  string `json:"code"`
		Type  string `json:"type"`
		Value int    `json:"value"`
	}
	data := request("/api/v1/admin/redeem-codes/generate", `{"count":1,"type":"lottery_chances","value":3,"expires_in_days":7}`, 200)
	require.NoError(t, json.Unmarshal(data, &codes))
	require.Len(t, codes, 1)
	require.Equal(t, "lottery_chances", codes[0].Type)
	require.Equal(t, 3, codes[0].Value)
	redeemBody, err := json.Marshal(map[string]string{"code": codes[0].Code})
	require.NoError(t, err)
	request("/api/v1/redeem", string(redeemBody), 200)
	request("/api/v1/lottery/draw", `{"count":1}`, 200)
	request("/api/v1/redeem", string(redeemBody), 409)
	state, err := lotto.Current(context.Background(), 2)
	require.NoError(t, err)
	require.Equal(t, int64(3), state.Account.GrantedChances)
	require.Equal(t, int64(1), state.Account.UsedChances)
	require.Equal(t, int64(2), state.Account.AvailableChances)
	var balance, recharged float64
	require.NoError(t, db.QueryRow(`SELECT balance,total_recharged FROM users WHERE id=2`).Scan(&balance, &recharged))
	require.Equal(t, float64(-10), balance)
	require.Zero(t, recharged)
}
