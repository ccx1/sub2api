//go:build integration

package repository

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestUsageSLAExclusionRoundTripAndAggregates(t *testing.T) {
	ctx := context.Background()
	client := testEntClient(t)
	user := mustCreateUser(t, client, &service.User{})
	key := mustCreateApiKey(t, client, &service.APIKey{UserID: user.ID})
	account := mustCreateAccount(t, client, &service.Account{Name: "sla-context", Platform: service.PlatformOpenAI})
	group := mustCreateGroup(t, client, &service.Group{Name: "sla-context", Platform: service.PlatformOpenAI})
	start := time.Date(2020, 11, 28, 0, 0, 0, 0, time.UTC)
	end := start.Add(time.Hour)
	t.Cleanup(func() {
		_, err := integrationDB.ExecContext(ctx, "DELETE FROM usage_logs WHERE user_id=$1", user.ID)
		require.NoError(t, err)
		_, err = integrationDB.ExecContext(ctx, "DELETE FROM ops_metrics_hourly WHERE bucket_start >= $1 AND bucket_start < $2", start, end)
		require.NoError(t, err)
		_, err = integrationDB.ExecContext(ctx, "DELETE FROM ops_error_logs WHERE group_id=$1", group.ID)
		require.NoError(t, err)
		_, _ = integrationDB.ExecContext(ctx, "DELETE FROM api_keys WHERE id=$1", key.ID)
		_, _ = integrationDB.ExecContext(ctx, "DELETE FROM accounts WHERE id=$1", account.ID)
		_, _ = integrationDB.ExecContext(ctx, "DELETE FROM groups WHERE id=$1", group.ID)
		_, _ = integrationDB.ExecContext(ctx, "DELETE FROM users WHERE id=$1", user.ID)
	})
	repo := NewUsageLogRepository(client, integrationDB).(*usageLogRepository)
	makeLog := func(tokens int, excluded bool) *service.UsageLog {
		return &service.UsageLog{UserID: user.ID, APIKeyID: key.ID, AccountID: account.ID, GroupID: &group.ID,
			RequestID: fmt.Sprintf("sla-%d-%d", user.ID, tokens), Model: "gpt-test", InputTokens: tokens,
			TotalCost: 1, ActualCost: 1, RateMultiplier: 1, SLAExcluded: excluded, CreatedAt: start.Add(10 * time.Minute)}
	}
	// 未带新字段的旧写入方继续使用 false；不回填或删除既有用量。
	legacy := makeLog(11, false)
	_, err := integrationDB.ExecContext(ctx, `INSERT INTO usage_logs
	 (user_id,api_key_id,account_id,group_id,request_id,model,input_tokens,total_cost,actual_cost,created_at)
	 VALUES($1,$2,$3,$4,$5,$6,$7,1,1,$8)`, user.ID, key.ID, account.ID, group.ID, legacy.RequestID, legacy.Model, 11, legacy.CreatedAt)
	require.NoError(t, err)
	for _, log := range []*service.UsageLog{makeLog(13, false), makeLog(17, true)} {
		inserted, err := repo.Create(ctx, log)
		require.NoError(t, err)
		require.True(t, inserted)
		stored, err := repo.GetByID(ctx, log.ID)
		require.NoError(t, err)
		require.Equal(t, log.SLAExcluded, stored.SLAExcluded)
		require.Equal(t, log.InputTokens, stored.InputTokens)
		require.Equal(t, log.ActualCost, stored.ActualCost)
	}
	best := makeLog(19, true)
	require.NoError(t, repo.CreateBestEffort(ctx, best))
	require.Eventually(t, func() bool {
		var excluded bool
		err := integrationDB.QueryRowContext(ctx, "SELECT sla_excluded FROM usage_logs WHERE request_id=$1 AND api_key_id=$2", best.RequestID, key.ID).Scan(&excluded)
		return err == nil && excluded
	}, 3*time.Second, 10*time.Millisecond)
	// 事务内同步及无结果写入路径也必须持久化标记。
	tx, err := integrationDB.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer tx.Rollback()
	syncRepo := newUsageLogRepositoryWithSQL(nil, tx)
	_, err = syncRepo.Create(ctx, makeLog(23, true))
	require.NoError(t, err)
	require.NoError(t, syncRepo.CreateBestEffort(ctx, makeLog(29, true)))
	require.NoError(t, tx.Commit())
	// 同一批上下文拒绝既有已计量用量也有请求错误，QPS 只能按请求计一次。
	_, err = integrationDB.ExecContext(ctx, `INSERT INTO ops_error_logs
	 (request_id,group_id,platform,error_phase,error_type,status_code,is_business_limited,error_owner,created_at)
	 SELECT request_id,group_id,'openai','request','invalid_request_error',400,true,'client',created_at
	 FROM usage_logs WHERE user_id=$1 AND sla_excluded`, user.ID)
	require.NoError(t, err)
	filter := &service.OpsDashboardFilter{StartTime: start, EndTime: end, Platform: service.PlatformOpenAI, GroupID: &group.ID}
	ops := NewOpsRepository(integrationDB).(*opsRepository)
	success, tokens, err := ops.queryUsageCounts(ctx, filter, start, end)
	require.NoError(t, err)
	require.EqualValues(t, 2, success)
	require.EqualValues(t, 112, tokens, "排除 SLA 不能丢弃已计量 Token")
	peakQPS, peakTPS, err := ops.queryPeakRates(ctx, filter, start, end)
	require.NoError(t, err)
	realtime, err := ops.GetRealtimeTrafficSummary(ctx, filter)
	require.NoError(t, err)
	require.Equal(t, realtime.QPS.Peak, peakQPS)
	require.Equal(t, realtime.TPS.Peak, peakTPS)
	require.Equal(t, 0.1, peakQPS, "每分钟六笔实际请求，不能把四笔超限用量重复计数")
	require.NoError(t, ops.UpsertHourlyMetrics(ctx, start, end))
	var hourlySuccess, hourlyTokens int64
	err = integrationDB.QueryRowContext(ctx, `SELECT success_count,token_consumed FROM ops_metrics_hourly
	 WHERE bucket_start=$1 AND platform=$2 AND group_id=$3`, start, service.PlatformOpenAI, group.ID).Scan(&hourlySuccess, &hourlyTokens)
	require.NoError(t, err)
	require.Equal(t, success, hourlySuccess)
	require.Equal(t, tokens, hourlyTokens)
	trend, err := ops.GetThroughputTrend(ctx, filter, 3600)
	require.NoError(t, err)
	require.Len(t, trend.Points, 1)
	require.EqualValues(t, 6, trend.Points[0].RequestCount, "总请求包含四笔输入拒绝，SLA成功仍仅两笔")
	require.EqualValues(t, 112, trend.Points[0].TokenConsumed)
	for _, mode := range []service.OpsQueryMode{service.OpsQueryModeRaw, service.OpsQueryModePreagg, service.OpsQueryModeAuto} {
		filter.QueryMode = mode
		overview, err := ops.GetDashboardOverview(ctx, filter)
		require.NoError(t, err)
		require.EqualValues(t, 2, overview.SuccessCount, mode)
		require.EqualValues(t, 112, overview.TokenConsumed, mode)
	}
}
