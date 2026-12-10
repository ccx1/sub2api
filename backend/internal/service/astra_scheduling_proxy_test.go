package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

type astraSchedulingProxyRepo struct {
	AccountRepository
	proxy    *Proxy
	calls    int
	disabled []int64
}

func (r *astraSchedulingProxyRepo) SelectRandomActiveProxy(context.Context) (*Proxy, error) {
	r.calls++
	return r.proxy, nil
}

func (r *astraSchedulingProxyRepo) DisableRandomProxyAccountIfUnavailable(_ context.Context, id int64) error {
	r.disabled = append(r.disabled, id)
	return nil
}

func astraSchedulingProxyFixture() (*OpenAIGatewayService, *astraSchedulingProxyRepo, *Account) {
	settings := config.AstraRoutingSettings{CookiePool: config.CodexGatewayPinConfig{
		Enabled: true, RotateNodes: true, IPAffinity: true, SourceAccountIDs: []int64{299}, TargetAccountIDs: []int64{300},
	}}
	cfg := &config.Config{}
	cfg.SetAstraRoutingLoader(func(context.Context) config.AstraRoutingSettings { return settings })
	repo := &astraSchedulingProxyRepo{}
	account := &Account{ID: 300, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true,
		Extra: map[string]any{ProxyModeExtraKey: ProxyModeRandom, RandomProxyEmptyPoolPolicyExtraKey: RandomProxyEmptyPoolPolicyDisable}}
	return &OpenAIGatewayService{cfg: cfg, accountRepo: repo}, repo, account
}

func TestAstraSchedulingProxyTargetSkipsEmptyPoolWithoutDisabling(t *testing.T) {
	svc, repo, account := astraSchedulingProxyFixture()
	account.Proxy = &Proxy{ID: 12, Host: "old-target.example"}
	account.ProxyID = &account.Proxy.ID
	ctx := withAstraSchedulingProxyRequest(t.Context(), "gpt-6-astra", true)
	selection, err := svc.newSelectionResult(ctx, nil, account, false, nil, nil)
	require.NoError(t, err)
	require.True(t, selection.Account.astraBorrowingRequired)
	require.Nil(t, selection.Account.Proxy)
	require.Nil(t, selection.Account.ProxyID)
	require.False(t, selection.Account.randomProxyDirectResolved, "unresolved borrowing must never masquerade as explicit direct fallback")
	require.Zero(t, repo.calls)
	require.Empty(t, repo.disabled)
	require.False(t, account.astraBorrowingRequired, "shared input snapshot must not retain a request flag")
	require.NotNil(t, account.Proxy)
}

func TestAstraSchedulingProxyKeepsNormalModelSourceAndProtocolPolicies(t *testing.T) {
	for _, reason := range []string{"source", "other_model", "mapped_other", "bps", "prism", "passthrough", "compact", "image", "disabled_pool", "no_rotation", "no_affinity"} {
		t.Run(reason, func(t *testing.T) {
			svc, repo, account := astraSchedulingProxyFixture()
			model, allowed := "gpt-6-astra", true
			switch reason {
			case "source":
				account.ID = 299
			case "other_model":
				model = "gpt-6-sol"
			case "mapped_other":
				account.Credentials = map[string]any{"model_mapping": map[string]any{"gpt-6-astra": "gpt-6-sol"}}
			case "bps":
				account.Extra[excelBPSExtraKey] = true
			case "prism":
				account.Extra["openai_prism_browser"] = true
			case "passthrough":
				account.Extra["openai_passthrough"] = true
			case "compact", "image":
				allowed = false
			default:
				settings := svc.cfg.AstraRouting(t.Context())
				switch reason {
				case "disabled_pool":
					settings.CookiePool.Enabled = false
				case "no_rotation":
					settings.CookiePool.RotateNodes = false
				case "no_affinity":
					settings.CookiePool.IPAffinity = false
				}
				svc.cfg.SetAstraRoutingLoader(func(context.Context) config.AstraRoutingSettings { return settings })
			}
			ctx := withAstraSchedulingProxyRequest(t.Context(), model, allowed)
			if !allowed {
				ctx = withAstraSchedulingProxyRequest(ctx, model, true)
			}
			selection, err := svc.newSelectionResult(ctx, nil, account, false, nil, nil)
			require.ErrorIs(t, err, ErrRandomProxyUnavailable)
			require.Nil(t, selection)
			require.Equal(t, 1, repo.calls)
			require.Equal(t, []int64{account.ID}, repo.disabled)
		})
	}
}

func TestAstraSchedulingProxyUsesMappedModelAndPreservesTransientFlagInClone(t *testing.T) {
	svc, repo, account := astraSchedulingProxyFixture()
	account.Credentials = map[string]any{"model_mapping": map[string]any{"astra-alias": "gpt-6-astra"}}
	ctx := withAstraSchedulingProxyRequest(t.Context(), "astra-alias", true)
	selected, err := svc.hydrateSelectedAccount(ctx, account)
	require.NoError(t, err)
	require.True(t, selected.astraBorrowingRequired)
	require.True(t, cloneOpenAICodexTicketAccount(selected).astraBorrowingRequired)
	require.True(t, AstraBorrowingRequiredFromContext(astraBorrowingForwardContext(t.Context(), selected)))
	raw, err := json.Marshal(selected)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "astraBorrowingRequired")
	repo.proxy = &Proxy{ID: 8, Status: StatusActive}
	ordinary, err := svc.hydrateSelectedAccount(withAstraSchedulingProxyRequest(t.Context(), "gpt-6-sol", true), selected)
	require.NoError(t, err)
	require.False(t, ordinary.astraBorrowingRequired)
	require.NotNil(t, ordinary.Proxy)
	require.EqualValues(t, 8, ordinary.Proxy.ID)
	require.False(t, AstraBorrowingRequiredFromContext(astraBorrowingForwardContext(t.Context(), ordinary)))
	require.True(t, selected.astraBorrowingRequired, "ordinary selection must clear only its detached snapshot")
}

func TestAstraSchedulingProxyDoesNotBypassFixedOrUnscopedRequests(t *testing.T) {
	svc, repo, account := astraSchedulingProxyFixture()
	repo.proxy = &Proxy{ID: 8, Status: StatusActive}
	account.astraBorrowingRequired = true
	ordinary, err := svc.hydrateSelectedAccount(t.Context(), account)
	require.NoError(t, err)
	require.False(t, ordinary.astraBorrowingRequired)
	require.Equal(t, 1, repo.calls)
	delete(account.Extra, ProxyModeExtraKey)
	fixed, err := svc.hydrateSelectedAccount(withAstraSchedulingProxyRequest(t.Context(), "gpt-6-astra", true), account)
	require.NoError(t, err)
	require.False(t, fixed.astraBorrowingRequired)
}

func TestAstraSchedulingRequiredWSRejectsMissingAnchorBeforeDial(t *testing.T) {
	for _, accountFlag := range []bool{true, false} {
		svc, _, account := astraSchedulingProxyFixture()
		account.astraBorrowingRequired = accountFlag
		ctx := t.Context()
		if !accountFlag {
			ctx = WithAstraBorrowingRequired(ctx)
		}
		_, err := svc.forwardOpenAIWSV2(ctx, nil, account, nil, "", "", "", OpenAIWSProtocolDecision{}, false, false, "gpt-6-astra", "gpt-6-astra", time.Now(), 0, "", nil)
		require.EqualError(t, err, "astra_ws_anchor_required")
	}
}

type astraSchedulingPinnedValidator struct {
	HTTPUpstream
	route  AstraPinnedRoute
	err    error
	called bool
}

func (v *astraSchedulingPinnedValidator) ValidateAstraGatewayPinnedRoute(ctx context.Context, route AstraPinnedRoute) error {
	v.called = AstraBorrowingRequiredFromContext(ctx)
	v.route = route
	return v.err
}

func TestAstraSchedulingRequiredWSRevalidatesBorrowedLeaseNotTargetPool(t *testing.T) {
	svc, repo, account := astraSchedulingProxyFixture()
	validator := &astraSchedulingPinnedValidator{}
	svc.httpUpstream = validator
	anchor := &codexWSAnchorTurn{cookie: "borrowed-cookie", proxyURL: "", connID: "borrowed-connection"}
	ctx := WithAstraBorrowingRequired(t.Context())
	require.NoError(t, svc.validateAstraSchedulingWSProxy(ctx, account, anchor))
	require.True(t, validator.called)
	require.Equal(t, account.ID, validator.route.AccountID)
	require.Empty(t, validator.route.ProxyURL, "explicit direct route remains valid through the dedicated lease validator")
	require.Zero(t, repo.calls)
	validator.err = errors.New("configuration_changed")
	require.ErrorIs(t, svc.validateAstraSchedulingWSProxy(ctx, account, anchor), validator.err)
}
