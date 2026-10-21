package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type vm2apiFeatureMemoryRepo struct {
	*vm2apiMemoryRepo
	enabled bool
	err     error
}

func (r *vm2apiFeatureMemoryRepo) VM2APIEnabled(context.Context) (bool, error) {
	return r.enabled, r.err
}

func (r *vm2apiFeatureMemoryRepo) SetVM2APIEnabled(_ context.Context, enabled bool) error {
	if r.err != nil {
		return r.err
	}
	if r.enabled != enabled {
		r.binding.Generation++
		r.binding.ObservedState = "pending"
		r.binding.DesiredState = VM2APIEffectiveDesiredState(&VM2APIAccountState{Account: r.account, Deleted: r.deleted}, r.connection)
		if !enabled && r.binding.DesiredState == "ready" {
			r.binding.DesiredState = "stopped"
		}
	}
	r.enabled = enabled
	return nil
}

func TestVM2APIFeatureDisableStopsRemoteAndReenableReusesCredentials(t *testing.T) {
	s, base, remote, work := vm2apiFixture(t)
	repo := &vm2apiFeatureMemoryRepo{vm2apiMemoryRepo: base, enabled: true}
	s.repo = repo
	ctx := context.Background()
	require.NoError(t, s.processWork(ctx, work))
	cipher, vmID := base.binding.KeyCiphertext, base.binding.VMID
	require.NoError(t, s.SetFeatureEnabled(ctx, false))
	require.ErrorIs(t, s.processWork(ctx, work), ErrVM2APIChanged)
	_, err := s.ResolveAccount(ctx, base.account)
	require.ErrorIs(t, err, ErrVM2APINotReady)
	require.NoError(t, s.processWork(ctx, vm2apiLifecycleWork(base)))
	require.Equal(t, "stopped", remote.vm.Status)
	require.False(t, remote.vm.Schedulable)
	require.Equal(t, "disabled", remote.key.Status)
	require.Equal(t, cipher, base.binding.KeyCiphertext)
	require.Equal(t, vmID, base.binding.VMID)
	require.True(t, base.connection.Enabled)
	require.Equal(t, StatusActive, base.account.Status)
	require.True(t, base.account.Schedulable)
	require.NoError(t, s.SetFeatureEnabled(ctx, true))
	require.NoError(t, s.processWork(ctx, vm2apiLifecycleWork(base)))
	require.Equal(t, "running", remote.vm.Status)
	require.True(t, remote.vm.Schedulable)
	require.Equal(t, "active", remote.key.Status)
	require.Equal(t, 1, remote.created)
	require.Equal(t, 1, remote.imported)
}

func TestVM2APIFeatureReenableHonorsManualAndConnectionDisable(t *testing.T) {
	for _, reason := range []string{"status", "schedule", "connection", "sharing"} {
		t.Run(reason, func(t *testing.T) {
			s, base, remote, work := vm2apiFixture(t)
			repo := &vm2apiFeatureMemoryRepo{vm2apiMemoryRepo: base, enabled: true}
			s.repo = repo
			ctx := context.Background()
			require.NoError(t, s.processWork(ctx, work))
			require.NoError(t, s.SetFeatureEnabled(ctx, false))
			require.NoError(t, s.processWork(ctx, vm2apiLifecycleWork(base)))
			switch reason {
			case "status":
				base.account.Status = StatusDisabled
			case "schedule":
				base.account.Schedulable = false
			case "connection":
				base.connection.Enabled = false
			case "sharing":
				base.account.Extra[SharedPoolOwnerKey] = int64(9)
				base.account.Extra[SharedPoolEnabledKey] = true
				base.account.Extra[SharedPoolAdminDisabledKey] = true
			}
			require.NoError(t, s.SetFeatureEnabled(ctx, true))
			require.Equal(t, "stopped", base.binding.DesiredState)
			require.NoError(t, s.processWork(ctx, vm2apiLifecycleWork(base)))
			require.Equal(t, "stopped", remote.vm.Status)
			require.Equal(t, "disabled", remote.key.Status)
			require.Equal(t, 1, remote.started)
		})
	}
}

func TestVM2APIFeatureReadFailureRejectsExecutionButAllowsStoppedCleanup(t *testing.T) {
	s, base, remote, work := vm2apiFixture(t)
	repo := &vm2apiFeatureMemoryRepo{vm2apiMemoryRepo: base, enabled: true}
	s.repo = repo
	ctx := context.Background()
	require.NoError(t, s.processWork(ctx, work))
	require.NoError(t, s.SetFeatureEnabled(ctx, false))
	repo.err = errors.New("settings unavailable")
	_, err := s.ResolveAccount(ctx, base.account)
	require.ErrorIs(t, err, ErrVM2APINotReady)
	require.NoError(t, s.processWork(ctx, vm2apiLifecycleWork(base)))
	require.Equal(t, "stopped", remote.vm.Status)
	require.Equal(t, "disabled", remote.key.Status)
}

func TestVM2APIFeatureSaveWaitsForMutationAndPreventsLateStart(t *testing.T) {
	s, base, _, work := vm2apiFixture(t)
	repo := &vm2apiFeatureMemoryRepo{vm2apiMemoryRepo: base, enabled: true}
	s.repo = repo
	started, release := make(chan struct{}), make(chan struct{})
	mutationDone, settingDone := make(chan error, 1), make(chan error, 1)
	go func() {
		mutationDone <- s.mutate(context.Background(), work, func(context.Context) error {
			close(started)
			<-release
			return nil
		})
	}()
	<-started
	go func() { settingDone <- s.SetFeatureEnabled(context.Background(), false) }()
	select {
	case <-settingDone:
		t.Fatal("关闭不应越过在途远端变更")
	case <-time.After(20 * time.Millisecond):
	}
	close(release)
	require.NoError(t, <-mutationDone)
	require.NoError(t, <-settingDone)
	called := false
	require.ErrorIs(t, s.mutate(context.Background(), work, func(context.Context) error { called = true; return nil }), ErrVM2APIChanged)
	require.False(t, called)
}

type vm2apiFeatureGuardContextKey struct{}

type vm2apiFeatureContextRepo struct {
	*vm2apiFeatureMemoryRepo
	guarded bool
}

func (r *vm2apiFeatureContextRepo) WithVM2APIFeatureMutation(ctx context.Context, _ bool, mutate func(context.Context) error) error {
	r.guarded = true
	defer func() { r.guarded = false }()
	return mutate(context.WithValue(ctx, vm2apiFeatureGuardContextKey{}, true))
}

func (r *vm2apiFeatureContextRepo) checkContext(ctx context.Context) error {
	if r.guarded && ctx.Value(vm2apiFeatureGuardContextKey{}) != true {
		return errors.New("guard transaction context missing")
	}
	return nil
}

func (r *vm2apiFeatureContextRepo) GetBinding(ctx context.Context, id int64) (*VM2APIAccountBinding, error) {
	if err := r.checkContext(ctx); err != nil {
		return nil, err
	}
	return r.vm2apiMemoryRepo.GetBinding(ctx, id)
}

func (r *vm2apiFeatureContextRepo) CurrentAccount(ctx context.Context, id int64) (*VM2APIAccountState, error) {
	if err := r.checkContext(ctx); err != nil {
		return nil, err
	}
	return r.vm2apiMemoryRepo.CurrentAccount(ctx, id)
}

func (r *vm2apiFeatureContextRepo) GetConnection(ctx context.Context, id string) (*VM2APIConnection, error) {
	if err := r.checkContext(ctx); err != nil {
		return nil, err
	}
	return r.vm2apiMemoryRepo.GetConnection(ctx, id)
}

func (r *vm2apiFeatureContextRepo) VM2APIEnabled(ctx context.Context) (bool, error) {
	if err := r.checkContext(ctx); err != nil {
		return false, err
	}
	return r.vm2apiFeatureMemoryRepo.VM2APIEnabled(ctx)
}

func TestVM2APIFeatureMutationPropagatesGuardContextToCleanupChecks(t *testing.T) {
	s, base, _, work := vm2apiFixture(t)
	s.repo = &vm2apiFeatureContextRepo{vm2apiFeatureMemoryRepo: &vm2apiFeatureMemoryRepo{vm2apiMemoryRepo: base, enabled: true}}
	ctx := context.Background()
	require.NoError(t, s.processWork(ctx, work))
	client, err := newVM2APIClient(base.connection, s.encryptor)
	require.NoError(t, err)
	require.NoError(t, s.mutate(ctx, work, func(guarded context.Context) error {
		require.Equal(t, true, guarded.Value(vm2apiFeatureGuardContextKey{}))
		ready, err := s.cleanupReplacementReady(guarded, base.binding, base.connection, client)
		require.True(t, ready)
		return err
	}))
}
