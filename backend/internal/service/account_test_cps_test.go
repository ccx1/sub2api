package service

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type accountTestCPSUpstream struct {
	HTTPUpstream
	request  *http.Request
	proxy    string
	profile  *tlsfingerprint.Profile
	response *http.Response
}

func (u *accountTestCPSUpstream) Do(r *http.Request, proxy string, _ int64, _ int) (*http.Response, error) {
	u.request, u.proxy = r, proxy
	return u.response, nil
}

func (u *accountTestCPSUpstream) DoWithTLS(r *http.Request, proxy string, id int64, n int, p *tlsfingerprint.Profile) (*http.Response, error) {
	u.profile = p
	return u.Do(r, proxy, id, n)
}

func accountTestCPSFixture(t *testing.T, payload string) (*AccountTestService, *accountTestCPSUpstream, *Account, *gin.Context, *httptest.ResponseRecorder) {
	t.Helper()
	account := ticketTestAccount(918)
	account.Extra = map[string]any{OpenAICPSEnabledExtraKey: true, OpenAICPSProfileExtraKey: cpsFixedTestProfile(), OpenAICPSTLSStrategyExtraKey: "compat"}
	proxyID := int64(17)
	account.ProxyID, account.Proxy = &proxyID, &Proxy{ID: proxyID, Protocol: "http", Host: "test-egress", Port: 1080}
	upstream := &accountTestCPSUpstream{response: &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(payload))}}
	cfg := &config.Config{}
	manager := &PluginManager{}
	manager.route.Store(&pluginRoute{pluginID: 1, rolloutPercent: 100, unavailable: "CPS test must bypass plugin"})
	gateway := &OpenAIGatewayService{httpUpstream: upstream, cfg: cfg, pluginManager: manager}
	s := &AccountTestService{httpUpstream: upstream, cfg: cfg, pluginManager: manager, openaiGatewayService: gateway}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/admin/accounts/918/test", nil)
	c.Request.Header.Set("X-Admin-Only", "must-not-leak")
	return s, upstream, account, c, w
}

func TestAccountTestCPSChatUsesRuntimeProtocolAndTLS(t *testing.T) {
	s, u, a, c, w := accountTestCPSFixture(t, cpsHTTPStream)
	a.Credentials["model_mapping"] = map[string]any{"gpt-5.5": "gpt-5.4"}
	require.NoError(t, s.testOpenAIAccountConnection(c, a, "gpt-5.5", "say hello", ""))
	require.Equal(t, chatgptCodexURL, u.request.URL.String())
	require.Equal(t, "zstd", u.request.Header.Get("Content-Encoding"))
	body := cpsDecodeRequest(t, u.request)
	require.Equal(t, "say hello", gjson.GetBytes(body, "input.0.content.0.text").String())
	require.Equal(t, "gpt-5.5", gjson.GetBytes(body, "model").String())
	require.Equal(t, a.Proxy.URL(), u.proxy)
	require.NotNil(t, u.profile)
	require.Equal(t, tlsfingerprint.CPSCompatibilityProfile("http").CacheKey(), u.profile.CacheKey())
	require.Equal(t, "Codex Desktop", u.request.Header.Get("originator"))
	require.Contains(t, u.request.Header.Get("User-Agent"), "0.153.4")
	require.True(t, openAICPSBypassed(u.request.Context()))
	require.True(t, openAIPluginBypassed(u.request.Context()))
	require.True(t, AstraTicketBorrowingDisabled(u.request.Context()))
	require.Empty(t, u.request.Header.Get("X-Admin-Only"))
	require.Contains(t, w.Body.String(), `"success":true`)
}

func TestAccountTestCPSCompactUsesNativeResponsesWire(t *testing.T) {
	stream := "data: {\"type\":\"response.completed\",\"response\":{\"output\":[{\"type\":\"compaction\",\"encrypted_content\":\"opaque\"}],\"status\":\"completed\"}}\n\n"
	s, u, a, c, w := accountTestCPSFixture(t, stream)
	require.NoError(t, s.testOpenAIAccountConnection(c, a, "gpt-5.5", "", AccountTestModeCompact))
	require.Equal(t, chatgptCodexURL, u.request.URL.String())
	require.Equal(t, "zstd", u.request.Header.Get("Content-Encoding"))
	require.True(t, HasCompactionTriggerInInput(cpsDecodeRequest(t, u.request)))
	require.Contains(t, u.request.Header.Get("x-codex-beta-features"), "remote_compaction_v2")
	require.NotNil(t, u.profile)
	require.Contains(t, w.Body.String(), `"success":true`)
}

func TestAccountTestCPSImagesKeepJSONEndpointForEveryImageModel(t *testing.T) {
	for _, model := range []string{"gpt-image-1", "gpt-image-2"} {
		t.Run(model, func(t *testing.T) {
			s, u, a, c, w := accountTestCPSFixture(t, `{"data":[{"b64_json":"aW1hZ2U=","revised_prompt":"image"}]}`)
			u.response.Header.Set("Content-Type", "application/json")
			require.NoError(t, s.testOpenAIAccountConnection(c, a, model, "draw a cat", ""))
			require.Equal(t, "https://chatgpt.com/backend-api/codex/images/generations", u.request.URL.String())
			require.Empty(t, u.request.Header.Get("Content-Encoding"))
			body, err := u.request.GetBody()
			require.NoError(t, err)
			defer body.Close()
			data, err := io.ReadAll(body)
			require.NoError(t, err)
			require.Equal(t, model, gjson.GetBytes(data, "model").String())
			require.Equal(t, "draw a cat", gjson.GetBytes(data, "prompt").String())
			require.NotNil(t, u.profile)
			require.True(t, openAIPluginBypassed(u.request.Context()))
			require.Contains(t, w.Body.String(), `"type":"image"`)
			require.Contains(t, w.Body.String(), `"success":true`)
		})
	}
}

func TestAccountTestCPSNativeQualityDisablesBorrowingAndChecksOwnModel(t *testing.T) {
	stream := "data: {\"type\":\"response.completed\",\"response\":{\"model\":\"different-model\",\"status\":\"completed\",\"output\":[{\"content\":[{\"type\":\"output_text\",\"text\":\"21\"}]}]}}\n\n"
	s, u, a, c, w := accountTestCPSFixture(t, stream)
	a.Extra[OpenAICPSTicketEnabledExtraKey] = true
	c.Request = c.Request.WithContext(WithNativeQualityProbe(context.Background()))
	require.Error(t, s.testOpenAIAccountConnection(c, a, "gpt-6-astra", "", ""))
	require.Equal(t, "zstd", u.request.Header.Get("Content-Encoding"))
	require.True(t, AstraTicketBorrowingDisabled(u.request.Context()))
	require.Empty(t, u.request.Header.Get("Cookie"))
	require.Contains(t, w.Body.String(), "native_quality_model_mismatch")
	require.True(t, a.IsOpenAICPSCodexTicketEnabled(), "质检不能修改账号级借票偏好")
}

func TestAccountTestCPSOrdinaryModeKeepsLegacyTransport(t *testing.T) {
	s, u, a, c, w := accountTestCPSFixture(t, cpsHTTPStream)
	a.Extra[OpenAICPSEnabledExtraKey] = false
	s.pluginManager = nil
	require.NoError(t, s.testOpenAIAccountConnection(c, a, "gpt-5.5", "", ""))
	require.Empty(t, u.request.Header.Get("Content-Encoding"))
	require.False(t, openAICPSBypassed(u.request.Context()))
	require.Nil(t, u.profile, "CPS TLS 偏好不能影响关闭 CPS 的账号")
	require.Contains(t, w.Body.String(), `"success":true`)
}

func TestAccountTestCPSRequiresRuntimeInsteadOfLegacyFallback(t *testing.T) {
	s, u, a, c, _ := accountTestCPSFixture(t, cpsHTTPStream)
	s.openaiGatewayService = nil
	require.ErrorContains(t, s.testOpenAIAccountConnection(c, a, "gpt-5.5", "", ""), "CPS gateway service is unavailable")
	require.Nil(t, u.request)
}

func TestAccountTestCPSHonorsIndependentTicketFailClosed(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		t.Run(map[bool]string{false: "off", true: "on"}[enabled], func(t *testing.T) {
			s, u, a, c, _ := accountTestCPSFixture(t, cpsHTTPStream)
			s.cfg.Gateway.OpenAICodexTicket = config.OpenAICodexTicketConfig{Enabled: true, Models: []string{"gpt-6-astra"}, FailClosed: true}
			a.Extra[OpenAICPSTicketEnabledExtraKey] = enabled
			err := s.testOpenAIAccountConnection(c, a, "gpt-6-astra", "", "")
			if enabled {
				require.Error(t, err)
				require.Nil(t, u.request, "无有效门票时不能绕过 fail closed")
				return
			}
			require.NoError(t, err)
			require.NotNil(t, u.request)
			require.True(t, AstraTicketBorrowingDisabled(u.request.Context()))
		})
	}
}
