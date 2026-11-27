package admin

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestDataAccountImportBillingSyncPreservesExplicitIntent(t *testing.T) {
	enabled, disabled := true, false
	for _, tc := range []struct {
		name         string
		item         DataAccount
		probe, group *bool
		invalid      bool
	}{
		{name: "old file"},
		{name: "explicit false wins", item: DataAccount{ProbeEnabled: &disabled, GroupSyncEnabled: &disabled, Extra: map[string]any{
			service.UpstreamBillingProbeEnabledExtraKey: true, service.UpstreamBillingGroupSyncEnabledExtraKey: true}}, probe: &disabled, group: &disabled},
		{name: "extra explicit fields", item: DataAccount{Extra: map[string]any{
			service.UpstreamBillingProbeEnabledExtraKey: true, service.UpstreamBillingGroupSyncEnabledExtraKey: false}}, probe: &enabled, group: &disabled},
		{name: "invalid boolean", item: DataAccount{Extra: map[string]any{service.UpstreamBillingGroupSyncEnabledExtraKey: "true"}}, invalid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			probe, group, err := dataAccountImportBillingOptions(tc.item)
			if tc.invalid {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.probe, probe)
			require.Equal(t, tc.group, group)
		})
	}
}
