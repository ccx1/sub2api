//go:build unit

package service

import (
	"context"
	"testing"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

func TestVM2APISharedUpdateRejectsUserExecutionChanges(t *testing.T) {
	for _, mode := range []string{"local", "vm2api"} {
		for _, patch := range []SharedPoolAccountInput{{ExecutionMode: new("local")}, {ExecutionMode: new("vm2api")}, {VM2APIConnectionID: new("other")}} {
			a := &Account{ID: 1, Extra: map[string]any{AccountExecutionModeExtraKey: mode, VM2APIConnectionIDExtraKey: "conn"}}
			if patch.ExecutionMode != nil && *patch.ExecutionMode == mode {
				continue
			}
			r := &sharedPoolRepoStub{record: SharedPoolAccountRecord{OwnerUserID: 7, AccountID: 1}}
			s := &SharedPoolService{repo: r, accounts: sharedPoolAccountRepoStub{account: a}}
			_, err := s.Update(context.Background(), 7, 1, patch)
			require.Equal(t, "SHARED_EXECUTION_ADMIN_ONLY", infraerrors.Reason(err))
			require.Zero(t, r.updateCalls)
		}
	}
}

func TestVM2APISharedUpdateRejectsPrismWithoutExecutionModePatch(t *testing.T) {
	a := &Account{ID: 1, Name: "hosted", Platform: PlatformOpenAI, Type: AccountTypeOAuth,
		Extra: map[string]any{AccountExecutionModeExtraKey: "vm2api", VM2APIConnectionIDExtraKey: "conn"}}
	r := &sharedPoolRepoStub{record: SharedPoolAccountRecord{OwnerUserID: 7, AccountID: 1}}
	s := &SharedPoolService{repo: r, accounts: sharedPoolAccountRepoStub{account: a}}
	enabled := true
	_, err := s.Update(context.Background(), 7, 1, SharedPoolAccountInput{Name: "hosted", Platform: PlatformOpenAI,
		Type: AccountTypeOAuth, Concurrency: 3, PrismBrowserEnabled: &enabled})
	require.Error(t, err)
	require.Zero(t, r.updateCalls)
}

func TestVM2APIExclusiveIncludesPlatformProxyForEitherGrant(t *testing.T) {
	id := int64(12)
	a := &Account{ProxyID: &id, Extra: map[string]any{AccountExecutionModeExtraKey: "vm2api"}}
	require.True(t, ExclusiveSystemProxyAllowed(a, &ExclusiveAccountState{WithProxy: false}))
	require.True(t, ExclusiveSystemProxyAllowed(a, &ExclusiveAccountState{WithProxy: true}))
}

func TestVM2APISharedBillingDoesNotChargeForLocalProxyMetadata(t *testing.T) {
	id := int64(12)
	a := &Account{ProxyID: &id, Extra: map[string]any{AccountExecutionModeExtraKey: "vm2api",
		SharedPoolOwnerKey: int64(7), ProxyModeExtraKey: ProxyModeRandom}}
	cmd := &UsageBillingCommand{}
	applySharedPoolBillingSnapshot(cmd, a, nil, nil)
	require.False(t, cmd.UsesPlatformProxy)
	require.Nil(t, cmd.SharedPoolProxyID)
}

type vm2apiSharedCreateRepo struct {
	sharedPoolRepoStub
	created *Account
}

func (r *vm2apiSharedCreateRepo) CreateSharedAccount(_ context.Context, a *Account, owner int64, _ string) error {
	a.ID = 1
	r.created = a
	r.record = SharedPoolAccountRecord{OwnerUserID: owner, AccountID: 1}
	return nil
}

type vm2apiSharedAccounts struct {
	AccountRepository
	repo *vm2apiSharedCreateRepo
}

func (r vm2apiSharedAccounts) GetByID(context.Context, int64) (*Account, error) {
	return r.repo.created, nil
}

func TestVM2APISharedCreateUsesConnectionExitWithoutLocalRandomProxy(t *testing.T) {
	r := &vm2apiSharedCreateRepo{}
	runtime := NewVM2APIService(&vm2apiMemoryRepo{connection: &VM2APIConnection{ID: "conn", Enabled: true}}, vm2apiTestEncryptor{})
	settings := &SettingService{}
	settings.SetVM2APIService(runtime)
	s := &SharedPoolService{repo: r, accounts: vm2apiSharedAccounts{repo: r},
		admin: &adminServiceImpl{settingService: settings}, earnings: sharedPoolTotalsStub{}}
	v, err := s.Create(context.Background(), 7, SharedPoolAccountInput{Name: "hosted", Platform: PlatformOpenAI,
		Type: AccountTypeOAuth, Concurrency: 2, Credentials: map[string]any{"access_token": "fixture"},
		ExecutionMode: new("vm2api"), VM2APIConnectionID: new("conn"), CodexTicketEnabled: new(false)})
	require.NoError(t, err)
	require.False(t, r.created.IsRandomProxy())
	require.Nil(t, r.created.ProxyID)
	require.Equal(t, "vm2api", v.ExecutionMode)
}
