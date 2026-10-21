package service

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestVM2APISharedStatusUsesSafeDiagnosticMessage(t *testing.T) {
	s, repo, _, work := vm2apiFixture(t)
	_, repo.binding.LastError = vm2apiWorkResult(work, &vm2apiHTTPError{Status: 429, Stage: "inspect_vm"}, time.Now())
	settings := &SettingService{}
	settings.SetVM2APIService(s)
	shared := &SharedPoolService{admin: &adminServiceImpl{settingService: settings}}
	view := &SharedPoolAccountView{}
	require.NoError(t, shared.sharedVM2APIStatus(context.Background(), repo.account, view))
	require.Equal(t, "vm2api 管理接口返回 HTTP 429", view.VM2API.LastError)
	require.Equal(t, "retrying", view.VM2API.SyncStatus)
	require.Equal(t, "inspect_vm", view.VM2API.SyncError.Stage)
	raw, err := json.Marshal(view)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "cipher:")
}
