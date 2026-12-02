//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestRanxiWSHistoryDiagnosticResetsAfterSupportedFrame(t *testing.T) {
	svc := &OpenAIGatewayService{cfg: &config.Config{}, settingService: NewSettingService(&codexPolicyMigrationRepoStub{
		values: map[string]string{SettingKeyOpenAI409OmitEncryptedHistoryEnabled: "true"}}, nil)}
	manager, _, _ := issue715WSManager(t, svc, context.Background())
	defer manager.abort()
	for _, sample := range []struct{ input, reason string }{
		{`{"type":"fixture-unknown"}`, "unknown_item"},
		{`{"type":"compaction_trigger"}`, "compaction_control_history"},
		{`{"type":"additional_tools","tools":[]}`, "tool_declarations_history"},
	} {
		manager.stageLocalHistory([]byte(`{"input":[` + sample.input + `]}`))
		require.Equal(t, sample.reason, manager.localHistory.inputFailure)
		manager.stageLocalHistory([]byte(`{"input":[{"role":"user","content":"new supported task"}]}`))
		require.Empty(t, manager.localHistory.inputFailure)
	}
}
