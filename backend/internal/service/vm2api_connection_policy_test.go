package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestVM2APIConnectionCannotChangeBoundVMRuntimeOrProxy(t *testing.T) {
	for _, field := range []string{"runtime", "proxy"} {
		t.Run(field, func(t *testing.T) {
			old := &VM2APIConnection{ID: "conn", BaseURL: "https://vm.example", TenantUserID: "tenant",
				RuntimeType: "docker", ManagementKeyCiphertext: "cipher:management", Enabled: true}
			r := &vm2apiMemoryRepo{connection: old, binding: &VM2APIAccountBinding{ConnectionID: "conn", ObservedState: "ready"}}
			s := NewVM2APIService(r, vm2apiTestEncryptor{})
			next := *old
			if field == "runtime" {
				next.RuntimeType = "kvm"
			} else {
				next.ProxyID = "new-proxy"
			}
			require.Error(t, s.SaveConnection(context.Background(), &next))
			require.Equal(t, old, r.connection)
		})
	}
}
