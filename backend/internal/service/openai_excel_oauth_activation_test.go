package service

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/stretchr/testify/require"
)

func TestExcelGrantPendingPreservesNativeRoutingAndRequestedSwitch(t *testing.T) {
	svc, _, account := excelGrantTestService(t)
	admin := &adminServiceImpl{accountRepo: svc.accounts, runtimeBlocker: &OpenAIGatewayService{excelGrant: svc}}
	require.NoError(t, admin.prepareExcelGrantActivation(context.Background(), account))
	require.Equal(t, true, account.Extra[excelBPSExtraKey])
	require.False(t, account.IsExcelBPSEnabled())
	require.False(t, account.IsExcelOAuth())
	_, err := svc.SaveGrant(context.Background(), account.ID, "", syntheticExcelGrant(t, "ready", time.Now().Add(time.Hour)))
	require.NoError(t, err)
	require.NoError(t, admin.prepareExcelGrantActivation(context.Background(), account))
	require.True(t, account.IsExcelBPSEnabled())
	account.Extra[excelBPSExtraKey] = false
	require.NoError(t, admin.prepareExcelGrantActivation(context.Background(), account))
	require.NotContains(t, account.Extra, ExcelBPSAuthorizationPendingKey)
}

type excelGrantActivationAccounts struct {
	AccountRepository
	values map[int64]*Account
}

func (r excelGrantActivationAccounts) GetByID(_ context.Context, id int64) (*Account, error) {
	return r.values[id], nil
}

func TestExcelGrantBulkComputesEveryTargetWithoutMutatingSnapshot(t *testing.T) {
	first := excelAccount()
	first.ID = 1
	first.Credentials["client_id"] = openai.ClientID
	second := excelAccount()
	second.ID = 2
	admin := &adminServiceImpl{accountRepo: excelGrantActivationAccounts{values: map[int64]*Account{1: first, 2: second}}}
	pending, err := admin.prepareExcelGrantBulk(context.Background(), []int64{1, 2}, AccountBulkUpdate{Extra: map[string]any{excelBPSExtraKey: true}})
	require.NoError(t, err)
	require.True(t, pending[1])
	require.False(t, pending[2])
	require.NotContains(t, first.Extra, ExcelBPSAuthorizationPendingKey)
	patch := map[string]any{excelBPSExtraKey: true, ExcelBPSAuthorizationPendingKey: false}
	require.NoError(t, admin.prepareExcelGrantExtraPatch(context.Background(), 1, patch))
	require.Equal(t, true, patch[ExcelBPSAuthorizationPendingKey])
}
