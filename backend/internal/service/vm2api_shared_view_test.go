//go:build unit

package service

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestVM2APISharedViewPreservesModeConnectionAndRemoteState(t *testing.T) {
	a := &Account{ID: 7, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Extra: map[string]any{
		AccountExecutionModeExtraKey: "vm2api", VM2APIConnectionIDExtraKey: "conn", "vm2api_state": "ready", "vm2api_vm_id": "vm-7"}}
	v := sharedAccountView(a, SharedPoolAccountRecord{}, 0, 0, false)
	require.Equal(t, "vm2api", v.ExecutionMode)
	require.Equal(t, "conn", v.VM2APIConnectionID)
	require.Equal(t, "ready", v.VM2APIState)
	require.Equal(t, "vm-7", v.VM2APIVMID)
}

func TestVM2APISharedViewUsesCurrentBindingAndRedactsSecrets(t *testing.T) {
	for _, state := range []string{"stopped", "error"} {
		t.Run(state, func(t *testing.T) {
			r := &vm2apiMemoryRepo{binding: &VM2APIAccountBinding{VMID: "vm-7", ObservedState: state,
				KeyCiphertext: "SECRET_KEY", HandoffCiphertext: "SECRET_OAUTH", LastError: "sync failed"}}
			settings := &SettingService{}
			settings.SetVM2APIService(NewVM2APIService(r, vm2apiTestEncryptor{}))
			s := &SharedPoolService{admin: &adminServiceImpl{settingService: settings}}
			a := &Account{ID: 7, Extra: map[string]any{AccountExecutionModeExtraKey: "vm2api", "vm2api_state": "ready"}}
			v := sharedAccountView(a, SharedPoolAccountRecord{}, 0, 0, false)
			require.NoError(t, s.sharedVM2APIStatus(context.Background(), a, &v))
			require.Equal(t, state, v.VM2APIState)
			require.Equal(t, "vm-7", v.VM2APIVMID)
			raw, err := json.Marshal(v)
			require.NoError(t, err)
			require.NotContains(t, string(raw), "SECRET_")
		})
	}
}
