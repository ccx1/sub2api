package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type vm2apiQuotaAccountRepo struct {
	AccountRepository
	accounts map[int64]*Account
}

func (r *vm2apiQuotaAccountRepo) GetByID(_ context.Context, id int64) (*Account, error) {
	return r.accounts[id], nil
}

type vm2apiQuotaForbiddenToken struct{ t *testing.T }

func (s vm2apiQuotaForbiddenToken) GetAccessToken(context.Context, *Account) (string, error) {
	s.t.Fatal("VM quota operation attempted local OAuth token access")
	return "", ErrVM2APIDirectExecution
}

func vm2apiQuotaFixture(t *testing.T, platform string, action http.HandlerFunc) (*VM2APIService, *Account, *vm2apiQuotaAccountRepo) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "Bearer management-test", r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/panel/vms/slot" || r.URL.Path == "/admin/vms/slot" {
			require.Equal(t, http.MethodGet, r.Method)
			require.NoError(t, json.NewEncoder(w).Encode(map[string]any{"ok": true, "data": map[string]any{
				"vm": map[string]any{"id": "slot", "platform": platform, "owner_user_id": "tenant"}}}))
			return
		}
		action(w, r)
	}))
	t.Cleanup(server.Close)
	account := &Account{ID: 1, Platform: platform, Type: AccountTypeOAuth, Status: StatusActive,
		Extra: map[string]any{"execution_mode": "vm2api", "vm2api_connection_id": "conn"}, Credentials: map[string]any{}}
	bindings := &vm2apiMemoryRepo{account: account,
		connection: &VM2APIConnection{ID: "conn", BaseURL: server.URL, TenantUserID: "tenant", Enabled: true,
			ManagementKeyCiphertext: "cipher:management-test"},
		binding: &VM2APIAccountBinding{AccountID: 1, ConnectionID: "conn", VMID: "slot", DesiredState: "ready", ObservedState: "ready"}}
	return NewVM2APIService(bindings, vm2apiTestEncryptor{}), account,
		&vm2apiQuotaAccountRepo{accounts: map[int64]*Account{1: account}}
}

const vm2apiQuotaReplyFixture = `{"ok":true,"data":{"vm_id":"slot","plan_type":"plus","windows":[{"id":"5h","used_percent":37.5,"window_minutes":300,"reset_after_seconds":1800,"reset_at":"2026-10-13T01:30:00Z"},{"id":"7d","used_percent":100,"window_minutes":10080,"reset_after_seconds":3600,"reset_at":"2026-10-13T02:00:00Z"}],"reset_credits":{"available_count":2,"credits":[{"expires_at":"2026-11-13T00:00:00Z"}]},"fetched_at":"2026-10-13T01:00:00Z"}}`

func TestVM2APIOpenAIQuotaQueriesAndResetsThroughManagement(t *testing.T) {
	actions := []string{}
	vm, account, repo := vm2apiQuotaFixture(t, PlatformOpenAI, func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPost, r.Method)
		actions = append(actions, r.URL.Path)
		if strings.HasSuffix(r.URL.Path, "/refresh") {
			_, _ = w.Write([]byte(vm2apiQuotaReplyFixture))
		} else {
			_, _ = w.Write([]byte(`{"ok":true,"data":{"code":"ok","windows_reset":2}}`))
		}
	})
	s := &OpenAIQuotaService{accountRepo: repo, vm2apiService: vm}
	usage, err := s.QueryUsage(context.Background(), account.ID)
	require.NoError(t, err)
	require.Equal(t, 37.5, usage.RateLimit.PrimaryWindow.UsedPercent)
	require.EqualValues(t, 18000, usage.RateLimit.PrimaryWindow.LimitWindowSeconds)
	require.EqualValues(t, 1800, usage.RateLimit.PrimaryWindow.ResetAfterSeconds)
	require.EqualValues(t, 604800, usage.RateLimit.SecondaryWindow.LimitWindowSeconds)
	require.True(t, usage.RateLimit.LimitReached)
	require.False(t, usage.RateLimit.Allowed)
	require.Equal(t, 2, usage.RateLimitResetCredits.AvailableCount)
	require.EqualValues(t, 1791853200, usage.FetchedAt)
	reset, err := s.ResetCredit(context.Background(), account.ID)
	require.NoError(t, err)
	require.Equal(t, "ok", reset.Code)
	require.Equal(t, 2, reset.WindowsReset)
	_, err = s.ResetCreditTargeted(context.Background(), account.ID, "credit-id", "fixed-redeem-id")
	require.ErrorContains(t, err, "VM 托管暂不支持指定额度卡自动重置")
	require.Equal(t, []string{"/api/panel/vms/slot/openai-quota/refresh", "/api/panel/vms/slot/openai-quota/reset"}, actions)
}

func TestVM2APIOpenAIQuotaShadowQueriesParentButCannotReset(t *testing.T) {
	calls := 0
	vm, parent, repo := vm2apiQuotaFixture(t, PlatformOpenAI, func(w http.ResponseWriter, r *http.Request) {
		calls++
		require.Equal(t, "/api/panel/vms/slot/openai-quota/refresh", r.URL.Path)
		_, _ = w.Write([]byte(vm2apiQuotaReplyFixture))
	})
	shadow := &Account{ID: 2, Platform: PlatformOpenAI, Type: AccountTypeOAuth, ParentAccountID: &parent.ID}
	repo.accounts[2] = shadow
	s := &OpenAIQuotaService{accountRepo: repo, vm2apiService: vm}
	usage, err := s.QueryUsage(context.Background(), shadow.ID)
	require.NoError(t, err)
	require.Equal(t, "plus", usage.PlanType)
	_, err = s.ResetCredit(context.Background(), shadow.ID)
	require.ErrorIs(t, err, ErrSparkShadowResetNotSupported)
	require.Equal(t, 1, calls)
}

func TestVM2APIClaudeCreditsReuseRemoteIdempotency(t *testing.T) {
	keys := []string{}
	vm, account, repo := vm2apiQuotaFixture(t, PlatformAnthropic, func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPost, r.Method)
		if strings.HasSuffix(r.URL.Path, "/query") {
			_, _ = w.Write([]byte(`{"ok":true,"data":{"claude_reset_credits":{"eligible":true,"available_count":2,"credits":[],"fetched_at":"2026-10-13T01:00:00Z"}}}`))
			return
		}
		require.Equal(t, "/api/panel/vms/slot/claude-reset/redeem", r.URL.Path)
		keys = append(keys, r.Header.Get("Idempotency-Key"))
		_, _ = w.Write([]byte(`{"ok":true,"data":{"outcome":"reset","reason":"private-grant-id","cleared":["five_hour","private-window-id"],"replayed":true,"claude_reset_credits":{"eligible":true,"available_count":1,"credits":[],"fetched_at":"2026-10-13T01:00:00Z"}}}`))
	})
	s := &ClaudeResetCreditService{accounts: repo, tokens: vm2apiQuotaForbiddenToken{t}, vm2apiService: vm}
	credits, err := s.Query(context.Background(), account.ID)
	require.NoError(t, err)
	require.Equal(t, 2, credits.AvailableCount)
	for range 2 {
		outcome, err := s.Redeem(context.Background(), account.ID, " fixed-confirmation-key ")
		require.NoError(t, err)
		require.Equal(t, ClaudeResetOutcomeReset, outcome.Outcome)
		require.True(t, outcome.Replayed)
		require.Equal(t, []string{"five_hour"}, outcome.Cleared)
		require.Empty(t, outcome.Reason)
		require.Equal(t, 1, outcome.Credits.AvailableCount)
	}
	require.Equal(t, []string{"fixed-confirmation-key", "fixed-confirmation-key"}, keys)
}

func TestVM2APIQuotaFailureNeverFallsBackDirect(t *testing.T) {
	for _, platform := range []string{PlatformOpenAI, PlatformAnthropic} {
		t.Run(platform, func(t *testing.T) {
			calls := 0
			vm, account, repo := vm2apiQuotaFixture(t, platform, func(w http.ResponseWriter, r *http.Request) {
				calls++
				w.WriteHeader(http.StatusBadGateway)
				_, _ = w.Write([]byte(`{"error":"private-oauth-token"}`))
			})
			var queryErr, resetErr error
			if platform == PlatformOpenAI {
				s := &OpenAIQuotaService{accountRepo: repo, vm2apiService: vm}
				_, queryErr = s.QueryUsage(context.Background(), account.ID)
				_, resetErr = s.ResetCredit(context.Background(), account.ID)
			} else {
				s := &ClaudeResetCreditService{accounts: repo, tokens: vm2apiQuotaForbiddenToken{t}, vm2apiService: vm}
				_, queryErr = s.Query(context.Background(), account.ID)
				_, resetErr = s.Redeem(context.Background(), account.ID, "confirmation-key")
			}
			require.Error(t, queryErr)
			require.Error(t, resetErr)
			require.ErrorContains(t, queryErr, "vm2api 管理接口返回 HTTP 502")
			if platform == PlatformOpenAI {
				require.ErrorIs(t, resetErr, ErrOpenAIQuotaResetUnconfirmed)
			} else {
				require.ErrorContains(t, resetErr, "vm2api 管理接口返回 HTTP 502")
			}
			require.NotContains(t, queryErr.Error(), "private-oauth-token")
			require.NotContains(t, resetErr.Error(), "private-oauth-token")
			require.Equal(t, 2, calls)
		})
	}
}

func TestVM2APIQuotaMissingRuntimeNeverUsesLocalCredentials(t *testing.T) {
	for _, platform := range []string{PlatformOpenAI, PlatformAnthropic} {
		account := &Account{ID: 1, Platform: platform, Type: AccountTypeOAuth, Extra: map[string]any{"execution_mode": "vm2api"}}
		repo := &vm2apiQuotaAccountRepo{accounts: map[int64]*Account{1: account}}
		var err error
		if platform == PlatformOpenAI {
			_, err = (&OpenAIQuotaService{accountRepo: repo}).QueryUsage(context.Background(), 1)
		} else {
			_, err = (&ClaudeResetCreditService{accounts: repo, tokens: vm2apiQuotaForbiddenToken{t}}).Query(context.Background(), 1)
		}
		require.ErrorIs(t, err, ErrVM2APINotReady)
	}
}

func TestVM2APIQuotaRejectsMalformedWindowAndPreservesMissingWindow(t *testing.T) {
	now := time.Now()
	percent := 12.5
	window, err := vm2apiOpenAIWindow(vm2apiQuotaWindow{ID: "5h"}, now)
	require.NoError(t, err)
	require.Nil(t, window)
	_, err = vm2apiOpenAIUsage(&vm2apiOpenAIQuotaReply{})
	require.Error(t, err)
	_, err = vm2apiOpenAIWindow(vm2apiQuotaWindow{UsedPercent: &percent, ResetAt: "private-invalid-date"}, now)
	require.Error(t, err)
	require.NotContains(t, err.Error(), "private-invalid-date")
	percent = 100.1
	_, err = vm2apiOpenAIWindow(vm2apiQuotaWindow{UsedPercent: &percent}, now)
	require.Error(t, err)
}
