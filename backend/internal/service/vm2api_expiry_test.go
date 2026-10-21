package service

import (
	"context"
	"errors"
	"maps"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type vm2apiExpiryAccountRepo struct {
	AccountRepository
	vm        *vm2apiMemoryRepo
	updateErr error
}

func (r *vm2apiExpiryAccountRepo) GetByID(context.Context, int64) (*Account, error) {
	a := *r.vm.account
	a.Extra, a.Credentials = maps.Clone(a.Extra), maps.Clone(a.Credentials)
	return &a, nil
}

func (r *vm2apiExpiryAccountRepo) Update(_ context.Context, a *Account) error {
	if r.updateErr != nil {
		return r.updateErr
	}
	r.vm.account = a
	return nil
}

type vm2apiExpirySyncRepo struct {
	*vm2apiMemoryRepo
	reconciled []int64
	err        error
}

func (r *vm2apiExpirySyncRepo) ReconcileAccount(_ context.Context, id int64) error {
	r.reconciled = append(r.reconciled, id)
	if r.err != nil {
		return r.err
	}
	desired := VM2APIEffectiveDesiredState(&VM2APIAccountState{Account: r.account}, r.connection)
	if desired != r.binding.DesiredState {
		r.binding.DesiredState, r.binding.ObservedState = desired, "pending"
		r.binding.Generation++
	}
	return nil
}

func vm2apiExpiryAdmin(s *VM2APIService, base *vm2apiMemoryRepo) (*adminServiceImpl, *vm2apiExpirySyncRepo) {
	repo := &vm2apiExpirySyncRepo{vm2apiMemoryRepo: base}
	s.repo = repo
	settings := &SettingService{}
	settings.SetVM2APIService(s)
	return &adminServiceImpl{accountRepo: &vm2apiExpiryAccountRepo{vm: base}, settingService: settings}, repo
}

func TestVM2APIAccountExpiryUpdateStopsAndRestartsRemote(t *testing.T) {
	for _, platform := range []string{PlatformOpenAI, PlatformAnthropic} {
		t.Run(platform, func(t *testing.T) {
			s, base, remote, work := vm2apiFixture(t)
			base.account.Platform = platform
			base.account.AutoPauseOnExpired = true
			ctx := context.Background()
			require.NoError(t, s.processWork(ctx, work))
			admin, repo := vm2apiExpiryAdmin(s, base)
			expired, renewed := time.Now().Add(-time.Hour).Unix(), time.Now().Add(time.Hour).Unix()
			_, err := admin.UpdateAccount(ctx, base.account.ID, &UpdateAccountInput{ExpiresAt: &expired})
			require.NoError(t, err)
			require.Equal(t, "stopped", base.binding.DesiredState)
			require.ErrorIs(t, s.processWork(ctx, work), ErrVM2APIChanged)
			require.NoError(t, s.processWork(ctx, vm2apiLifecycleWork(base)))
			require.Equal(t, "stopped", remote.vm.Status)
			require.Equal(t, "disabled", remote.key.Status)
			require.True(t, base.account.Schedulable, "到期暂停不改变人工调度开关")
			_, err = admin.UpdateAccount(ctx, base.account.ID, &UpdateAccountInput{ExpiresAt: &renewed})
			require.NoError(t, err)
			require.NoError(t, s.processWork(ctx, vm2apiLifecycleWork(base)))
			require.Equal(t, "running", remote.vm.Status)
			require.Equal(t, "active", remote.key.Status)
			require.Equal(t, 1, remote.created)
			require.Equal(t, 1, remote.imported, "续期不能重推 VM 已接管的 OAuth 凭据")
			require.Zero(t, remote.deleted)
			require.Equal(t, []int64{base.account.ID, base.account.ID}, repo.reconciled)
		})
	}
}

func TestVM2APIExpiryRenewalPreservesManualDisable(t *testing.T) {
	for _, reason := range []string{"status", "schedulable"} {
		t.Run(reason, func(t *testing.T) {
			s, base, remote, work := vm2apiFixture(t)
			ctx := context.Background()
			require.NoError(t, s.processWork(ctx, work))
			admin, repo := vm2apiExpiryAdmin(s, base)
			base.account.AutoPauseOnExpired = true
			if reason == "status" {
				base.account.Status = StatusDisabled
			} else {
				base.account.Schedulable = false
			}
			require.NoError(t, repo.ReconcileAccount(ctx, base.account.ID))
			require.NoError(t, s.processWork(ctx, vm2apiLifecycleWork(base)))
			renewed := time.Now().Add(time.Hour).Unix()
			_, err := admin.UpdateAccount(ctx, base.account.ID, &UpdateAccountInput{ExpiresAt: &renewed})
			require.NoError(t, err)
			require.NoError(t, s.processWork(ctx, vm2apiLifecycleWork(base)))
			require.Equal(t, "stopped", remote.vm.Status)
			require.Equal(t, "disabled", remote.key.Status)
			require.Equal(t, 1, remote.started)
		})
	}
}

func TestVM2APIExpiryUpdateOnlyReconcilesPersistedChanges(t *testing.T) {
	s, base, _, _ := vm2apiFixture(t)
	admin, repo := vm2apiExpiryAdmin(s, base)
	ctx := context.Background()
	_, err := admin.UpdateAccount(ctx, base.account.ID, &UpdateAccountInput{Name: "renamed"})
	require.NoError(t, err)
	require.Empty(t, repo.reconciled)
	expires := time.Now().Add(time.Hour).Unix()
	input := &UpdateAccountInput{ExpiresAt: &expires}
	_, err = admin.UpdateAccount(ctx, base.account.ID, input)
	require.NoError(t, err)
	_, err = admin.UpdateAccount(ctx, base.account.ID, input)
	require.NoError(t, err)
	require.Len(t, repo.reconciled, 1, "重复保存相同有效期不重复排队")
	admin.accountRepo.(*vm2apiExpiryAccountRepo).updateErr = errors.New("write failed")
	expires++
	_, err = admin.UpdateAccount(ctx, base.account.ID, input)
	require.ErrorContains(t, err, "write failed")
	require.Len(t, repo.reconciled, 1, "本地保存失败不能同步远端")
}

func TestVM2APIExpiryAutoPauseToggleAndClearReconcile(t *testing.T) {
	s, base, _, _ := vm2apiFixture(t)
	admin, repo := vm2apiExpiryAdmin(s, base)
	expired := time.Now().Add(-time.Hour)
	base.account.ExpiresAt = &expired
	ctx := context.Background()
	enabled := true
	_, err := admin.UpdateAccount(ctx, base.account.ID, &UpdateAccountInput{AutoPauseOnExpired: &enabled})
	require.NoError(t, err)
	require.Equal(t, "stopped", base.binding.DesiredState)
	clear := int64(0)
	_, err = admin.UpdateAccount(ctx, base.account.ID, &UpdateAccountInput{ExpiresAt: &clear})
	require.NoError(t, err)
	require.Nil(t, base.account.ExpiresAt)
	require.Equal(t, "ready", base.binding.DesiredState)
	require.Len(t, repo.reconciled, 2)
}
