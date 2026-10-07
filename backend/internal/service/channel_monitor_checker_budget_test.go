//go:build unit

package service

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestMonitorPrismBudgetRequiresLinkedAccountScope(t *testing.T) {
	account := &Account{ID: 9, Platform: PlatformOpenAI, Type: AccountTypeOAuth,
		Extra: map[string]any{PrismBrowserEnabledKey: true, PrismBrowserModelsKey: []string{"gpt-6.1-sol"}}}
	for _, name := range []string{"enabled", "unlinked", "disabled", "missing", "database_error", "other_provider", "quota"} {
		t.Run(name, func(t *testing.T) {
			m := &ChannelMonitor{Provider: MonitorProviderOpenAI, AccountID: int64Ptr(9), PrimaryModel: "gpt-6.1-sol", ExtraModels: []string{"gpt-6-luna", "gpt-5"}}
			source := &stubMonitorAccountSource{accounts: map[int64]*Account{9: account}}
			svc := &ChannelMonitorService{quotaFetcher: &ChannelMonitorQuotaFetcher{accounts: source}}
			switch name {
			case "unlinked":
				m.AccountID = nil
			case "disabled":
				source.accounts = map[int64]*Account{9: {ID: 9, Platform: PlatformOpenAI, Type: AccountTypeOAuth}}
			case "missing":
				source.accounts = nil
			case "database_error":
				source.err = errors.New("unavailable")
			case "other_provider":
				m.Provider = MonitorProviderAnthropic
			case "quota":
				m.CheckMode = MonitorCheckModeQuota
			}
			models := svc.prismQueueModels(context.Background(), m)
			if name == "enabled" {
				require.Equal(t, map[string]bool{"gpt-6.1-sol": true}, models)
				require.Equal(t, 108*time.Second, monitorCheckBudget(models))
			} else {
				require.Empty(t, models)
				require.Equal(t, 63*time.Second, monitorCheckBudget(models))
			}
		})
	}
}

func TestMonitorPrismBudgetFollowsActualReplaceModel(t *testing.T) {
	account := &Account{ID: 9, Platform: PlatformOpenAI, Type: AccountTypeOAuth,
		Extra: map[string]any{PrismBrowserEnabledKey: true, PrismBrowserModelsKey: []string{"gpt-6.1-sol"}}}
	svc := &ChannelMonitorService{quotaFetcher: &ChannelMonitorQuotaFetcher{
		accounts: &stubMonitorAccountSource{accounts: map[int64]*Account{9: account}},
	}}
	for _, tc := range []struct {
		name, requested, mode string
		bodyModel             any
		want                  map[string]bool
	}{
		{"native label prism body", "gpt-5", MonitorBodyOverrideModeReplace, "gpt-6.1-sol", map[string]bool{"gpt-5": true, "gpt-6.1-sol": true}},
		{"prism label native body", "gpt-6.1-sol", MonitorBodyOverrideModeReplace, "gpt-5", map[string]bool{}},
		{"missing body model", "gpt-6.1-sol", MonitorBodyOverrideModeReplace, nil, map[string]bool{}},
		{"invalid body model", "gpt-6.1-sol", MonitorBodyOverrideModeReplace, 42, map[string]bool{}},
		{"blank body model", "gpt-6.1-sol", MonitorBodyOverrideModeReplace, "  ", map[string]bool{}},
		{"merge cannot replace model", "gpt-5", MonitorBodyOverrideModeMerge, "gpt-6.1-sol", map[string]bool{"gpt-6.1-sol": true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			monitor := &ChannelMonitor{Provider: MonitorProviderOpenAI, AccountID: int64Ptr(9), PrimaryModel: tc.requested,
				ExtraModels: []string{"gpt-6.1-sol"}, BodyOverrideMode: tc.mode, BodyOverride: map[string]any{"model": tc.bodyModel}}
			require.Equal(t, tc.want, svc.prismQueueModels(context.Background(), monitor))
		})
	}
}

// 使用真实 HTTP 等待头/正文，以毫秒级预算复现排队和取消边界。
func TestMonitorPrismBudgetCoversQueueHeadersBodyAndCancellation(t *testing.T) {
	original, originalPrism := monitorHTTPClient, monitorPrismHTTPClient
	t.Cleanup(func() { monitorHTTPClient, monitorPrismHTTPClient = original, originalPrism })
	for _, mode := range []string{"queue", "body", "header_limit", "body_limit", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if mode == "body" || mode == "body_limit" {
					w.WriteHeader(200)
					w.(http.Flusher).Flush()
				}
				delay := 65 * time.Millisecond
				if mode == "header_limit" || mode == "body_limit" {
					delay = 200 * time.Millisecond
				}
				select {
				case <-time.After(delay):
				case <-r.Context().Done():
					return
				}
				_, _ = w.Write([]byte(`{"output_text":"ok"}`))
			}))
			defer server.Close()
			monitorHTTPClient = monitorBudgetFixtureClient(server, 45*time.Millisecond, 30*time.Millisecond)
			monitorPrismHTTPClient = monitorBudgetFixtureClient(server, 120*time.Millisecond, 100*time.Millisecond)
			ctx := context.Background()
			if mode == "cancel" {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, 15*time.Millisecond)
				defer cancel()
			}
			_, _, err := postRawJSON(ctx, "http://fixture.invalid/v1/responses", []byte(`{}`), nil, true)
			if mode == "queue" || mode == "body" {
				require.NoError(t, err)
				_, _, err = postRawJSON(ctx, "http://fixture.invalid/v1/responses", []byte(`{}`), nil)
				require.Error(t, err, "ordinary probes retain their shorter budget")
			} else {
				require.Error(t, err)
			}
		})
	}
}

func monitorBudgetFixtureClient(server *httptest.Server, total, header time.Duration) *http.Client {
	client := newMonitorHTTPClient(total, header)
	client.Transport = &http.Transport{ResponseHeaderTimeout: header, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", server.Listener.Addr().String())
	}}
	return client
}

type monitorDeadlineRepo struct {
	quotaModeRepoStub
	deadline time.Time
}

func (r *monitorDeadlineRepo) InsertHistoryBatch(ctx context.Context, rows []*ChannelMonitorHistoryRow) error {
	r.deadline, _ = ctx.Deadline()
	return r.quotaModeRepoStub.InsertHistoryBatch(ctx, rows)
}

func TestMonitorRunCheckUsesPerChannelDeadline(t *testing.T) {
	original, originalPrism, originalPing := monitorHTTPClient, monitorPrismHTTPClient, monitorPingHTTPClient
	t.Cleanup(func() {
		monitorHTTPClient, monitorPrismHTTPClient, monitorPingHTTPClient = original, originalPrism, originalPing
	})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
	}))
	defer server.Close()
	monitorHTTPClient, monitorPrismHTTPClient, monitorPingHTTPClient = server.Client(), server.Client(), server.Client()
	for _, prism := range []bool{false, true} {
		repo := &monitorDeadlineRepo{quotaModeRepoStub: quotaModeRepoStub{monitor: &ChannelMonitor{
			ID: 1, Provider: MonitorProviderOpenAI, AccountID: int64Ptr(9), Endpoint: server.URL, APIKey: "OLD:fixture",
			PrimaryModel: "gpt-6.1-sol", BodyOverrideMode: MonitorBodyOverrideModeReplace,
			BodyOverride: map[string]any{"model": "gpt-6.1-sol", "messages": []any{map[string]any{"role": "user", "content": "hello"}}},
		}}}
		svc := NewChannelMonitorService(repo, &duplicateChannelMonitorEncryptor{})
		svc.SetRuntimeReader(channelMonitorRuntimeStub{rt: ChannelMonitorRuntime{Enabled: true, Mode: ChannelMonitorModeV1}})
		svc.quotaFetcher = newQuotaModeFetcher(map[int64]*Account{9: {ID: 9, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Extra: map[string]any{PrismBrowserEnabledKey: prism}}}, nil)
		started := time.Now()
		results, err := svc.RunCheck(context.Background(), 1)
		require.NoError(t, err)
		require.Len(t, results, 1)
		want := monitorCheckBudget(nil)
		if prism {
			want = monitorCheckBudget(map[string]bool{"gpt-6.1-sol": true})
		}
		require.InDelta(t, want.Seconds(), repo.deadline.Sub(started).Seconds(), 1)
	}
}
