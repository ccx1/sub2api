//go:build unit

package repository

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	_ "github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func upstreamSelectedFixtureDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("SUB2API_SELECTED_FIXTURE_DSN")
	if dsn == "" {
		t.Skip("set SUB2API_SELECTED_FIXTURE_DSN to the isolated local upstream fixture")
	}
	u, err := url.Parse(dsn)
	require.NoError(t, err)
	isolatedTaskFixture := u.Host == "127.0.0.1:55441" && u.User.Username() == "postgres" && u.Path == "/acceptance_upstream_selected"
	if !isolatedTaskFixture {
		require.Equal(t, "127.0.0.1:55449", u.Host)
		require.Equal(t, "upstream_test", u.User.Username())
	}
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, db.Ping())
	return db
}

func TestSelectedUpstreamClientRejectionPostgres(t *testing.T) {
	db := upstreamSelectedFixtureDB(t)
	ctx := context.Background()
	_, err := db.ExecContext(ctx, `CREATE TEMP TABLE groups(id bigint,platform text);
 CREATE TEMP TABLE accounts(id bigint,platform text);
 CREATE TEMP TABLE ops_error_logs(id bigserial,request_id text,created_at timestamptz,
 platform text DEFAULT 'openai',group_id bigint,account_id bigint,user_id bigint DEFAULT 1,
 requested_model text,model text DEFAULT 'fixture',status_code int DEFAULT 403,
 is_business_limited boolean DEFAULT TRUE,is_count_tokens boolean DEFAULT FALSE,
 error_owner text,error_phase text,error_type text DEFAULT 'api_error',error_source text,
 error_message text,upstream_status_code int,upstream_errors jsonb,
 upstream_error_message text,upstream_error_detail text,error_body text);
 CREATE TEMP TABLE channel_monitor_v2_metrics_1m(bucket_start timestamptz,platform text,group_id bigint,model text,
 error_requests bigint,upstream_affected_requests bigint,upstream_attempt_count bigint,computed_at timestamptz,
 PRIMARY KEY(bucket_start,platform,group_id,model));
 CREATE TEMP TABLE channel_monitor_v2_user_metrics_1m(bucket_start timestamptz,platform text,group_id bigint,model text,
 user_id bigint,error_requests bigint,computed_at timestamptz,PRIMARY KEY(bucket_start,platform,group_id,model,user_id));
 CREATE TEMP TABLE channel_monitor_v2_error_metrics_1m(bucket_start timestamptz,platform text,group_id bigint,model text,
 error_category text,taxonomy_version int,error_requests bigint,PRIMARY KEY(bucket_start,platform,group_id,model,error_category,taxonomy_version));`)
	require.NoError(t, err)
	start := time.Now().UTC().Truncate(time.Hour).Add(-time.Hour)
	cases := []struct {
		id, owner, phase, kind, source, events string
		upstream                               *int
		excluded                               bool
	}{
		{"local", "client", "request", "billing_error", "client_request", `[]`, nil, true},
		{"legacy", "platform", "routing", "model_not_found", "gateway", `null`, nil, true},
		{"provider", "provider", "upstream", "api_error", "upstream_http", `[]`, nil, false},
		{"capacity", "platform", "routing", "rate_limit_error", "gateway", `[]`, nil, false},
		{"null-phase", "platform", "", "model_not_found", "gateway", `[]`, nil, false},
		{"events", "client", "request", "billing_error", "client_request", `[{}]`, nil, false},
		{"unknown-json", "client", "request", "billing_error", "client_request", `{"status":502}`, nil, false},
		{"status", "client", "request", "billing_error", "client_request", `[]`, selectedInt(403), false},
		{"source", "client", "request", "billing_error", "upstream_http", `[]`, nil, false},
		{"dedup", "provider", "upstream", "api_error", "upstream_http", `[]`, nil, false},
		{"dedup", "client", "request", "billing_error", "client_request", `[]`, nil, true},
	}
	for i, tc := range cases {
		_, err = db.ExecContext(ctx, `INSERT INTO ops_error_logs(request_id,created_at,error_owner,error_phase,error_type,error_source,upstream_errors,upstream_status_code)
 VALUES($1,$2,$3,NULLIF($4,''),$5,$6,$7::jsonb,$8)`, tc.id, start.Add(time.Duration(i+1)*time.Minute), tc.owner, tc.phase, tc.kind, tc.source, tc.events, tc.upstream)
		require.NoError(t, err)
		var excluded bool
		require.NoError(t, db.QueryRowContext(ctx, "SELECT "+channelMonitorClientRejectionSQL+" FROM ops_error_logs current_error ORDER BY id DESC LIMIT 1").Scan(&excluded))
		require.Equal(t, tc.excluded, excluded, tc.id)
	}
	_, err = db.ExecContext(ctx, channelMonitorV2ErrorAggregationSQL, start, start.Add(time.Hour))
	require.NoError(t, err)
	for _, table := range []string{"channel_monitor_v2_metrics_1m", "channel_monitor_v2_user_metrics_1m", "channel_monitor_v2_error_metrics_1m"} {
		var count int
		require.NoError(t, db.QueryRowContext(ctx, "SELECT SUM(error_requests) FROM "+table).Scan(&count))
		require.Equal(t, 7, count, table)
	}
	repo := &channelMonitorV2Repository{db: db}
	details, err := repo.loadErrorDetails(ctx, service.ChannelMonitorV2Filter{Start: start, End: start.Add(time.Hour)}, service.ChannelMonitorV2Config{Platforms: []service.ChannelMonitorV2PlatformConfig{{Platform: "openai", Enabled: true}}})
	require.NoError(t, err)
	var count int64
	for _, group := range details {
		for _, item := range group {
			count += item.Count
		}
	}
	require.EqualValues(t, 7, count)
	require.NoError(t, db.QueryRowContext(ctx, "SELECT COUNT(*) FROM ops_error_logs").Scan(&count))
	require.EqualValues(t, len(cases), count, "audit rows remain intact")
}

func selectedInt(n int) *int { return &n }
