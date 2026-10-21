//go:build unit

package service

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type batchImageExclusiveKeyRepo struct {
	APIKeyRepository
	key  *APIKey
	data *APIKeyRateLimitData
	err  error
}

func (r *batchImageExclusiveKeyRepo) GetByID(context.Context, int64) (*APIKey, error) {
	return r.key, r.err
}
func (r *batchImageExclusiveKeyRepo) GetRateLimitData(context.Context, int64) (*APIKeyRateLimitData, error) {
	if r.data == nil {
		return &APIKeyRateLimitData{}, r.err
	}
	return r.data, r.err
}
func batchImageTestExpiry() *time.Time { v := time.Now().Add(time.Hour); return &v }

func TestBatchImageExclusiveSettlementRecordsKeyCostsOnlyAndSnapshotSurvivesRetry(t *testing.T) {
	repo := newFakeBatchImageRepository()
	job := testSettlingBatchImageJob("imgbatch_exclusive_billing")
	job.BillingMode, job.ExclusiveGroupID = BatchImageBillingModeExclusive, 7
	job.ExclusiveEventID, job.ExclusiveGrantVersion, job.ExclusiveIdentity = 42, 3, "fixture"
	job.APIKeyRateLimitEnabled = true
	job.APIKeyQuotaEnabled = true
	zero := 0.0
	job.HoldAmount = &zero
	repo.jobs[job.BatchID] = job
	billing := &fakeBatchImageBillingRepo{}
	logs := &openAIRecordUsageLogRepoStub{}
	svc := &BatchImageSettlementService{Repo: repo, BillingRepo: billing, Pricing: &fakeBatchImagePricingResolver{unitPrice: .25}, UsageLogRepo: logs}
	result, err := svc.Settle(t.Context(), job.BatchID)
	require.NoError(t, err)
	require.Zero(t, result.ActualCost)
	require.Empty(t, billing.captures)
	require.Len(t, billing.commands, 1)
	cmd := billing.commands[0]
	require.Zero(t, cmd.BalanceCost)
	require.Zero(t, cmd.SubscriptionCost)
	require.Zero(t, cmd.AccountQuotaCost)
	require.Zero(t, cmd.SharedPoolOwnerID)
	require.Equal(t, .5, cmd.APIKeyQuotaCost)
	require.Equal(t, .5, cmd.APIKeyRateLimitCost)
	require.Equal(t, "exclusive", *logs.lastLog.BillingMode)
	require.Zero(t, logs.lastLog.ActualCost)
	require.Equal(t, int64(7), *logs.lastLog.GroupID)
	require.Equal(t, cmd.RequestID, logs.lastLog.RequestID)
	// 模拟已扣额度但任务状态写入丢失，重试保持相同指纹。
	job.Status = BatchImageJobStatusSettling
	_, err = svc.Settle(t.Context(), job.BatchID)
	require.NoError(t, err)
	require.Len(t, billing.seen, 1)
	require.Equal(t, cmd.RequestFingerprint, billing.commands[1].RequestFingerprint)
}

func TestBatchImageExclusiveKeyPreflightUsesCurrentDBWindows(t *testing.T) {
	groupID := int64(7)
	now := time.Now()
	key := &APIKey{ID: 22, UserID: 11, GroupID: &groupID, Status: StatusActive, Quota: 5, RateLimit5h: 1}
	repo := &batchImageExclusiveKeyRepo{key: key, data: &APIKeyRateLimitData{Usage5h: 1, Window5hStart: &now}}
	svc := &BatchImagePublicService{APIKeyRepo: repo}
	owner := BatchImageOwner{UserID: 11, APIKeyID: 22, GroupID: &groupID}
	_, err := svc.checkExclusiveKey(t.Context(), owner)
	require.ErrorIs(t, err, ErrAPIKeyRateLimit5hExceeded)
	repo.data.Usage5h = 0
	_, err = svc.checkExclusiveKey(t.Context(), owner)
	require.NoError(t, err)
	key.QuotaUsed = 5
	_, err = svc.checkExclusiveKey(t.Context(), owner)
	require.ErrorIs(t, err, ErrAPIKeyQuotaExhausted)
	key.QuotaUsed = 0
	repo.err = errors.New("db unavailable")
	_, err = svc.checkExclusiveKey(t.Context(), owner)
	require.Error(t, err)
}

func TestBatchImageExclusiveGrantRejectsRevocationExpiryAndReactivation(t *testing.T) {
	job := &BatchImageJob{UserID: 11, BillingMode: "exclusive", ExclusiveEventID: 42, ExclusiveGrantVersion: 3, ExclusiveGroupID: 7, ExclusiveIdentity: "fixture"}
	state := &ExclusiveAccountState{Selected: true, Active: true, Usable: true, OwnerActive: true, OwnerUserID: 11,
		EventID: 42, Version: 3, GroupID: 7, WithProxy: true, UpstreamIdentity: "fixture", ExpiresAt: batchImageTestExpiry()}
	job.ExclusiveWithProxy = true
	require.True(t, batchImageExclusiveGrantMatches(job, state))
	for _, mutate := range []func(*ExclusiveAccountState){
		func(s *ExclusiveAccountState) { s.Active = false },
		func(s *ExclusiveAccountState) { s.RevokedAt = &time.Time{} },
		func(s *ExclusiveAccountState) { s.EventID++ },
		func(s *ExclusiveAccountState) { s.Version++ },
		func(s *ExclusiveAccountState) { s.OwnerUserID++ },
		func(s *ExclusiveAccountState) { s.WithProxy = false },
		func(s *ExclusiveAccountState) { past := time.Now().Add(-time.Second); s.ExpiresAt = &past },
	} {
		changed := *state
		mutate(&changed)
		require.False(t, batchImageExclusiveGrantMatches(job, &changed))
	}
}

func TestBatchImageExclusiveProxyTransportUsesSelectedProxyAndKeepsRecovery(t *testing.T) {
	calls := 0
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++; w.WriteHeader(http.StatusNoContent) }))
	defer proxy.Close()
	u, err := url.Parse(proxy.URL)
	require.NoError(t, err)
	port, err := strconv.Atoi(u.Port())
	require.NoError(t, err)
	pid, aid := int64(5), int64(303)
	a := testBatchImageAccount(aid, AccountTypeAPIKey)
	a.ProxyID, a.Proxy = &pid, &Proxy{ID: pid, Status: StatusActive, Protocol: "http", Host: u.Hostname(), Port: port}
	state := &ExclusiveAccountState{OwnerUserID: 11, UpstreamIdentity: "fixture", ProxyAllowed: true}
	repo := &publicBatchImageAccountRepo{accounts: []Account{a}, states: map[int64]*ExclusiveAccountState{aid: state}}
	job := &BatchImageJob{UserID: 11, AccountID: &aid, BillingMode: "exclusive", ExclusiveEventID: 42, ExclusiveGroupID: 7,
		ExclusiveGrantVersion: 3, ExclusiveIdentity: "fixture", Provider: "gemini_api", ProviderJobName: batchImageStringPtr("providers/gemini_api/job")}
	ctx, selected, err := batchImagePrepareOutbound(t.Context(), job, &a, repo)
	require.NoError(t, err, "到期后的已提交任务仍可收尾")
	require.NotSame(t, &a, selected)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://batch-provider.invalid/results", nil)
	require.NoError(t, err)
	res, err := batchImageHTTPDo(http.DefaultClient, req)
	require.NoError(t, err)
	res.Body.Close()
	require.Equal(t, 1, calls)
	state.UpstreamIdentity = "different-owner-identity"
	_, _, err = batchImagePrepareOutbound(t.Context(), job, &a, repo)
	require.ErrorIs(t, err, ErrBatchImageExclusiveAuthorization)
}

func (*publicBatchImageAccountRepo) BatchImageExclusiveRecoveryAllowed(context.Context, *BatchImageJob) (bool, error) {
	return true, nil
}
