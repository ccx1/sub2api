package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type vm2apiLifecycleRepo struct {
	*vm2apiMemoryRepo
	replacement *VM2APIAccountBinding
	account     *Account
	reads       int
	changeAfter int
}

func (r *vm2apiLifecycleRepo) SaveConnection(ctx context.Context, c *VM2APIConnection) error {
	if r.connection.Enabled != c.Enabled {
		r.binding.Generation++
		r.binding.ObservedState = "pending"
		if !c.Enabled && r.binding.DesiredState != "deleted" {
			r.binding.DesiredState = "stopped"
		}
	}
	return r.vm2apiMemoryRepo.SaveConnection(ctx, c)
}

func (r *vm2apiLifecycleRepo) ListAccountBindings(ctx context.Context) ([]VM2APIAccountBinding, error) {
	items, err := r.vm2apiMemoryRepo.ListAccountBindings(ctx)
	if r.replacement != nil {
		items = append(items, *r.replacement)
	}
	return items, err
}

func (r *vm2apiLifecycleRepo) GetBinding(ctx context.Context, id int64) (*VM2APIAccountBinding, error) {
	if r.replacement == nil || id != r.replacement.AccountID {
		return r.vm2apiMemoryRepo.GetBinding(ctx, id)
	}
	r.reads++
	if r.changeAfter > 0 && r.reads >= r.changeAfter {
		r.replacement.Generation++
		r.replacement.DesiredState = "stopped"
	}
	b := *r.replacement
	return &b, nil
}

func (r *vm2apiLifecycleRepo) CurrentAccount(ctx context.Context, id int64) (*VM2APIAccountState, error) {
	if r.replacement == nil || id != r.replacement.AccountID {
		return r.vm2apiMemoryRepo.CurrentAccount(ctx, id)
	}
	return &VM2APIAccountState{Account: r.account}, nil
}

func vm2apiLifecycleWork(repo *vm2apiMemoryRepo) *VM2APIWork {
	b := *repo.binding
	return &VM2APIWork{Binding: &b, Lease: VM2APILease{AccountID: b.AccountID, Generation: b.Generation, WorkerID: "worker"}}
}

func TestVM2APIConnectionDisableStopsRemoteAndEnableRestoresWithoutOAuth(t *testing.T) {
	s, base, remote, work := vm2apiFixture(t)
	repo := &vm2apiLifecycleRepo{vm2apiMemoryRepo: base}
	s.repo = repo
	ctx := context.Background()
	require.NoError(t, s.processWork(ctx, work))
	connection := *base.connection
	connection.Enabled = false
	require.NoError(t, s.SaveConnection(ctx, &connection))
	require.ErrorIs(t, s.processWork(ctx, work), ErrVM2APIChanged)
	require.NoError(t, s.processWork(ctx, vm2apiLifecycleWork(base)))
	require.Equal(t, "stopped", remote.vm.Status)
	require.Equal(t, "disabled", remote.key.Status)
	_, err := s.ResolveAccount(ctx, base.account)
	require.ErrorIs(t, err, ErrVM2APINotReady)
	connection = *base.connection
	connection.Enabled = true
	require.NoError(t, s.SaveConnection(ctx, &connection))
	// 模拟发现任务按最新账号与连接状态刷新，不需要重新交接凭证。
	base.binding.DesiredState = VM2APIEffectiveDesiredState(&VM2APIAccountState{Account: base.account}, base.connection)
	require.NoError(t, s.processWork(ctx, vm2apiLifecycleWork(base)))
	require.Equal(t, "running", remote.vm.Status)
	require.Equal(t, "active", remote.key.Status)
	require.Equal(t, 1, remote.imported)
	require.NotContains(t, base.account.Credentials, "access_token")
}

func TestVM2APIOldWorkerCannotEnableKeyAfterConnectionDisabled(t *testing.T) {
	s, repo, remote, work := vm2apiFixture(t)
	remote.beforeStart = func() {
		repo.connection.Enabled = false
		repo.binding.Generation++
		repo.binding.DesiredState = "stopped"
	}
	require.ErrorIs(t, s.processWork(context.Background(), work), ErrVM2APIChanged)
	require.Equal(t, "disabled", remote.key.Status)
	require.False(t, remote.vm.Schedulable)
	require.False(t, repo.completed)
	require.NoError(t, s.processWork(context.Background(), vm2apiLifecycleWork(repo)))
	require.Equal(t, "stopped", remote.vm.Status)
}

func TestVM2APIActiveDeletionSwitchesOnlyToReadyManagedTenantVM(t *testing.T) {
	for _, scenario := range []string{"ready", "other_connection", "other_owner", "disabled_account", "changed_candidate"} {
		t.Run(scenario, func(t *testing.T) {
			s, base, remote, work := vm2apiFixture(t)
			ctx := context.Background()
			require.NoError(t, s.processWork(ctx, work))
			remote.vm.Active, remote.deleteActiveConflict = true, true
			repo := &vm2apiLifecycleRepo{vm2apiMemoryRepo: base,
				replacement: &VM2APIAccountBinding{AccountID: 2, ConnectionID: "conn", VMID: "replacement", KeyID: "replacement-key", KeyCiphertext: "cipher:replacement", DesiredState: "ready", ObservedState: "ready", Generation: 1},
				account:     &Account{ID: 2, Platform: PlatformOpenAI, Status: StatusActive, Schedulable: true, Extra: map[string]any{"execution_mode": "vm2api", "vm2api_connection_id": "conn"}}}
			s.repo = repo
			owner, activations := "tenant", 0
			switch scenario {
			case "other_connection":
				repo.replacement.ConnectionID = "different"
			case "other_owner":
				owner = "another-tenant"
			case "disabled_account":
				repo.account.Status = StatusDisabled
			case "changed_candidate":
				repo.changeAfter = 2
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if !strings.Contains(r.URL.Path, "/replacement") {
					remote.serve(t, w, r)
					return
				}
				vm := map[string]any{"id": "replacement", "platform": PlatformOpenAI, "status": "running", "owner_user_id": owner, "has_token": true, "schedulable": true}
				var reply any
				switch r.URL.Path {
				case "/admin/vms/replacement":
					reply = map[string]any{"vm": vm, "active": activations > 0}
				case "/api/panel/vms/replacement":
					reply = map[string]any{"ok": true, "data": map[string]any{"vm": vm, "kernel": map[string]any{"codex_health": map[string]any{"process_up": true, "reachable": true}}}}
				case "/api/panel/vms/replacement/activate":
					require.Equal(t, http.MethodPost, r.Method)
					activations++
					remote.vm.Active = false
					reply = map[string]any{"ok": true, "data": map[string]any{"active_vm": "replacement"}}
				default:
					t.Errorf("unexpected replacement request: %s", r.URL.Path)
				}
				require.NoError(t, json.NewEncoder(w).Encode(reply))
			}))
			defer server.Close()
			base.connection.BaseURL = server.URL
			base.deleted = true
			base.binding.DesiredState, work.Binding.DesiredState = "deleted", "deleted"
			err := s.processWork(ctx, work)
			if scenario == "ready" {
				require.NoError(t, err)
				require.Equal(t, 1, activations)
				require.Nil(t, remote.vm)
				require.Equal(t, "deleted", base.binding.ObservedState)
				return
			}
			require.Error(t, err)
			require.Zero(t, activations)
			require.NotNil(t, remote.vm)
			require.Equal(t, "stopped", remote.vm.Status)
			require.NotEqual(t, "deleted", base.binding.ObservedState)
		})
	}
}
