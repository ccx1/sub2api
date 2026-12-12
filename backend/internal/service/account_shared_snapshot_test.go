//go:build unit

package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// 本地运行时允许更新模型映射，预解析快照必须继续验签，不能复用失效结果。
func TestAccountPrepareSharedSnapshot_CopiesDetectMappingMutation(t *testing.T) {
	rawMapping := map[string]any{"claude-sonnet": "sonnet-a"}
	master := &Account{
		Platform:    PlatformAnthropic,
		Credentials: map[string]any{"model_mapping": rawMapping},
	}
	master.PrepareSharedSnapshot()

	replica := *master
	require.Equal(t, map[string]string{"claude-sonnet": "sonnet-a"}, replica.GetModelMapping())

	rawMapping["claude-sonnet"] = "sonnet-b"
	require.Equal(t, "sonnet-b", replica.GetModelMapping()["claude-sonnet"],
		"prepared snapshots must detect runtime mapping changes")
	require.Equal(t, "sonnet-b", replica.GetMappedModel("claude-sonnet"))
	require.Equal(t, "sonnet-b", master.GetMappedModel("claude-sonnet"))

	// 未预解析的账号同样按签名检出原地改写。
	plainRaw := map[string]any{"claude-sonnet": "sonnet-a"}
	plain := &Account{
		Platform:    PlatformAnthropic,
		Credentials: map[string]any{"model_mapping": plainRaw},
	}
	require.Equal(t, "sonnet-a", plain.GetModelMapping()["claude-sonnet"])
	plainRaw["claude-sonnet"] = "sonnet-b"
	require.Equal(t, "sonnet-b", plain.GetModelMapping()["claude-sonnet"])
}

func TestAccountPrepareSharedSnapshot_ReplacedCredentialsFallBackToSignaturePath(t *testing.T) {
	master := &Account{
		Platform:    PlatformAnthropic,
		Credentials: map[string]any{"model_mapping": map[string]any{"claude-sonnet": "sonnet-a"}},
	}
	master.PrepareSharedSnapshot()

	replica := *master
	replacedRaw := map[string]any{"claude-sonnet": "sonnet-b"}
	replica.Credentials = map[string]any{"model_mapping": replacedRaw}
	require.Equal(t, "sonnet-b", replica.GetModelMapping()["claude-sonnet"])

	// 重建后副本回到普通路径：同一 map 的原地改写由签名检出。
	replacedRaw["claude-sonnet"] = "sonnet-c"
	require.Equal(t, "sonnet-c", replica.GetModelMapping()["claude-sonnet"])

	// 母本不受副本重建影响。
	require.Equal(t, "sonnet-a", master.GetModelMapping()["claude-sonnet"])
}

func TestAccountPrepareSharedSnapshot_MappingLengthChangeRebuilds(t *testing.T) {
	rawMapping := map[string]any{"claude-sonnet": "sonnet-a"}
	master := &Account{
		Platform:    PlatformAnthropic,
		Credentials: map[string]any{"model_mapping": rawMapping},
	}
	master.PrepareSharedSnapshot()

	replica := *master
	rawMapping["claude-opus"] = "opus-a"
	require.Equal(t, "opus-a", replica.GetModelMapping()["claude-opus"])
}

func TestAccountPrepareSharedSnapshot_NilAccountAndNoMapping(t *testing.T) {
	var nilAccount *Account
	require.NotPanics(t, nilAccount.PrepareSharedSnapshot)

	master := &Account{Platform: PlatformAnthropic}
	master.PrepareSharedSnapshot()
	replica := *master
	require.Nil(t, replica.GetModelMapping())
	require.Equal(t, "claude-sonnet", replica.GetMappedModel("claude-sonnet"))
}
