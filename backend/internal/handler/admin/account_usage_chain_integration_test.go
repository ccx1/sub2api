//go:build integration

package admin

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/Wei-Shaw/sub2api/ent"
	_ "github.com/Wei-Shaw/sub2api/ent/runtime"
	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func accountChainPG(t *testing.T) (*ent.Client, *sql.DB) {
	t.Helper()
	dsn := os.Getenv("SUB2API_OFFICIAL_TEST_DSN")
	if dsn == "" {
		t.Skip("dedicated PostgreSQL fixture database is not configured")
	}
	u, err := url.Parse(dsn)
	require.NoError(t, err)
	require.Equal(t, "127.0.0.1", u.Hostname())
	require.Equal(t, "55452", u.Port())
	require.Equal(t, "/sub2api_official_20261202", u.Path)
	require.NoError(t, timezone.Init("UTC"))
	query := u.Query()
	query.Set("TimeZone", "UTC")
	u.RawQuery = query.Encode()
	db, err := sql.Open("postgres", u.String())
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, repository.ApplyMigrations(t.Context(), db))
	client := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	t.Cleanup(func() { _ = client.Close() })
	return client, db
}

func accountUsageChainRouter(db *sql.DB) *gin.Engine {
	svc := service.NewAccountUsageService(nil, repository.NewUsageLogRepository(nil, db), nil, nil, nil, nil, nil, nil, service.NewUsageCache(), nil, nil)
	h := NewAccountHandler(nil, nil, nil, nil, nil, nil, nil, svc, nil, nil, nil, nil, nil, nil)
	r := gin.New()
	r.GET("/accounts/:id/today-stats", h.GetTodayStats)
	r.POST("/accounts/today-stats/batch", h.GetBatchTodayStats)
	r.GET("/accounts/:id/stats", h.GetStats)
	return r
}

func accountUsageChainCall(r *gin.Engine, method, path, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, request)
	return w
}

func TestRanxiA2AccountUsageCanonicalPGToAdminHTTP(t *testing.T) {
	client, db := accountChainPG(t)
	ctx := t.Context()
	var ids []int64
	for i := 0; i < 3; i++ {
		a, err := client.Account.Create().SetName("usage-chain-" + uuid.NewString()).SetPlatform("openai").SetType("apikey").Save(ctx)
		require.NoError(t, err)
		ids = append(ids, a.ID)
	}
	user, err := client.User.Create().SetEmail(uuid.NewString() + "@example.test").SetPasswordHash("fixture").Save(ctx)
	require.NoError(t, err)
	key, err := client.APIKey.Create().SetUserID(user.ID).SetKey(uuid.NewString()).SetName("fixture").Save(ctx)
	require.NoError(t, err)
	today := timezone.Today()
	start := today.AddDate(0, 0, -29)
	for i, at := range []time.Time{today, today.Add(-time.Second), start, start.Add(-time.Second), today.AddDate(0, 0, 1)} {
		n := 1 << i
		_, err := db.ExecContext(ctx, `INSERT INTO usage_logs(user_id,api_key_id,account_id,request_id,model,input_tokens,total_cost,actual_cost,account_stats_cost,account_rate_multiplier,created_at) VALUES($1,$2,$3,$4,'fixture-model',$5,$6,$7,$8,0.5,$9)`, user.ID, key.ID, ids[0], uuid.NewString(), 100*n, 5*n, 3*n, 4*n, at)
		require.NoError(t, err)
	}
	_, err = db.ExecContext(ctx, `INSERT INTO usage_logs(user_id,api_key_id,account_id,request_id,model,input_tokens,total_cost,actual_cost,created_at) VALUES($1,$2,$3,$4,'fixture-model',99999,99,99,$5)`, user.ID, key.ID, ids[2], uuid.NewString(), today)
	require.NoError(t, err)
	r := accountUsageChainRouter(db)
	path := fmt.Sprintf("/accounts/%d/today-stats", ids[0])
	var ready struct{ Data service.WindowStats }
	w := accountUsageChainCall(r, http.MethodGet, path, "")
	require.Equal(t, 200, w.Code, w.Body.String())
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &ready))
	require.Equal(t, "loading", ready.Data.LifetimeStatus)
	require.Eventually(t, func() bool {
		w := accountUsageChainCall(r, http.MethodGet, path, "")
		return w.Code == 200 && json.Unmarshal(w.Body.Bytes(), &ready) == nil && ready.Data.LifetimeStatus == "ready"
	}, 5*time.Second, 20*time.Millisecond)
	require.Equal(t, int64(100), ready.Data.Tokens)
	require.Equal(t, 2.0, ready.Data.Cost)
	require.Equal(t, 5.0, ready.Data.StandardCost)
	require.Equal(t, 3.0, ready.Data.UserCost)
	require.Equal(t, int64(1500), *ready.Data.LifetimeTokens)
	require.Equal(t, 30.0, *ready.Data.LifetimeCost)
	body := fmt.Sprintf(`{"account_ids":[%d,%d,%d]}`, ids[0], ids[1], ids[0])
	for _, cache := range []string{"miss", "hit"} {
		w = accountUsageChainCall(r, http.MethodPost, "/accounts/today-stats/batch", body)
		require.Equal(t, 200, w.Code, w.Body.String())
		require.Equal(t, cache, w.Header().Get("X-Snapshot-Cache"))
		var batch struct {
			Data struct{ Stats map[int64]service.WindowStats }
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &batch))
		require.Len(t, batch.Data.Stats, 2)
		require.Equal(t, int64(100), batch.Data.Stats[ids[0]].Tokens)
		require.Zero(t, batch.Data.Stats[ids[1]].Tokens)
	}
	w = accountUsageChainCall(r, http.MethodGet, fmt.Sprintf("/accounts/%d/stats?days=30", ids[0]), "")
	require.Equal(t, 200, w.Code, w.Body.String())
	var modal struct {
		Data usagestats.AccountUsageStatsResponse
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &modal))
	require.Equal(t, int64(3), modal.Data.Summary.TotalRequests)
	require.Equal(t, int64(700), modal.Data.Summary.TotalTokens)
	require.Equal(t, 14.0, modal.Data.Summary.TotalCost)
	require.Equal(t, 35.0, modal.Data.Summary.TotalStandardCost)
	require.Equal(t, 21.0, modal.Data.Summary.TotalUserCost)
	require.Len(t, modal.Data.History, 3)
	require.Equal(t, start.Format("2006-01-02"), modal.Data.History[0].Date)
	require.Equal(t, ready.Data.Cost, modal.Data.Summary.Today.Cost)
}

func TestRanxiA2AccountUsageReadFailureIsNotZero(t *testing.T) {
	db, err := sql.Open("postgres", "")
	require.NoError(t, err)
	require.NoError(t, db.Close())
	r := accountUsageChainRouter(db)
	for _, path := range []string{"/accounts/11001100/today-stats", "/accounts/11001100/stats?days=30"} {
		w := accountUsageChainCall(r, http.MethodGet, path, "")
		require.Equal(t, 500, w.Code, w.Body.String())
		require.NotContains(t, w.Body.String(), `"total_requests":0`)
		require.NotContains(t, w.Body.String(), `"tokens":0`)
	}
}
