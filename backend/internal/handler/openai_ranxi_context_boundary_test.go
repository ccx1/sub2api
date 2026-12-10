//go:build unit

package handler

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type ranxiContextBoundaryUpstream struct {
	service.HTTPUpstream
	body  []byte
	path  string
	calls int
}

func (u *ranxiContextBoundaryUpstream) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	u.calls++
	u.path = req.URL.Path
	u.body, _ = io.ReadAll(req.Body)
	body := `{"id":"resp_context","status":"completed","output":[],"usage":{"input_tokens":1,"output_tokens":1}}`
	if strings.HasSuffix(req.URL.Path, "/compact") {
		body = `{"id":"compact_context","output":[{"type":"compaction","encrypted_content":"fixture"}],"usage":{"input_tokens":1,"output_tokens":1}}`
	}
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func TestRanxiContextNativeAndCompactPreserveBoundary(t *testing.T) {
	for _, kind := range []string{service.AccountTypeAPIKey, service.AccountTypeOAuth} {
		for _, compact := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/compact=%t", kind, compact), func(t *testing.T) {
				const item = `{"type":"function_call_output","id":"ctx_id","namespace":"agent","name":"browser_tabs","output":"context tabs","sequence":9007199254740993}`
				body := []byte(`{"model":"gpt-5.1","stream":false,"input":[` + item + `,{"role":"user","content":"task"}]}`)
				upstream := &ranxiContextBoundaryUpstream{}
				h := newOpenAIResponsesFailoverTestHandler(t, upstream, service.Account{ID: 1, Platform: service.PlatformOpenAI, Type: kind, Status: service.StatusActive, Schedulable: true,
					Credentials: map[string]any{"api_key": "fixture", "access_token": "fixture"}, Extra: map[string]any{"openai_compact_supported": true}})
				c, rec := newOpenAIResponsesFailoverTestContext(t, nil)
				path := "/v1/responses"
				if compact {
					path += "/compact"
				}
				c.Request = httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
				h.Responses(c)
				require.Equal(t, 200, rec.Code, rec.Body.String())
				require.Equal(t, 1, upstream.calls)
				if compact {
					require.Equal(t, "message", gjson.GetBytes(upstream.body, "input.0.type").String())
					require.Contains(t, gjson.GetBytes(upstream.body, "input.0.content.0.text").String(), "<external_browser_tabs>context tabs")
				} else {
					require.JSONEq(t, item, gjson.GetBytes(upstream.body, "input.0").Raw)
					require.Equal(t, "9007199254740993", gjson.GetBytes(upstream.body, "input.0.sequence").Raw)
				}
			})
		}
	}
}

func TestRanxiContextNonNativeProjectionNeedsOriginalAdmission(t *testing.T) {
	body := []byte(`{"input":[{"type":"function_call_output","namespace":"agent","name":"editor_selection","output":"selected text"}]}`)
	got, changed := apicompat.ApplyCodexLegacyContext(context.Background(), body)
	require.False(t, changed)
	require.Equal(t, body, got)
	ctx := apicompat.WithCodexLegacyContextSource(context.Background(), body)
	got, changed = apicompat.ApplyCodexLegacyContext(ctx, body)
	require.True(t, changed)
	require.Equal(t, "<external_editor_selection>selected text</external_editor_selection>", gjson.GetBytes(got, "input.0.content.0.text").String())
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	require.True(t, (&OpenAIGatewayHandler{}).validateFunctionCallOutputRequest(c, got, nil))
}
