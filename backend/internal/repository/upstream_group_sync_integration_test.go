//go:build integration

package repository

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestUpstreamGroupSyncPostgresPreservesLatestTextAndManualEdits(t *testing.T) {
	ctx := context.Background()
	tx := testEntTx(t)
	repo := newAccountRepositoryWithSQL(tx.Client(), tx, nil)
	oldNotes := "local notes"
	created := mustCreateAccount(t, tx.Client(), &service.Account{
		Name: "local", Notes: &oldNotes, Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey,
		Credentials: map[string]any{"api_key": "fixture"}, Extra: map[string]any{
			service.UpstreamBillingProbeEnabledExtraKey: true, service.UpstreamBillingGroupSyncEnabledExtraKey: true},
	})
	staleEdit, err := repo.GetByID(ctx, created.ID)
	require.NoError(t, err)
	probe, err := repo.GetByID(ctx, created.ID)
	require.NoError(t, err)
	snapshot := &service.UpstreamBillingProbeSnapshot{Status: service.UpstreamBillingProbeStatusOK, LastAttemptAt: time.Now().UTC()}
	require.NoError(t, repo.UpdateUpstreamBillingProbeSnapshot(ctx, probe, snapshot, nil,
		service.BillingGroupInfo{Name: "upstream name", Description: "upstream notes"}))
	staleEdit.Priority = 42
	require.NoError(t, repo.UpdateWithAccountBillingSettings(ctx, staleEdit, service.AccountBillingSettingsUpdate{}))
	current, err := repo.GetByID(ctx, created.ID)
	require.NoError(t, err)
	require.Equal(t, "upstream name", current.Name)
	require.Equal(t, "upstream notes", *current.Notes)
	require.Equal(t, 42, current.Priority)
	disabled := false
	current.Name, current.Notes = "manual name", nil
	require.NoError(t, repo.UpdateWithAccountBillingSettings(ctx, current, service.AccountBillingSettingsUpdate{
		GroupSyncEnabled: &disabled, SetName: true, SetNotes: true,
	}))
	staleProbe, err := repo.GetByID(ctx, created.ID)
	require.NoError(t, err)
	require.NoError(t, repo.UpdateUpstreamBillingProbeSnapshot(ctx, staleProbe,
		&service.UpstreamBillingProbeSnapshot{Status: service.UpstreamBillingProbeStatusOK, LastAttemptAt: time.Now().UTC()}, nil,
		service.BillingGroupInfo{Name: "must not replace", Description: "must not replace"}))
	current, err = repo.GetByID(ctx, created.ID)
	require.NoError(t, err)
	require.Equal(t, "manual name", current.Name)
	require.Nil(t, current.Notes)
	require.Equal(t, false, current.Extra[service.UpstreamBillingGroupSyncEnabledExtraKey])
}

func TestUpstreamGroupSyncPostgresRejectsConcurrentVMAndBulkRollback(t *testing.T) {
	for _, mode := range []string{"vm2api", " VM2API "} {
		t.Run(mode, func(t *testing.T) {
			ctx := context.Background()
			client := testEntClient(t)
			repo := newAccountRepositoryWithSQL(client, integrationDB, nil)
			newAccount := func(name string) *service.Account {
				return mustCreateAccount(t, client, &service.Account{
					Name: name, Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey,
					Credentials: map[string]any{"api_key": "fixture"}, Extra: map[string]any{
						service.UpstreamBillingProbeEnabledExtraKey: true, service.UpstreamBillingGroupSyncEnabledExtraKey: false},
				})
			}
			first, second := newAccount("bulk first"), newAccount("bulk second")
			inFlight, err := repo.GetByID(ctx, second.ID)
			require.NoError(t, err)
			_, err = integrationDB.ExecContext(ctx, `UPDATE accounts SET extra = extra || jsonb_build_object('execution_mode', $2::text) WHERE id=$1`, second.ID, mode)
			require.NoError(t, err)
			err = repo.UpdateUpstreamBillingProbeSnapshot(ctx, inFlight,
				&service.UpstreamBillingProbeSnapshot{Status: service.UpstreamBillingProbeStatusOK}, nil, service.BillingGroupInfo{Name: "unsafe"})
			require.ErrorIs(t, err, service.ErrUpstreamBillingProbeIdentityChanged)
			// The repository owns the real transaction and must roll back the eligible first row.
			enabled := true
			rows, err := repo.BulkUpdate(ctx, []int64{first.ID, second.ID}, service.AccountBulkUpdate{GroupSyncEnabled: &enabled})
			require.Zero(t, rows)
			require.ErrorIs(t, err, service.ErrUpstreamBillingProbeAccountInvalid)
			current, err := repo.GetByID(ctx, first.ID)
			require.NoError(t, err)
			require.Equal(t, false, current.Extra[service.UpstreamBillingGroupSyncEnabledExtraKey])
			current, err = repo.GetByID(ctx, second.ID)
			require.NoError(t, err)
			require.Equal(t, "bulk second", current.Name)
		})
	}
}
