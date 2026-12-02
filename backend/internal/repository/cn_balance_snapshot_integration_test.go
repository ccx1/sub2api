//go:build integration

package repository

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

type cnPGGuard interface {
	CNBalanceObservationTime(context.Context) (time.Time, error)
	UpdateCNBalanceSnapshot(context.Context, *service.Account, time.Time, map[string]any) (bool, error)
}

type cnPGBarrier struct {
	service.AccountRepository
	cnPGGuard
	entered chan time.Time
	release chan struct{}
}

func (r *cnPGBarrier) UpdateCNBalanceSnapshot(ctx context.Context, a *service.Account, at time.Time, updates map[string]any) (bool, error) {
	select {
	case r.entered <- at:
	case <-ctx.Done():
		return false, ctx.Err()
	}
	select {
	case <-r.release:
	case <-ctx.Done():
		return false, ctx.Err()
	}
	return r.cnPGGuard.UpdateCNBalanceSnapshot(ctx, a, at, updates)
}

type cnPGHTTP struct {
	status int
	amount float64
}

func (u cnPGHTTP) Do(r *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	body := fmt.Sprintf(`{"is_available":true,"balance_infos":[{"currency":"CNY","total_balance":"%g"}]}`, u.amount)
	if r.URL.Hostname() == "api.moonshot.cn" {
		body = fmt.Sprintf(`{"code":0,"data":{"available_balance":%g}}`, u.amount)
	}
	return &http.Response{StatusCode: u.status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func (u cnPGHTTP) DoWithTLS(r *http.Request, p string, id int64, n int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	return u.Do(r, p, id, n)
}

func TestCNBalancePostgresCrossReplicaOrdering(t *testing.T) {
	for _, tc := range []struct {
		name        string
		status      int
		old, latest float64
		rotate      bool
	}{
		{"new failure rejects old success", 503, 100, 0, false},
		{"new success rejects old low", 200, 0, 100, false},
		{"new low rejects old success", 200, 100, 0, false},
		{"new credential rejects old identity", 200, 100, 2, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			client := testEntClient(t)
			a := mustCreateAccount(t, client, &service.Account{Name: "CN ordering fixture", Platform: service.PlatformDeepseek, Type: service.AccountTypeAPIKey, Credentials: map[string]any{"api_key": "old-fixture", "account_mode": "payg", "base_url": service.DefaultDeepseekBaseURL}, Extra: map[string]any{"unrelated": "preserved"}})
			repoA := NewAccountRepository(client, integrationDB, nil)
			repoB := NewAccountRepository(client, integrationDB, nil)
			barrier := &cnPGBarrier{AccountRepository: repoA, cnPGGuard: repoA.(cnPGGuard), entered: make(chan time.Time, 1), release: make(chan struct{})}
			defer close(barrier.release)
			type outcome struct {
				value *service.CNProviderBalanceResult
				err   error
			}
			done := make(chan outcome, 1)
			go func() {
				v, e := service.NewCNProviderBalanceService(barrier, nil, cnPGHTTP{200, tc.old}, nil).QueryBalance(ctx, a.ID)
				done <- outcome{v, e}
			}()
			var older time.Time
			select {
			case older = <-barrier.entered:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			if tc.rotate {
				_, err := integrationDB.ExecContext(ctx, `UPDATE accounts SET credentials=jsonb_set(credentials,'{api_key}','"new-fixture"') WHERE id=$1`, a.ID)
				require.NoError(t, err)
			}
			latest, err := service.NewCNProviderBalanceService(repoB, nil, cnPGHTTP{tc.status, tc.latest}, nil).QueryBalance(ctx, a.ID)
			require.NoError(t, err)
			require.Equal(t, tc.status == 200, latest.Success)
			before, err := repoB.GetByID(ctx, a.ID)
			require.NoError(t, err)
			observation := before.Extra["deepseek_balance_observation"].(map[string]any)
			newer, err := time.Parse(time.RFC3339Nano, observation["observed_at"].(string))
			require.NoError(t, err)
			require.True(t, newer.After(older))
			if tc.rotate {
				applied, err := repoA.(cnPGGuard).UpdateCNBalanceSnapshot(ctx, a, newer.Add(time.Hour), map[string]any{"deepseek_balance": 999.0})
				require.NoError(t, err)
				require.False(t, applied)
			}
			barrier.release <- struct{}{}
			select {
			case got := <-done:
				require.NoError(t, got.err)
				require.False(t, got.value.Persisted)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			after, err := repoB.GetByID(ctx, a.ID)
			require.NoError(t, err)
			require.Equal(t, before.Extra, after.Extra)
			require.Equal(t, "preserved", after.Extra["unrelated"])
			if tc.status == 503 {
				require.Equal(t, "failed", observation["status"])
			} else {
				require.Equal(t, tc.latest, after.Extra["deepseek_balance"])
			}
		})
	}
}

func TestCNBalancePostgresOrdinaryEditPreservesLatestObservation(t *testing.T) {
	for _, platform := range []string{service.PlatformDeepseek, service.PlatformKimi} {
		for _, change := range []string{"failure", "absence", "credential"} {
			t.Run(platform+"/"+change, func(t *testing.T) {
				ctx := context.Background()
				base := service.DefaultDeepseekBaseURL
				if platform == service.PlatformKimi {
					base = service.DefaultKimiPayGBaseURL
				}
				client := testEntClient(t)
				a := mustCreateAccount(t, client, &service.Account{Name: "CN edit fixture", Platform: platform, Type: service.AccountTypeAPIKey, Credentials: map[string]any{"api_key": "fixture-old", "account_mode": "payg", "base_url": base}, Extra: map[string]any{"operator": "old"}})
				repo := NewAccountRepository(client, integrationDB, nil)
				result, err := service.NewCNProviderBalanceService(repo, nil, cnPGHTTP{200, 100}, nil).QueryBalance(ctx, a.ID)
				require.NoError(t, err)
				require.True(t, result.Persisted)
				stale, err := repo.GetByID(ctx, a.ID)
				require.NoError(t, err)
				key := platform + "_balance_observation"
				if change == "failure" {
					_, err = service.NewCNProviderBalanceService(repo, nil, cnPGHTTP{503, 0}, nil).QueryBalance(ctx, a.ID)
					require.NoError(t, err)
				} else if change == "absence" {
					_, err = integrationDB.ExecContext(ctx, `UPDATE accounts SET extra=extra-$1 WHERE id=$2`, key, a.ID)
					require.NoError(t, err)
				} else {
					stale.Credentials["api_key"] = "fixture-new"
				}
				before, err := repo.GetByID(ctx, a.ID)
				require.NoError(t, err)
				stale.Name, stale.Extra["operator"] = "renamed", "edited"
				require.NoError(t, repo.Update(ctx, stale))
				after, err := repo.GetByID(ctx, a.ID)
				require.NoError(t, err)
				require.Equal(t, before.Extra[key], after.Extra[key])
				require.Equal(t, "edited", after.Extra["operator"])
				require.Equal(t, "renamed", after.Name)
				if change == "absence" {
					require.NotContains(t, after.Extra, key)
				}
			})
		}
	}
}
