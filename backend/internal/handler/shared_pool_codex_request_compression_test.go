//go:build unit

package handler

import (
	"encoding/json"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestSharedCodexRequestCompressionImportAndCreate(t *testing.T) {
	for _, mode := range []string{"create", "import"} {
		for _, choice := range []string{"inherit", "disabled", "enabled"} {
			t.Run(mode+"/"+choice, func(t *testing.T) {
				h, repo := newSharedDefaultsHandler(t, `{"enabled":true,"protection_enabled":false,"codex_ticket_enabled":false,"proxy_mode":"preserve","extra":{"codex_request_compression":true}}`)
				input := sharedDefaultsInput()
				if choice != "inherit" {
					input["codex_request_compression"] = choice == "enabled"
				}
				w := runSharedDefaultsCreate(t, h, mode, input)
				require.Less(t, w.Code, 400, w.Body.String())
				require.Len(t, repo.accounts, 1, w.Body.String())
				for _, account := range repo.accounts {
					require.Equal(t, choice != "disabled", account.IsCodexRequestCompressionEnabled())
				}
			})
		}
	}
}

func TestSharedCodexRequestCompressionFileFalseWins(t *testing.T) {
	h, repo := newSharedDefaultsHandler(t, `{"enabled":true,"protection_enabled":false,"codex_ticket_enabled":false,"proxy_mode":"preserve","extra":{"codex_request_compression":true}}`)
	input := sharedDefaultsInput()
	input["extra"] = map[string]any{"codex_request_compression": false}
	content, err := json.Marshal(input)
	require.NoError(t, err)
	c, w := sharedDefaultsContext(t, map[string]any{
		"sources":  []map[string]string{{"content": string(content)}},
		"defaults": map[string]any{"platform": "openai", "type": "oauth", "enabled": true, "dispatch_consent": true, "concurrency": 2},
	})
	h.ImportAccounts(c)
	require.Less(t, w.Code, 400, w.Body.String())
	require.Len(t, repo.accounts, 1)
	for _, account := range repo.accounts {
		require.False(t, account.IsCodexRequestCompressionEnabled())
		require.Equal(t, false, account.Extra["codex_request_compression"])
	}
}
