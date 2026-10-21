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

func vm2apiCleanupFixture(t *testing.T, remove bool) (*VM2APIService, *vm2apiMemoryRepo, *vm2apiTestRemote, *VM2APIWork) {
	t.Helper()
	s, repo, remote, work := vm2apiFixture(t)
	remote.vm = &vm2apiVM{ID: "slot", Platform: PlatformOpenAI, OwnerUserID: "tenant", HasToken: true, Schedulable: true, Status: "running"}
	remote.kernelUp = true
	remote.key = &vm2apiKey{ID: "key-1", Name: "Sub2API slot", Category: "oauth", GroupType: PlatformOpenAI, UserID: "tenant", AllowedVMs: []string{"slot"}, Status: "active"}
	remote.plainKey = "persisted-key"
	repo.account.Status = StatusDisabled
	repo.deleted = remove
	repo.binding.DesiredState = "stopped"
	if remove {
		repo.binding.DesiredState = "deleted"
	}
	repo.binding.KeyID, repo.binding.KeyCiphertext = "key-1", "cipher:persisted-key"
	*work.Binding = *repo.binding
	return s, repo, remote, work
}

func vm2apiCleanupServer(t *testing.T, repo *vm2apiMemoryRepo, remote *vm2apiTestRemote, intercept func(http.ResponseWriter, *http.Request) bool) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if intercept != nil && intercept(w, r) {
			return
		}
		remote.serve(t, w, r)
	}))
	t.Cleanup(server.Close)
	repo.connection.BaseURL = server.URL
}

func TestVM2APICleanupKnownKeyDoesNotRequireRecoverableSecret(t *testing.T) {
	for _, remove := range []bool{false, true} {
		for _, ciphertext := range []string{"old-unreadable-cipher", ""} {
			t.Run(map[bool]string{false: "stop", true: "delete"}[remove]+"/"+ciphertext, func(t *testing.T) {
				s, repo, remote, work := vm2apiCleanupFixture(t, remove)
				repo.binding.KeyCiphertext, work.Binding.KeyCiphertext = ciphertext, ciphertext
				reveals := 0
				vm2apiCleanupServer(t, repo, remote, func(w http.ResponseWriter, r *http.Request) bool {
					if strings.HasSuffix(r.URL.Path, "/reveal") {
						reveals++
						w.WriteHeader(http.StatusConflict)
						return true
					}
					return false
				})
				require.NoError(t, s.processWork(context.Background(), work))
				require.Zero(t, reveals)
				if remove {
					require.Nil(t, remote.vm)
					require.Nil(t, remote.key)
					require.Equal(t, "deleted", repo.binding.ObservedState)
					require.Empty(t, repo.binding.KeyID)
					return
				}
				require.Equal(t, "stopped", remote.vm.Status)
				require.Equal(t, "disabled", remote.key.Status)
				require.Zero(t, remote.deleted)
			})
		}
	}
}

func TestVM2APICleanupKnownKeyRejectsForeignOrBroadScope(t *testing.T) {
	cases := map[string]func(*vm2apiKey){
		"owner":          func(k *vm2apiKey) { k.UserID = "other-tenant" },
		"category":       func(k *vm2apiKey) { k.Category = "api" },
		"all_platforms":  func(k *vm2apiKey) { k.GroupType = "all" },
		"other_platform": func(k *vm2apiKey) { k.GroupType = PlatformAnthropic },
		"empty_vms":      func(k *vm2apiKey) { k.AllowedVMs = nil },
		"multiple_vms":   func(k *vm2apiKey) { k.AllowedVMs = []string{"slot", "other-slot"} },
		"other_vm":       func(k *vm2apiKey) { k.AllowedVMs = []string{"other-slot"} },
		"vm_pool":        func(k *vm2apiKey) { k.VMPoolID = "shared-pool" },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			s, repo, remote, work := vm2apiCleanupFixture(t, true)
			change(remote.key)
			require.ErrorContains(t, s.processWork(context.Background(), work), "scope")
			require.NotNil(t, remote.key)
			require.Equal(t, "stopped", remote.vm.Status)
			require.Zero(t, remote.deleted)
			require.NotEqual(t, "deleted", repo.binding.ObservedState)
		})
	}
}

func TestVM2APICleanupNameRecoveryStillRequiresMatchingSecret(t *testing.T) {
	for _, scenario := range []string{"match", "different_secret", "bad_cipher", "reveal_409"} {
		t.Run(scenario, func(t *testing.T) {
			s, repo, remote, work := vm2apiCleanupFixture(t, true)
			repo.binding.KeyID, work.Binding.KeyID = "", ""
			if scenario == "different_secret" {
				remote.plainKey = "not-persisted-key"
			}
			if scenario == "bad_cipher" {
				repo.binding.KeyCiphertext, work.Binding.KeyCiphertext = "invalid-cipher", "invalid-cipher"
			}
			vm2apiCleanupServer(t, repo, remote, func(w http.ResponseWriter, r *http.Request) bool {
				if scenario == "reveal_409" && strings.HasSuffix(r.URL.Path, "/reveal") {
					w.WriteHeader(http.StatusConflict)
					return true
				}
				return false
			})
			err := s.processWork(context.Background(), work)
			if scenario == "match" {
				require.NoError(t, err)
				require.Nil(t, remote.vm)
				require.Nil(t, remote.key)
				return
			}
			require.Error(t, err)
			require.NotNil(t, remote.key)
			require.Equal(t, "stopped", remote.vm.Status)
			require.Zero(t, remote.deleted)
			require.NotEqual(t, "deleted", repo.binding.ObservedState)
		})
	}
}

func TestVM2APICleanupKeyDelete404RequiresConfirmedAbsence(t *testing.T) {
	for _, stillPresent := range []bool{false, true} {
		t.Run(map[bool]string{false: "absent", true: "still_present"}[stillPresent], func(t *testing.T) {
			s, repo, remote, work := vm2apiCleanupFixture(t, true)
			vm2apiCleanupServer(t, repo, remote, func(w http.ResponseWriter, r *http.Request) bool {
				if r.Method != http.MethodDelete || r.URL.Path != "/api/panel/api-keys/key-1" {
					return false
				}
				if !stillPresent {
					remote.key = nil
				}
				w.WriteHeader(http.StatusNotFound)
				return true
			})
			err := s.processWork(context.Background(), work)
			if stillPresent {
				require.ErrorContains(t, err, "密钥删除")
				require.NotNil(t, remote.key)
				require.Equal(t, "stopped", remote.vm.Status)
				require.NotEqual(t, "deleted", repo.binding.ObservedState)
				return
			}
			require.NoError(t, err)
			require.Nil(t, remote.key)
			require.Nil(t, remote.vm)
		})
	}
}

func TestVM2APICleanupRejectsUnknownKeyListShape(t *testing.T) {
	s, repo, remote, work := vm2apiCleanupFixture(t, true)
	vm2apiCleanupServer(t, repo, remote, func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method != http.MethodGet || r.URL.Path != "/api/panel/api-keys" {
			return false
		}
		require.NoError(t, json.NewEncoder(w).Encode(map[string]any{"ok": true}))
		return true
	})
	require.Error(t, s.processWork(context.Background(), work))
	require.NotNil(t, remote.key)
	require.Equal(t, "stopped", remote.vm.Status)
	require.Zero(t, remote.deleted)
	require.NotEqual(t, "deleted", repo.binding.ObservedState)
}

func TestVM2APICleanupKnownIDDoesNotAdoptAnotherSameNameKey(t *testing.T) {
	s, repo, remote, work := vm2apiCleanupFixture(t, true)
	remote.key.ID = "another-key"
	repo.binding.KeyCiphertext, work.Binding.KeyCiphertext = "old-unreadable-cipher", "old-unreadable-cipher"
	require.NoError(t, s.processWork(context.Background(), work))
	require.NotNil(t, remote.key)
	require.Equal(t, "another-key", remote.key.ID)
	require.Equal(t, "active", remote.key.Status)
	require.Nil(t, remote.vm)
	require.Equal(t, "deleted", repo.binding.ObservedState)
}

func TestVM2APICleanupAlreadyAbsentKeyIsIdempotent(t *testing.T) {
	for _, remove := range []bool{false, true} {
		t.Run(map[bool]string{false: "stop", true: "delete"}[remove], func(t *testing.T) {
			s, repo, remote, work := vm2apiCleanupFixture(t, remove)
			remote.key = nil
			repo.binding.KeyCiphertext, work.Binding.KeyCiphertext = "old-unreadable-cipher", "old-unreadable-cipher"
			require.NoError(t, s.processWork(context.Background(), work))
			if remove {
				require.Nil(t, remote.vm)
				require.Equal(t, "deleted", repo.binding.ObservedState)
				return
			}
			require.Equal(t, "stopped", remote.vm.Status)
			require.Equal(t, "stopped", repo.binding.ObservedState)
		})
	}
}

func TestVM2APICleanupRejectsMissingTenantOwnership(t *testing.T) {
	s, repo, remote, work := vm2apiCleanupFixture(t, true)
	repo.connection.TenantUserID, remote.key.UserID = "", ""
	require.Error(t, s.processWork(context.Background(), work))
	require.NotNil(t, remote.key)
	require.Zero(t, remote.deleted)
	require.NotEqual(t, "deleted", repo.binding.ObservedState)
}

func TestVM2APICleanupCompatibilityDoesNotRelaxProvisionKeyIdentity(t *testing.T) {
	s, repo, remote, work := vm2apiCleanupFixture(t, false)
	vm2apiCleanupServer(t, repo, remote, func(w http.ResponseWriter, r *http.Request) bool {
		if !strings.HasSuffix(r.URL.Path, "/reveal") {
			return false
		}
		w.WriteHeader(http.StatusConflict)
		return true
	})
	client, err := s.managementClient(repo.connection)
	require.NoError(t, err)
	require.Error(t, s.ensureKey(context.Background(), work, repo.account, repo.connection, client))
	require.NotNil(t, remote.key)
	require.Equal(t, "active", remote.key.Status)
}

func TestVM2APICleanupHardDeletedAccountKeepsStrictKeyOwnership(t *testing.T) {
	for _, scenario := range []string{"known_id", "verified_name", "wrong_name_secret", "broad_scope", "other_owner"} {
		t.Run(scenario, func(t *testing.T) {
			s, repo, remote, work := vm2apiCleanupFixture(t, true)
			repo.account = nil
			if scenario == "known_id" {
				repo.binding.KeyCiphertext, work.Binding.KeyCiphertext = "old-unreadable-cipher", "old-unreadable-cipher"
			}
			if scenario == "verified_name" || scenario == "wrong_name_secret" {
				repo.binding.KeyID, work.Binding.KeyID = "", ""
			}
			switch scenario {
			case "wrong_name_secret":
				remote.plainKey = "not-persisted-key"
			case "broad_scope":
				remote.key.GroupType = "all"
			case "other_owner":
				remote.key.UserID = "other-tenant"
			}
			err := s.processWork(context.Background(), work)
			if scenario == "known_id" || scenario == "verified_name" {
				require.NoError(t, err)
				require.Nil(t, remote.vm)
				require.Nil(t, remote.key)
				return
			}
			require.Error(t, err)
			require.NotNil(t, remote.key)
			require.Equal(t, "stopped", remote.vm.Status)
			require.Zero(t, remote.deleted)
			require.NotEqual(t, "deleted", repo.binding.ObservedState)
		})
	}
}
