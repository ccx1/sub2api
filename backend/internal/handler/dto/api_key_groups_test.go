package dto

import (
	"encoding/json"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestAPIKeyGroupDTOCompatibilityAndIsolation(t *testing.T) {
	primary := int64(3)
	for _, tc := range []struct {
		key  *service.APIKey
		want string
	}{
		{&service.APIKey{GroupID: &primary}, `"group_ids":[3]`},
		{&service.APIKey{GroupID: &primary, GroupIDs: []int64{3, 5}}, `"group_ids":[3,5]`},
		{&service.APIKey{}, `"group_ids":[]`},
	} {
		out := APIKeyFromService(tc.key)
		raw, err := json.Marshal(out)
		require.NoError(t, err)
		require.Contains(t, string(raw), tc.want)
		if len(out.GroupIDs) > 0 {
			out.GroupIDs[0] = 99
			require.Equal(t, int64(3), tc.key.ConfiguredGroupIDs()[0])
		}
	}
}
