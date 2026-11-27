package service

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/stretchr/testify/require"
)

type probeContractHTTP struct {
	client *http.Client
	host   string
}

func (u probeContractHTTP) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	if req.URL.Host != u.host {
		return nil, fmt.Errorf("unmodeled upstream host")
	}
	return u.client.Do(req)
}
func (u probeContractHTTP) DoWithTLS(req *http.Request, proxy string, id int64, concurrency int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	return u.Do(req, proxy, id, concurrency)
}

func TestUpstreamBillingProbeTwoStageHTTPContract(t *testing.T) {
	for _, tc := range []struct {
		name        string
		rateStatus  int
		rateBody    string
		wantBalance bool
	}{
		{"current relay", http.StatusOK, `{"object":"sub2api.key_billing","schema_version":1,"billing_scope":"token","group_rate_multiplier":0.8,"resolved_rate_multiplier":0.8,"effective_rate_multiplier":0.8,"peak_rate_enabled":false,"observed_at":"2026-07-13T01:00:00Z"}`, true},
		{"legacy relay balance only", http.StatusNotFound, `{}`, true},
		{"rejected key", http.StatusUnauthorized, `{}`, false},
		{"upstream backoff", http.StatusTooManyRequests, `{}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			paths := []string{}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				require.Equal(t, http.MethodGet, req.Method)
				require.Equal(t, "Bearer synthetic-probe-key", req.Header.Get("Authorization"))
				require.Equal(t, "application/json", req.Header.Get("Accept"))
				body, err := io.ReadAll(req.Body)
				require.NoError(t, err)
				require.Empty(t, body)
				mu.Lock()
				paths = append(paths, req.URL.Path)
				mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				switch req.URL.Path {
				case "/v1/sub2api/billing":
					require.Empty(t, req.URL.RawQuery)
					w.WriteHeader(tc.rateStatus)
					_, _ = io.WriteString(w, tc.rateBody)
				case "/v1/usage":
					require.Equal(t, "1", req.URL.Query().Get("days"))
					require.Equal(t, "2026-07-13", req.URL.Query().Get("start_date"))
					require.Equal(t, "2026-07-13", req.URL.Query().Get("end_date"))
					_, _ = io.WriteString(w, `{"mode":"unrestricted","isValid":true,"status":"active","remaining":12.5,"balance":12.5,"unit":"USD","unknown_secret":"never-persist"}`)
				default:
					t.Errorf("unmodeled probe endpoint: %s", req.URL.Path)
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer server.Close()
			account := &Account{ID: 1701, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Concurrency: 1,
				Credentials: map[string]any{"api_key": "synthetic-probe-key", "base_url": server.URL + "/v1"}}
			repo := &upstreamBillingProbeAccountRepo{accounts: map[int64]*Account{account.ID: account}}
			svc := newUpstreamBillingProbeTestService(repo, probeContractHTTP{client: server.Client(), host: strings.TrimPrefix(server.URL, "http://")}, &upstreamBillingProbeSettingRepo{})
			svc.now = func() time.Time { return time.Date(2026, 7, 13, 2, 0, 0, 0, time.UTC) }
			snapshot, err := svc.ProbeAccount(context.Background(), account.ID)
			require.NoError(t, err)
			if tc.rateStatus == http.StatusOK {
				require.Equal(t, UpstreamBillingProbeStatusOK, snapshot.Status)
			}
			mu.Lock()
			defer mu.Unlock()
			if tc.wantBalance {
				require.Equal(t, []string{"/v1/sub2api/billing", "/v1/usage"}, paths)
				require.NotNil(t, snapshot.Balance)
				require.Equal(t, UpstreamBillingProbeStatusOK, snapshot.Balance.Status)
				require.Equal(t, 12.5, snapshot.Balance.Data["wallet_balance"])
				require.Equal(t, 12.5, snapshot.Balance.Data["remaining"])
				require.NotContains(t, snapshot.Balance.Data, "unknown_secret")
			} else {
				require.Equal(t, []string{"/v1/sub2api/billing"}, paths)
				require.Nil(t, snapshot.Balance)
			}
		})
	}
}
