package service

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSessionTurnLimitPolicyDefaultsAndLegacyJSON(t *testing.T) {
	require.False(t, DefaultCodexRequestStrategyPolicy().SessionTurnLimitRecoveryEnabled)
	for name, raw := range map[string]string{
		"missing": "",
		"legacy":  `{"enabled":true,"strategy":"native","scope":"dedicated"}`,
	} {
		t.Run(name, func(t *testing.T) {
			repo := &modelQualitySettingsRepo{values: map[string]string{SettingKeyCodexRequestStrategy: raw}}
			settings := &SettingService{settingRepo: repo}
			policy, err := settings.GetCodexRequestStrategyPolicy(context.Background())
			require.NoError(t, err)
			require.False(t, policy.SessionTurnLimitRecoveryEnabled)
			require.Zero(t, repo.writes, "读取旧配置不能隐式启用或写回恢复策略")
			require.Equal(t, raw, repo.values[SettingKeyCodexRequestStrategy])
		})
	}
}

func TestSessionTurnLimitPolicyPersistsAndHonorsMasterSwitch(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		t.Run(map[bool]string{false: "master_disabled", true: "master_enabled"}[enabled], func(t *testing.T) {
			repo := &modelQualitySettingsRepo{}
			settings := &SettingService{settingRepo: repo}
			policy := DefaultCodexRequestStrategyPolicy()
			policy.Enabled = enabled
			policy.SessionTurnLimitRecoveryEnabled = true
			saved, err := settings.UpdateCodexRequestStrategyPolicy(context.Background(), policy)
			require.NoError(t, err)
			require.Equal(t, policy, saved)
			var stored map[string]json.RawMessage
			require.NoError(t, json.Unmarshal([]byte(repo.values[SettingKeyCodexRequestStrategy]), &stored))
			require.JSONEq(t, "true", string(stored["session_turn_limit_recovery_enabled"]))

			restarted := &SettingService{settingRepo: repo}
			loaded, err := restarted.GetCodexRequestStrategyPolicy(context.Background())
			require.NoError(t, err)
			require.Equal(t, policy, loaded)
			gateway := &OpenAIGatewayService{settingService: restarted}
			runtimePolicy, active := gateway.codexRequestStrategyPolicyForScope(context.Background(), CodexRequestStrategyScopeDedicated)
			require.True(t, runtimePolicy.SessionTurnLimitRecoveryEnabled, "关闭总开关不能清除已保存的子开关")
			require.Equal(t, enabled, active, "恢复策略必须受请求策略总开关控制")
			_, otherScopeActive := gateway.codexRequestStrategyPolicyForScope(context.Background(), CodexRequestStrategyScopePassthrough)
			require.False(t, otherScopeActive, "恢复策略不能越过已有生效范围")
			require.Equal(t, 1, repo.writes)
		})
	}
}
