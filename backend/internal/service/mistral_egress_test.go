//go:build unit

package service

import (
	"context"
	"net/http"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/stretchr/testify/require"
)

type mistralProxyRepo struct {
	*cnBalanceProbeRepo
	proxy      *Proxy
	selections int
	updates    int
}

func (r *mistralProxyRepo) SelectRandomActiveProxy(context.Context) (*Proxy, error) {
	r.selections++
	return r.proxy, nil
}

func (r *mistralProxyRepo) Update(_ context.Context, account *Account) error {
	r.updates++
	r.account = account
	return nil
}

type mistralTLSUpstream struct {
	*commandCodeAlphaUpstream
	proxies  []string
	profiles []*tlsfingerprint.Profile
	bypasses []bool
}

func (u *mistralTLSUpstream) DoWithTLS(req *http.Request, proxy string, id int64, concurrency int, profile *tlsfingerprint.Profile) (*http.Response, error) {
	u.proxies = append(u.proxies, proxy)
	u.profiles = append(u.profiles, profile)
	u.bypasses = append(u.bypasses, RegionalEgressBypassFromContext(req.Context()))
	return u.commandCodeAlphaUpstream.Do(req, proxy, id, concurrency)
}

func TestMistralBudgetProbeSharesResolvedProxyAndTLS(t *testing.T) {
	account := mistralUsageTestAccount(777, "mstrl_fixture")
	account.Extra = map[string]any{ProxyModeExtraKey: ProxyModeRandom, RandomProxyEmptyPoolPolicyExtraKey: RandomProxyEmptyPoolPolicyReject,
		"enable_tls_fingerprint": true, "tls_fingerprint_builtin": "nodejs22"}
	proxy := &Proxy{ID: 7, Host: "127.0.0.1", Port: 19007, Protocol: "http", Status: StatusActive}
	repo := &mistralProxyRepo{cnBalanceProbeRepo: &cnBalanceProbeRepo{account: account}, proxy: proxy}
	upstream := &mistralTLSUpstream{commandCodeAlphaUpstream: newMistralBillingUpstream(mistralTestBudgetBody, mistralTestSubscriptionBody)}
	svc := NewCNProviderQuotaService(repo, nil, upstream, &config.Config{})
	svc.SetTLSFingerprintProfileService(&TLSFingerprintProfileService{})
	result, err := svc.QueryUsage(context.Background(), account.ID)
	require.NoError(t, err)
	require.True(t, result.Success)
	require.Equal(t, 1, repo.selections)
	require.Len(t, upstream.proxies, 2)
	require.Equal(t, []string{proxy.URL(), proxy.URL()}, upstream.proxies)
	require.Same(t, upstream.profiles[0], upstream.profiles[1])
	require.False(t, account.IsTLSFingerprintCapable(), "不能为Mistral API Key扩大OAuth专属TLS指纹资格")
	require.Nil(t, upstream.profiles[0])
	require.Nil(t, account.ProxyID, "运行时代理关联不能回写为固定proxy_id")
	for _, req := range upstream.requests {
		require.Equal(t, "api.mistral.ai", req.URL.Host)
		require.Equal(t, "Bearer mstrl_fixture", req.Header.Get("Authorization"))
	}
}

func TestMistralBudgetProbeEmptyPoolPolicies(t *testing.T) {
	for _, policy := range []string{RandomProxyEmptyPoolPolicyReject, RandomProxyEmptyPoolPolicyDisable, RandomProxyEmptyPoolPolicyDirect} {
		t.Run(policy, func(t *testing.T) {
			account := mistralUsageTestAccount(778, "mstrl_fixture")
			account.Extra = map[string]any{ProxyModeExtraKey: ProxyModeRandom, RandomProxyEmptyPoolPolicyExtraKey: policy}
			repo := &mistralProxyRepo{cnBalanceProbeRepo: &cnBalanceProbeRepo{account: account}}
			upstream := &mistralTLSUpstream{commandCodeAlphaUpstream: newMistralBillingUpstream(mistralTestBudgetBody, mistralTestSubscriptionBody)}
			_, err := NewCNProviderBalanceService(repo, nil, upstream, &config.Config{}).QueryBalance(context.Background(), account.ID)
			if policy == RandomProxyEmptyPoolPolicyDirect {
				require.NoError(t, err)
				require.NotEmpty(t, upstream.requests)
				require.True(t, upstream.bypasses[0])
			} else {
				require.ErrorIs(t, err, ErrRandomProxyUnavailable)
				require.Empty(t, upstream.requests)
			}
			if policy == RandomProxyEmptyPoolPolicyDisable {
				require.Equal(t, 1, repo.updates)
				require.False(t, repo.account.Schedulable)
			} else {
				require.Zero(t, repo.updates)
			}
		})
	}
}
