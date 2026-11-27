package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRecoveredContextCyberAuditDoesNotRetainEchoedText(t *testing.T) {
	settings := &contentModerationTestSettingRepo{values: map[string]string{
		SettingKeyRiskControlEnabled:      "true",
		SettingKeyContentModerationConfig: `{"all_groups":true,"auto_ban_enabled":false}`,
	}}
	repo := &contentModerationTestRepo{}
	svc := NewContentModerationService(settings, repo, nil, nil, nil, nil, nil, nil)
	const canary = "restored private context canary 741852"
	svc.RecordCyberPolicyEvent(WithRecoveredContextPrivacy(context.Background()), CyberPolicyRecordInput{
		RequestID: "private-cyber-fixture", UserID: 7, APIKeyID: 8, Model: "gpt-6-astra",
		UpstreamMessage: canary, UpstreamBody: `{"error":{"message":"` + canary + `"}}`,
		UpstreamStatus: 400, UpstreamInTok: 20, UpstreamOutTok: 1,
	})
	logs := repo.snapshotLogs()
	require.Len(t, logs, 1)
	require.NotContains(t, logs[0].Error, canary)
	require.Contains(t, logs[0].Error, "Recovered context withheld")
	require.Contains(t, logs[0].Error, "upstream_usage=in:20,out:1")
	require.True(t, logs[0].Flagged, "privacy does not bypass audit disposition")
}
