package handler

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/handler/dto"
	"github.com/Wei-Shaw/sub2api/internal/lottery"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func lotteryHTTPDatabase(t *testing.T) (*ent.Client, *sql.DB) {
	t.Helper()
	dsn := os.Getenv("LOTTERY_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("dedicated lottery HTTP test database is not configured")
	}
	address, err := url.Parse(dsn)
	require.NoError(t, err)
	require.True(t, strings.HasSuffix(address.Path, "lottery_test"))
	bootstrap, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	schema := "http_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	_, err = bootstrap.Exec(`CREATE SCHEMA ` + pq.QuoteIdentifier(schema))
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = bootstrap.Exec(`DROP SCHEMA ` + pq.QuoteIdentifier(schema) + ` CASCADE`)
		_ = bootstrap.Close()
	})
	query := address.Query()
	query.Set("search_path", schema)
	address.RawQuery = query.Encode()
	db, err := sql.Open("postgres", address.String())
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(`CREATE TABLE users(id BIGINT PRIMARY KEY,email TEXT,status TEXT DEFAULT 'active',balance NUMERIC(20,8),total_recharged NUMERIC(20,8) DEFAULT 0,deleted_at TIMESTAMPTZ,updated_at TIMESTAMPTZ DEFAULT NOW());
CREATE TABLE payment_orders(user_id BIGINT,order_type TEXT,completed_at TIMESTAMPTZ,amount NUMERIC(20,2),pay_amount NUMERIC(20,2),fee_rate NUMERIC(10,4),refund_amount NUMERIC(20,2),status TEXT,refund_at TIMESTAMPTZ,provider_snapshot JSONB);
CREATE TABLE redeem_codes(id BIGSERIAL PRIMARY KEY,code VARCHAR(32) NOT NULL UNIQUE,type VARCHAR(20) NOT NULL DEFAULT 'balance',value NUMERIC(20,8) NOT NULL DEFAULT 0,status VARCHAR(20) NOT NULL DEFAULT 'unused',used_by BIGINT REFERENCES users(id),used_at TIMESTAMPTZ,created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),notes TEXT,expires_at TIMESTAMPTZ,group_id BIGINT,validity_days INT NOT NULL DEFAULT 30);
INSERT INTO users(id,email,balance) VALUES(1,'admin@example.test',0),(2,'owner@example.test',-10)`)
	require.NoError(t, err)
	ddl, err := migrations.FS.ReadFile("318_lottery.sql")
	require.NoError(t, err)
	_, err = db.Exec(string(ddl))
	require.NoError(t, err)
	typedDDL, err := migrations.FS.ReadFile("319_lottery_fragment_types.sql")
	require.NoError(t, err)
	_, err = db.Exec(string(typedDDL))
	require.NoError(t, err)
	historyDDL, err := migrations.FS.ReadFile("320_lottery_balance_history.sql")
	require.NoError(t, err)
	_, err = db.Exec(string(historyDDL))
	require.NoError(t, err)
	return ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db))), db
}

func TestLotteryPostgresHTTPAdminGrantTenDrawAndFragmentExchange(t *testing.T) {
	client, db := lotteryHTTPDatabase(t)
	svc := lottery.NewService(client, db, service.NewLotteryRewards(client, nil, nil, nil, nil))
	userHandler, adminHandler := NewLotteryHandler(svc), admin.NewLotteryHandler(svc)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		id := int64(2)
		if strings.HasPrefix(c.Request.URL.Path, "/admin/") {
			id = 1
		}
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: id})
	})
	router.GET("/admin/config", adminHandler.Config)
	router.PUT("/admin/config", adminHandler.Save)
	router.POST("/admin/grants", adminHandler.Grant)
	router.POST("/draw", userHandler.Draw)
	router.GET("/current", userHandler.Current)
	router.GET("/records", userHandler.Records)
	router.GET("/winners", userHandler.Winners)
	router.POST("/exchange", userHandler.Exchange)
	redeemRepo := repository.NewRedeemCodeRepository(client)
	redeemHandler := NewRedeemHandler(service.NewRedeemService(redeemRepo, nil, nil, nil, nil, client, nil, nil))
	router.GET("/redeem/history", redeemHandler.GetHistory)
	server := httptest.NewServer(router)
	defer server.Close()
	request := func(method, path, key string, input, output any) string {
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
		require.Equal(t, 200, response.StatusCode, envelope.Message)
		require.Zero(t, envelope.Code)
		if output != nil {
			require.NoError(t, json.Unmarshal(envelope.Data, output))
		}
		return string(envelope.Data)
	}
	var cfg lottery.Config
	request("GET", "/admin/config", "", nil, &cfg)
	cfg.Enabled = true
	cfg.FragmentRule.Enabled = true
	cfg.Prizes = []lottery.Prize{{ID: "balance", Name: "余额奖", Type: lottery.PrizeBalance, Amount: .2, Probability: 100, Enabled: true}}
	request("PUT", "/admin/config", "config", cfg, &cfg)
	request("POST", "/admin/grants", "grant-11", lottery.GrantRequest{UserID: 2, Count: 11, Reason: "活动补偿"}, nil)
	var batch lottery.DrawBatch
	request("POST", "/draw", "ten-draw", map[string]int{"count": 10}, &batch)
	require.Len(t, batch.Results, 10)
	for _, record := range batch.Results {
		require.Equal(t, "fulfilled", record.Status)
	}
	require.Equal(t, int64(1), batch.Account.AvailableChances)
	originalID := batch.ID
	request("POST", "/draw", "ten-draw", map[string]int{"count": 10}, &batch)
	require.True(t, batch.Replayed)
	require.Equal(t, originalID, batch.ID)
	request("GET", "/admin/config", "", nil, &cfg)
	cfg.Prizes = []lottery.Prize{{ID: "fragments", Name: "幸运碎片", Type: lottery.PrizeFragment, FragmentCount: 20, Probability: 100, Enabled: true}}
	request("PUT", "/admin/config", "new-pool", cfg, &cfg)
	request("POST", "/draw", "fragment-draw", map[string]int{"count": 1}, &batch)
	require.Equal(t, int64(20), batch.Account.Fragments)
	request("POST", "/exchange", "exchange", map[string]int64{"rule_version": cfg.FragmentRule.Version}, nil)
	request("POST", "/exchange", "exchange", map[string]int64{"rule_version": cfg.FragmentRule.Version}, nil)
	var state lottery.UserState
	current := request("GET", "/current", "", nil, &state)
	require.Zero(t, state.Account.Fragments)
	require.Zero(t, state.Account.AvailableChances)
	require.Equal(t, float64(1), state.Account.ExchangedBalance)
	require.NotContains(t, current, "probability")
	require.NotContains(t, current, "display_only")
	var history lottery.Page[lottery.DrawRecord]
	request("GET", "/records?user_id=1&page=2&page_size=5", "", nil, &history)
	require.Equal(t, int64(11), history.Total)
	require.Len(t, history.Items, 5)
	for _, record := range history.Items {
		require.Equal(t, int64(2), record.UserID)
	}
	winners := request("GET", "/winners", "", nil, nil)
	require.NotContains(t, winners, "owner@example.test")
	require.NotContains(t, winners, "user_id")
	var balance, recharged float64
	require.NoError(t, db.QueryRow(`SELECT balance,total_recharged FROM users WHERE id=2`).Scan(&balance, &recharged))
	require.InDelta(t, -7, balance, 1e-9)
	require.Zero(t, recharged)

	request("GET", "/admin/config", "", nil, &cfg)
	cfg.FragmentTypes = append(cfg.FragmentTypes,
		lottery.FragmentType{ID: "basic", Name: "普通碎片", Enabled: true},
		lottery.FragmentType{ID: "advanced", Name: "高级碎片", Enabled: true})
	target := "advanced"
	cfg.FragmentRules = append(cfg.FragmentRules,
		lottery.FragmentExchangeRule{ID: "upgrade", Name: "合成高级碎片", Enabled: true, SourceFragmentID: "basic", Required: 100, RewardType: "fragment", TargetFragmentID: &target, TargetFragmentCount: 1},
		lottery.FragmentExchangeRule{ID: "cash-advanced", Name: "高级碎片兑换余额", Enabled: true, SourceFragmentID: "advanced", Required: 1, RewardType: "balance", Balance: 2})
	cfg.Prizes = []lottery.Prize{{ID: "basic-prize", Name: "普通碎片 ×100", Type: lottery.PrizeFragment, FragmentID: "basic", FragmentCount: 100, Probability: 100, Enabled: true}}
	request("PUT", "/admin/config", "typed-pool", cfg, &cfg)
	request("POST", "/admin/grants", "grant-typed", lottery.GrantRequest{UserID: 2, Count: 1, Reason: "测试自定义碎片"}, nil)
	request("POST", "/draw", "basic-fragment-draw", map[string]int{"count": 1}, &batch)
	require.Equal(t, "basic", batch.Results[0].Prize.FragmentID)
	versions := map[string]int64{}
	for _, rule := range cfg.FragmentRules {
		versions[rule.ID] = rule.Version
	}
	var converted lottery.ExchangeRecord
	request("POST", "/exchange", "upgrade-fragments", map[string]any{"rule_id": "upgrade", "rule_version": versions["upgrade"]}, &converted)
	require.Equal(t, "fragment", converted.RewardType)
	require.Equal(t, int64(1), converted.TargetFragmentCount)
	require.Zero(t, converted.Balance)
	request("POST", "/exchange", "upgrade-fragments", map[string]any{"rule_id": "upgrade", "rule_version": versions["upgrade"]}, &converted)
	require.True(t, converted.Replayed)
	require.NoError(t, db.QueryRow(`SELECT balance,total_recharged FROM users WHERE id=2`).Scan(&balance, &recharged))
	require.InDelta(t, -7, balance, 1e-9)
	request("POST", "/exchange", "cash-advanced", map[string]any{"rule_id": "cash-advanced", "rule_version": versions["cash-advanced"]}, &converted)
	require.Equal(t, "balance", converted.RewardType)
	require.Equal(t, "高级碎片", converted.SourceFragmentName)
	require.NoError(t, db.QueryRow(`SELECT balance,total_recharged FROM users WHERE id=2`).Scan(&balance, &recharged))
	require.InDelta(t, -5, balance, 1e-9)
	require.Zero(t, recharged)
	request("GET", "/current", "", nil, &state)
	require.Zero(t, state.Account.AvailableChances)
	for _, wallet := range state.Account.FragmentWallets {
		require.Zero(t, wallet.Balance)
	}
	var redeemed struct {
		Items []dto.RedeemCode `json:"items"`
		Total int              `json:"total"`
	}
	request("GET", "/redeem/history?user_id=1&page=1&page_size=20", "", nil, &redeemed)
	require.Equal(t, 12, redeemed.Total)
	require.Len(t, redeemed.Items, 12)
	counts := map[string]int{}
	for _, item := range redeemed.Items {
		require.NotNil(t, item.UsedBy)
		require.Equal(t, int64(2), *item.UsedBy)
		require.Equal(t, "used", item.Status)
		require.NotNil(t, item.Notes)
		require.Contains(t, *item.Notes, "幸运抽奖")
		require.True(t, strings.HasPrefix(item.Code, "LOTTERY-"))
		counts[item.Type]++
	}
	require.Equal(t, 10, counts[service.RedeemTypeLotteryReward])
	require.Equal(t, 2, counts[service.RedeemTypeLotteryExchange])
	request("GET", "/redeem/history?page=2&page_size=5", "", nil, &redeemed)
	require.Equal(t, 12, redeemed.Total)
	require.Len(t, redeemed.Items, 5)
	recharged, err := redeemRepo.SumPositiveBalanceByUser(t.Context(), 2)
	require.NoError(t, err)
	require.Zero(t, recharged)

	cfg.Prizes = []lottery.Prize{
		{ID: "z-visible", Name: "第一个展示奖", Type: lottery.PrizeBalance, Amount: 1, Enabled: true},
		{ID: "hidden-cash", Name: "隐藏余额奖", Type: lottery.PrizeBalance, Amount: .5, Probability: 100, Enabled: true, HideFromPool: true},
		{ID: "a-visible", Name: "第二个展示奖", Type: lottery.PrizeCustom, Description: "人工发放", Enabled: true, DisplayOnly: true},
	}
	request("PUT", "/admin/config", "hidden-pool", cfg, &cfg)
	request("GET", "/admin/config", "", nil, &cfg)
	require.Equal(t, "z-visible", cfg.Prizes[0].ID)
	require.Equal(t, "hidden-cash", cfg.Prizes[1].ID)
	require.True(t, cfg.Prizes[1].HideFromPool)
	current = request("GET", "/current", "", nil, &state)
	require.Len(t, state.Config.Prizes, 2)
	require.Equal(t, "z-visible", state.Config.Prizes[0].ID)
	require.Equal(t, "a-visible", state.Config.Prizes[1].ID)
	require.NotContains(t, current, "hidden-cash")
	require.NotContains(t, current, "hide_from_pool")
	request("POST", "/admin/grants", "hidden-grant", lottery.GrantRequest{UserID: 2, Count: 1, Reason: "隐藏奖测试"}, nil)
	request("POST", "/draw", "hidden-draw", map[string]int{"count": 1}, &batch)
	require.Equal(t, "hidden-cash", batch.Results[0].Prize.ID)
	require.Equal(t, "fulfilled", batch.Results[0].Status)
	request("GET", "/redeem/history?page=1&page_size=20", "", nil, &redeemed)
	require.Equal(t, 13, redeemed.Total)
	require.Equal(t, "幸运抽奖获得：隐藏余额奖", *redeemed.Items[0].Notes)
}
