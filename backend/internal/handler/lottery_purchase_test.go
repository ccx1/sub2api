package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/handler/dto"
	"github.com/Wei-Shaw/sub2api/internal/lottery"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type lotteryPurchaseStub struct {
	lotteryUserService
	userID int64
	key    string
	input  lottery.PurchaseRequest
}

func (s *lotteryPurchaseStub) PurchaseChances(_ context.Context, userID int64, key string, input lottery.PurchaseRequest) (*lottery.ChancePurchase, error) {
	s.userID, s.key, s.input = userID, key, input
	return &lottery.ChancePurchase{ID: 18, Count: input.Count, Cost: .5, Balance: 7.5}, nil
}

func TestLotteryPurchaseHandlerUsesAuthenticatedIdentityAndOriginalKey(t *testing.T) {
	for _, count := range []int{1, 3, 5, 7, 10, 20, 50, 100, 10000} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			stub := &lotteryPurchaseStub{}
			body := fmt.Sprintf(`{"count":%d,"config_version":3,"user_id":99,"cost":0,"unit_price":0}`, count)
			c, recorder := lotteryTestContext(body, true)
			(&LotteryHandler{service: stub}).PurchaseChances(c)
			require.Equal(t, 200, recorder.Code)
			require.Equal(t, int64(7), stub.userID)
			require.Equal(t, "original-batch-key", stub.key)
			require.Equal(t, lottery.PurchaseRequest{Count: count, ConfigVersion: 3}, stub.input)
			require.Contains(t, recorder.Body.String(), `"balance":7.5`)
		})
	}
}

func TestLotteryPurchaseHandlerPassesDynamicOptionIdentity(t *testing.T) {
	stub := &lotteryPurchaseStub{}
	c, recorder := lotteryTestContext(`{"count":3,"config_version":4,"option_id":"three","cost":0}`, true)
	(&LotteryHandler{service: stub}).PurchaseChances(c)
	require.Equal(t, 200, recorder.Code)
	require.Equal(t, lottery.PurchaseRequest{Count: 3, ConfigVersion: 4, OptionID: "three"}, stub.input)
}

func TestLotteryPurchaseHandlerRejectsUnauthenticatedAndInvalidParameters(t *testing.T) {
	for _, test := range []struct {
		body string
		auth bool
		code int
	}{
		{`{"count":1,"config_version":1}`, false, 401},
		{`{"count":0,"config_version":1}`, true, 400},
		{`{"count":-1,"config_version":1}`, true, 400},
		{`{"count":10001,"config_version":1}`, true, 400},
		{`{"count":1.5,"config_version":1}`, true, 400},
		{`{"count":1,"config_version":0}`, true, 400},
		{`{"count":1,"config_version":-1}`, true, 400},
		{`{"count":1}`, true, 400},
		{`{`, true, 400},
	} {
		t.Run(test.body, func(t *testing.T) {
			stub := &lotteryPurchaseStub{}
			c, recorder := lotteryTestContext(test.body, test.auth)
			(&LotteryHandler{service: stub}).PurchaseChances(c)
			require.Equal(t, test.code, recorder.Code)
			require.Zero(t, stub.userID)
		})
	}
}

func TestLotteryPostgresHTTPBalancePurchaseAndRealRewardAdapter(t *testing.T) {
	client, db := lotteryHTTPDatabase(t)
	ddl, err := migrations.FS.ReadFile("321_lottery_chance_purchases.sql")
	require.NoError(t, err)
	_, err = db.Exec(string(ddl))
	require.NoError(t, err)
	_, err = db.Exec(`UPDATE users SET balance=20 WHERE id=2`)
	require.NoError(t, err)
	svc := lottery.NewService(client, db, service.NewLotteryRewards(client, nil, nil, nil, nil))
	userHandler, adminHandler := NewLotteryHandler(svc), admin.NewLotteryHandler(svc)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		userID := int64(2)
		if strings.HasPrefix(c.Request.URL.Path, "/admin/") {
			userID = 1
		}
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: userID})
	})
	router.GET("/admin/config", adminHandler.Config)
	router.PUT("/admin/config", adminHandler.Save)
	router.GET("/lottery", userHandler.Current)
	router.POST("/lottery/chances/purchase", userHandler.PurchaseChances)
	router.POST("/lottery/draw", userHandler.Draw)
	redeemRepo := repository.NewRedeemCodeRepository(client)
	redeemHandler := NewRedeemHandler(service.NewRedeemService(redeemRepo, nil, nil, nil, nil, client, nil, nil))
	router.GET("/redeem/history", redeemHandler.GetHistory)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	request := func(method, path, key string, input, output any, status int) {
		t.Helper()
		body, err := json.Marshal(input)
		require.NoError(t, err)
		req, err := http.NewRequest(method, server.URL+path, bytes.NewReader(body))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", key)
		response, err := server.Client().Do(req)
		require.NoError(t, err)
		defer response.Body.Close()
		var envelope struct {
			Code    int             `json:"code"`
			Data    json.RawMessage `json:"data"`
			Message string          `json:"message"`
		}
		require.NoError(t, json.NewDecoder(response.Body).Decode(&envelope))
		require.Equal(t, status, response.StatusCode, envelope.Message)
		if status == 200 {
			require.Zero(t, envelope.Code)
		}
		if output != nil {
			require.NoError(t, json.Unmarshal(envelope.Data, output))
		}
	}
	var cfg lottery.Config
	request("GET", "/admin/config", "", nil, &cfg, 200)
	cfg.Enabled = true
	cfg.BalancePurchase = lottery.BalancePurchaseConfig{Enabled: true, UnitPrice: .25}
	displayProbability := .01
	cfg.Prizes = []lottery.Prize{{ID: "cash", Name: "余额奖励", Type: lottery.PrizeBalance, Amount: .2, Probability: 100, DisplayProbability: &displayProbability, Enabled: true}}
	request("PUT", "/admin/config", "", cfg, &cfg, 200)
	var state lottery.UserState
	request("GET", "/lottery", "", nil, &state, 200)
	require.Equal(t, 100.0, cfg.Prizes[0].Probability)
	require.NotNil(t, state.Config.Prizes[0].DisplayProbability)
	require.Equal(t, .01, *state.Config.Prizes[0].DisplayProbability)
	publicJSON, err := json.Marshal(state.Config.Prizes[0])
	require.NoError(t, err)
	var publicFields map[string]any
	require.NoError(t, json.Unmarshal(publicJSON, &publicFields))
	require.NotContains(t, publicFields, "probability")
	require.Equal(t, .01, publicFields["display_probability"])
	require.Equal(t, cfg.BalancePurchase, state.Config.BalancePurchase)
	input := map[string]any{"count": 5, "config_version": cfg.Version, "user_id": 1, "cost": 0, "unit_price": 0}
	var purchase lottery.ChancePurchase
	request("POST", "/lottery/chances/purchase", "buy-five", input, &purchase, 200)
	require.Equal(t, 1.25, purchase.Cost)
	require.Equal(t, 18.75, purchase.Balance)
	require.Equal(t, int64(5), purchase.Account.AvailableChances)
	request("POST", "/lottery/chances/purchase", "buy-five", input, &purchase, 200)
	require.True(t, purchase.Replayed)
	var batch lottery.DrawBatch
	request("POST", "/lottery/draw", "draw-paid", map[string]int{"count": 1}, &batch, 200)
	require.Equal(t, "fulfilled", batch.Results[0].Status)
	request("GET", "/lottery", "", nil, &state, 200)
	require.Equal(t, int64(4), state.Account.AvailableChances)
	require.Zero(t, state.Account.EarnedChances)
	request("POST", "/lottery/chances/purchase", "insufficient", lottery.PurchaseRequest{Count: 100, ConfigVersion: cfg.Version}, nil, 409)
	cfg.BalancePurchase.Options[1].Cost = 2.5
	request("PUT", "/admin/config", "", cfg, &cfg, 200)
	request("POST", "/lottery/chances/purchase", "stale", input, nil, 409)
	request("POST", "/lottery/chances/purchase", "buy-five", input, &purchase, 200)
	require.Equal(t, 1.25, purchase.Cost)
	var balance, recharged float64
	var purchases, rewards int64
	require.NoError(t, db.QueryRow(`SELECT balance,total_recharged FROM users WHERE id=2`).Scan(&balance, &recharged))
	require.Equal(t, 18.95, balance)
	require.Zero(t, recharged)
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM lottery_chance_purchases WHERE user_id=2`).Scan(&purchases))
	require.Equal(t, int64(1), purchases)
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM redeem_codes WHERE type='lottery_reward' AND used_by=2`).Scan(&rewards))
	require.Equal(t, int64(1), rewards)
	var history struct {
		Items []dto.RedeemCode `json:"items"`
		Total int              `json:"total"`
	}
	request("GET", "/redeem/history?page=1&page_size=20", "", nil, &history, 200)
	require.Equal(t, 2, history.Total)
	foundPurchase := false
	for _, item := range history.Items {
		if item.Type != "lottery_purchase" {
			continue
		}
		foundPurchase = true
		require.Equal(t, -1.25, item.Value)
		require.Equal(t, fmt.Sprintf("LOTTERY-P-%d", purchase.ID), item.Code)
		require.NotNil(t, item.Notes)
		require.Equal(t, "余额兑换抽奖次数：5 次", *item.Notes)
	}
	require.True(t, foundPurchase)
	rechargedByHistory, err := redeemRepo.SumPositiveBalanceByUser(context.Background(), 2)
	require.NoError(t, err)
	require.Zero(t, rechargedByHistory)
}
