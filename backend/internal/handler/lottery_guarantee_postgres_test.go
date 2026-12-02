package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/lottery"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func lotteryGuaranteeHTTPMode(t *testing.T, prize lottery.PrizeSnapshot) string {
	t.Helper()
	raw, err := json.Marshal(prize)
	require.NoError(t, err)
	var fields map[string]any
	require.NoError(t, json.Unmarshal(raw, &fields))
	mode, _ := fields["guarantee_mode"].(string)
	return mode
}

func TestLotteryGuaranteePostgresHTTPConfigDrawHistoryBalanceAndReplay(t *testing.T) {
	client, db := lotteryHTTPDatabase(t)
	ddl, err := migrations.FS.ReadFile("324_lottery_guarantee.sql")
	require.NoError(t, err)
	_, err = db.Exec(string(ddl))
	require.NoError(t, err)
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
	server := httptest.NewServer(router)
	defer server.Close()
	request := func(method, path, key string, input, output any) string {
		t.Helper()
		body, marshalErr := json.Marshal(input)
		require.NoError(t, marshalErr)
		req, requestErr := http.NewRequest(method, server.URL+path, bytes.NewReader(body))
		require.NoError(t, requestErr)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", key)
		response, callErr := server.Client().Do(req)
		require.NoError(t, callErr)
		defer response.Body.Close()
		var envelope struct {
			Code    int             `json:"code"`
			Data    json.RawMessage `json:"data"`
			Message string          `json:"message"`
		}
		require.NoError(t, json.NewDecoder(response.Body).Decode(&envelope))
		require.Equal(t, http.StatusOK, response.StatusCode, envelope.Message)
		require.Zero(t, envelope.Code)
		if output != nil {
			require.NoError(t, json.Unmarshal(envelope.Data, output))
		}
		return string(envelope.Data)
	}
	var cfg lottery.Config
	request("GET", "/admin/config", "", nil, &cfg)
	cfg.Enabled = true
	cfg.Prizes = []lottery.Prize{
		{ID: "none", Name: "谢谢参与", Type: lottery.PrizeNone, Probability: 100, Enabled: true},
		{ID: "guarantee-hidden-balance", Name: "保底余额", Type: lottery.PrizeBalance, Amount: 1, Enabled: true, HideFromPool: true},
	}
	require.NoError(t, json.Unmarshal([]byte(`{"guarantee":{"enabled":true,"mode":"interval","threshold":3,"prize_ids":["guarantee-hidden-balance"]}}`), &cfg))
	saved := request("PUT", "/admin/config", "config", cfg, &cfg)
	require.Contains(t, saved, `"threshold":3`)
	require.Contains(t, saved, `"mode":"interval"`)
	request("POST", "/admin/grants", "grant", lottery.GrantRequest{UserID: 2, Count: 11, Reason: "保底链路回归"}, nil)
	current := request("GET", "/current", "", nil, nil)
	require.NotContains(t, current, "guarantee-hidden-balance")
	require.NotContains(t, current, "probability")
	var batch lottery.DrawBatch
	request("POST", "/draw", "ten", map[string]int{"count": 10}, &batch)
	require.Len(t, batch.Results, 10)
	require.Equal(t, 10, batch.Count)
	require.Equal(t, int64(10), batch.Account.UsedChances)
	require.Equal(t, int64(1), batch.Account.AvailableChances)
	for i, record := range batch.Results {
		if (i+1)%3 == 0 {
			require.Equal(t, "interval", lotteryGuaranteeHTTPMode(t, record.Prize))
			require.Equal(t, "guarantee-hidden-balance", record.Prize.ID)
			require.Equal(t, "fulfilled", record.Status)
		} else {
			require.Empty(t, lotteryGuaranteeHTTPMode(t, record.Prize))
			require.False(t, record.Won)
		}
	}
	var records lottery.Page[lottery.DrawRecord]
	request("GET", "/records?user_id=1&page_size=20", "", nil, &records)
	require.Equal(t, int64(10), records.Total)
	marked := 0
	for _, record := range records.Items {
		require.Equal(t, int64(2), record.UserID)
		if lotteryGuaranteeHTTPMode(t, record.Prize) == "interval" {
			marked++
		}
	}
	require.Equal(t, 3, marked)
	var balance, recharged float64
	var entries, awarded int64
	require.NoError(t, db.QueryRow(`SELECT balance,total_recharged FROM users WHERE id=2`).Scan(&balance, &recharged))
	require.Equal(t, -7.0, balance)
	require.Zero(t, recharged)
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM redeem_codes WHERE used_by=2 AND type='lottery_reward'`).Scan(&entries))
	require.Equal(t, int64(3), entries)
	cfg.Enabled = false
	request("PUT", "/admin/config", "pause", cfg, &cfg)
	var replay lottery.DrawBatch
	request("POST", "/draw", "ten", map[string]int{"count": 10}, &replay)
	require.True(t, replay.Replayed)
	require.Equal(t, batch.ID, replay.ID)
	require.Equal(t, batch.Results, replay.Results)
	require.NoError(t, db.QueryRow(`SELECT balance FROM users WHERE id=2`).Scan(&balance))
	require.Equal(t, -7.0, balance)
	require.NoError(t, db.QueryRow(`SELECT awarded FROM lottery_prize_inventory WHERE prize_id='guarantee-hidden-balance'`).Scan(&awarded))
	require.Equal(t, int64(3), awarded)
}
