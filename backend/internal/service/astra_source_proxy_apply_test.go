package service

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type astraSourceProxyApplyStub struct {
	*randomProxySelectorStub
	validationErr error
	validatedID   int64
}

func (s *astraSourceProxyApplyStub) SelectAstraSourceProxy(context.Context, AstraSourceProxyRequest) (*AstraSourceProxyLease, error) {
	return nil, errors.New("source lease must already be selected")
}
func (s *astraSourceProxyApplyStub) ValidateAstraSourceProxy(_ context.Context, _ *AstraSourceProxyLease, id int64) error {
	s.validatedID = id
	return s.validationErr
}

func TestAstraSourceProxyLeaseSkipsRandomReselection(t *testing.T) {
	account := randomProxyAccount(RandomProxyEmptyPoolPolicyReject)
	lease := AstraSourceProxyLease{SourceAccountID: account.ID, Proxy: &Proxy{ID: 7, Protocol: "http", Host: "leased.invalid", Port: 8080, Status: StatusActive}}
	selector := &astraSourceProxyApplyStub{randomProxySelectorStub: &randomProxySelectorStub{}}
	ctx := WithAstraSourceProxy(WithAstraSourceAcquisition(t.Context()), lease)
	resolved, err := resolveAstraSourceTestProxy(ctx, account, selector)
	require.NoError(t, err)
	require.Equal(t, account.ID, selector.validatedID)
	require.Zero(t, selector.calls)
	require.NotSame(t, account, resolved)
	require.NotSame(t, lease.Proxy, resolved.Proxy)
	require.Equal(t, lease.URL(), resolveAccountProxyURL(resolved))
	require.Nil(t, account.Proxy, "source repository snapshot must not gain a fixed proxy")
}

func TestAstraSourceProxyLeaseRejectsWrongSourceAndPolicyChange(t *testing.T) {
	account := randomProxyAccount(RandomProxyEmptyPoolPolicyReject)
	selector := &astraSourceProxyApplyStub{randomProxySelectorStub: &randomProxySelectorStub{}}
	lease := AstraSourceProxyLease{SourceAccountID: account.ID + 1}
	_, err := resolveAstraSourceTestProxy(WithAstraSourceProxy(WithAstraSourceAcquisition(t.Context()), lease), account, selector)
	require.ErrorIs(t, err, ErrAstraProxyLeaseChanged)
	require.Zero(t, selector.validatedID)
	lease.SourceAccountID = account.ID
	selector.validationErr = ErrAstraProxyLeaseChanged
	_, err = resolveAstraSourceTestProxy(WithAstraSourceProxy(WithAstraSourceAcquisition(t.Context()), lease), account, selector)
	require.ErrorIs(t, err, ErrAstraProxyLeaseChanged)
	require.Zero(t, selector.calls)
}

func TestAstraSourceProxyDirectLeaseKeepsExplicitBypass(t *testing.T) {
	account := randomProxyAccount(RandomProxyEmptyPoolPolicyDirect)
	account.Proxy = &Proxy{ID: 99}
	account.ProxyID = &account.Proxy.ID
	lease := AstraSourceProxyLease{SourceAccountID: account.ID}
	selector := &astraSourceProxyApplyStub{randomProxySelectorStub: &randomProxySelectorStub{}}
	resolved, err := resolveAstraSourceTestProxy(WithAstraSourceProxy(WithAstraSourceAcquisition(t.Context()), lease), account, selector)
	require.NoError(t, err)
	require.Empty(t, resolveAccountProxyURL(resolved))
	require.True(t, RegionalEgressBypassFromContext(WithRegionalEgressBypassForAccount(t.Context(), resolved)))
	require.NotNil(t, account.Proxy)
}

func TestAstraSourceProxyDoesNotChangeOrdinaryAccountTests(t *testing.T) {
	account := randomProxyAccount(RandomProxyEmptyPoolPolicyReject)
	selector := &astraSourceProxyApplyStub{randomProxySelectorStub: &randomProxySelectorStub{proxy: &Proxy{ID: 8, Status: StatusActive}}}
	ctx := WithAstraSourceProxy(t.Context(), AstraSourceProxyLease{SourceAccountID: account.ID})
	resolved, err := resolveAstraSourceTestProxy(ctx, account, selector)
	require.NoError(t, err)
	require.Same(t, account, resolved)
	require.Equal(t, 1, selector.calls)
	require.Zero(t, selector.validatedID)
	require.Equal(t, int64(8), *account.ProxyID)
}

func TestAstraTargetPinnedExitSkipsTargetEmptyPool(t *testing.T) {
	for _, pinned := range []bool{false, true} {
		account := randomProxyAccount(RandomProxyEmptyPoolPolicyReject)
		cfg := &config.Config{}
		cfg.Gateway.CodexGatewayPin = config.CodexGatewayPinConfig{Enabled: true, RotateNodes: pinned, IPAffinity: true}
		service := &AccountTestService{cfg: cfg}
		err := service.resolveAstraTargetProbeProxy(t.Context(), account)
		if pinned {
			require.NoError(t, err)
		} else {
			require.ErrorIs(t, err, ErrRandomProxyUnavailable)
		}
	}
}

type astraSourceAccountTestRepo struct {
	AccountRepository
	*astraSourceProxyApplyStub
	account *Account
}

func (r *astraSourceAccountTestRepo) GetByID(context.Context, int64) (*Account, error) {
	return r.account, nil
}

type astraSourceAccountTestUpstream struct {
	*regionalAccountTestUpstream
	proxy string
}

func (u *astraSourceAccountTestUpstream) Do(req *http.Request, proxy string, _ int64, _ int) (*http.Response, error) {
	u.request, u.proxy = req, proxy
	return nil, errors.New("synthetic stop after pinned source selection")
}

func TestAccountConnectionUsesPinnedAstraSourceExit(t *testing.T) {
	for _, direct := range []bool{false, true} {
		account := stateProbeAccount()
		account.Status = StatusActive
		account.Extra = randomProxyAccount(RandomProxyEmptyPoolPolicyDirect).Extra
		lease := AstraSourceProxyLease{SourceAccountID: account.ID}
		if !direct {
			lease.Proxy = &Proxy{ID: 7, Protocol: "http", Host: "leased.invalid", Port: 8080, Status: StatusActive}
		}
		selector := &astraSourceProxyApplyStub{randomProxySelectorStub: &randomProxySelectorStub{}}
		upstream := &astraSourceAccountTestUpstream{regionalAccountTestUpstream: &regionalAccountTestUpstream{}}
		svc := &AccountTestService{cfg: &config.Config{}, accountRepo: &astraSourceAccountTestRepo{astraSourceProxyApplyStub: selector, account: account}, httpUpstream: upstream}
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		ctx := WithAstraSourceProxy(WithAstraSourceAcquisition(t.Context()), lease)
		c.Request = httptest.NewRequest(http.MethodPost, "/test", nil).WithContext(ctx)
		require.ErrorContains(t, svc.TestAccountConnection(c, account.ID, "gpt-6-astra", "", ""), "synthetic stop")
		require.NotNil(t, upstream.request)
		require.Equal(t, lease.URL(), upstream.proxy)
		require.Equal(t, direct, RegionalEgressBypassFromContext(upstream.request.Context()))
		require.Zero(t, selector.calls)
		require.Nil(t, account.Proxy)
	}
}

func TestAstraRotatedSourceRejectsNonNativeProbeChannels(t *testing.T) {
	for _, kind := range []string{"bps", "prism", "synthetic"} {
		t.Run(kind, func(t *testing.T) {
			account := stateProbeAccount()
			account.Status = StatusActive
			account.Extra = map[string]any{}
			switch kind {
			case "bps":
				account.Extra["openai_excel_bps"] = true
			case "prism":
				account.Extra[PrismBrowserEnabledKey] = true
				account.Credentials["model_mapping"] = map[string]any{"gpt-6-astra": "gpt-6-luna"}
			case "synthetic":
				account.Extra["synthetic_ui_test"] = true
			}
			cfg := &config.Config{}
			cfg.Gateway.CodexGatewayPin.RotateNodes = true
			svc := &AccountTestService{cfg: cfg, accountRepo: &stateProbeAccountRepo{account: account}}
			require.EqualError(t, svc.prepareAstraGatewaySource(t.Context(), account.ID), "source_probe_unsupported")
		})
	}
}

func TestAstraNonRotatingSourceRetainsOrdinaryProbeBehavior(t *testing.T) {
	account := stateProbeAccount()
	account.Status = StatusActive
	account.Extra = map[string]any{"synthetic_ui_test": true}
	svc := &AccountTestService{cfg: &config.Config{}, accountRepo: &stateProbeAccountRepo{account: account}}
	require.NoError(t, svc.prepareAstraGatewaySource(t.Context(), account.ID))
}
