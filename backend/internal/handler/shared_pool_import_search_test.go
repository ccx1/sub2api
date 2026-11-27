//go:build unit

package handler

import (
	"net/http"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestSharedImportSearchDefaultsAndFileOverrides(t *testing.T) {
	for _, mode := range []string{"create", "import"} {
		for _, explicit := range []bool{false, true} {
			h, repo := newSharedDefaultsHandler(t, `{"enabled":true,"protection_enabled":false,"codex_ticket_enabled":false,"proxy_mode":"preserve","extra":{"web_search_emulation":"enabled"}}`)
			input := sharedDefaultsInput()
			input["type"] = "apikey"
			input["credentials"] = map[string]any{"api_key": "fixture-key"}
			if explicit {
				if mode == "create" {
					input["web_search_emulation"] = "disabled"
				} else {
					input["extra"] = map[string]any{"web_search_emulation": "disabled"}
				}
			}
			// 文件中的extra仅属于导入内容，不能传给严格的defaults请求结构。
			if mode == "import" && explicit {
				entries, err := parseSharedImport(sharedImportRequest{Sources: []sharedImportSource{{Content: `{"name":"search","platform":"openai","type":"apikey","credentials":{"api_key":"fixture-key"},"extra":{"web_search_emulation":"disabled"}}`}}, Defaults: importTestDefaults()})
				require.NoError(t, err)
				defaults, err := h.accountImportDefaults(t.Context())
				require.NoError(t, err)
				applySharedAccountImportDefaults(&entries[0].input, defaults, sharedImportDefaults{})
				require.Equal(t, "disabled", *entries[0].input.WebSearchEmulation)
				continue
			}
			w := runSharedDefaultsCreate(t, h, mode, input)
			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			want := service.WebSearchModeEnabled
			if explicit {
				want = service.WebSearchModeDisabled
			}
			require.Equal(t, want, repo.accounts[1].GetWebSearchEmulationMode())
		}
	}
}
