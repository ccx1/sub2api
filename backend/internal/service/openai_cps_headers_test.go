package service

import (
	"context"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type cpsHeaderRecordingDialer struct {
	conn    openAIWSClientConn
	headers http.Header
	profile *tlsfingerprint.Profile
}

func (d *cpsHeaderRecordingDialer) DialWithTLS(ctx context.Context, endpoint string, headers http.Header, proxy string, profile *tlsfingerprint.Profile) (openAIWSClientConn, int, http.Header, error) {
	d.profile = profile
	return d.Dial(ctx, endpoint, headers, proxy)
}

func (d *cpsHeaderRecordingDialer) Dial(_ context.Context, _ string, headers http.Header, _ string) (openAIWSClientConn, int, http.Header, error) {
	d.headers = headers.Clone()
	return d.conn, http.StatusSwitchingProtocols, nil, nil
}

func TestOpenAICPSHeaderFilteringMatchesReferenceNamespaces(t *testing.T) {
	body := []byte(`{"model":"gpt-5.5","stream":true}`)
	s, upstream, account, c, _ := cpsHTTPFixture(t, body, cpsHTTPStream)
	for _, name := range []string{"cf-ray", "x-forwarded-host", "x-stainless-lang", "sec-ch-ua-platform", "sec-fetch-site", "sec-websocket-key", "x-grok-model-override", "x-xai-token-auth", "proxy-connection", "accept-encoding", "x-request-id", "x-codex-turn-id"} {
		c.Request.Header.Set(name, "downstream-only")
	}
	c.Request.Header.Set("Connection", "X-Hop")
	c.Request.Header.Set("X-Hop", "private")
	c.Request.Header["Sec-Future-Business"] = []string{"one", "two"}
	c.Request.Header.Set("session_id", "alias-session")
	_, err := s.Forward(t.Context(), c, account, body)
	require.NoError(t, err)
	h := upstream.lastReq.Header
	for _, name := range []string{"cf-ray", "x-forwarded-host", "x-stainless-lang", "sec-ch-ua-platform", "sec-fetch-site", "sec-websocket-key", "x-grok-model-override", "x-xai-token-auth", "proxy-connection", "accept-encoding", "x-request-id", "x-codex-turn-id", "session_id", "X-Hop"} {
		require.Empty(t, h.Get(name), name)
	}
	require.Equal(t, []string{"one", "two"}, h.Values("Sec-Future-Business"))
	require.Equal(t, "alias-session", h.Get("session-id"))
}

func TestOpenAICPSHeaderCanonicalSessionDoesNotLeakAlias(t *testing.T) {
	s, _, account, c, _ := cpsHTTPFixture(t, nil, "")
	c.Request.Header.Set("session-id", "canonical")
	c.Request.Header.Set("session_id", "alias")
	h, err := s.buildOpenAICPSHeaders(t.Context(), c, account, "test-token")
	require.NoError(t, err)
	require.Equal(t, "canonical", h.Get("session-id"))
	require.Empty(t, h.Get("session_id"))
}

func TestOpenAICPSWSHeaderLiteUsesFrameMetadataOnly(t *testing.T) {
	s, _, account, c, _ := cpsHTTPFixture(t, nil, "")
	c.Request.Header.Set(openAICPSResponsesLiteHeader, "true")
	c.Request.Header.Set("x-codex-turn-id", "client-turn")
	c.Request.Header.Set("x-responsesapi-include-timing-metrics", "false")
	h, _, err := s.buildOpenAICPSWSHeaders(t.Context(), c, account, "test-token", []byte(`{"model":"gpt-5.5"}`))
	require.NoError(t, err)
	require.Empty(t, h.Get(openAICPSResponsesLiteHeader))
	require.Empty(t, h.Get("x-codex-turn-id"))
	require.Equal(t, "false", h.Get("x-responsesapi-include-timing-metrics"))
	require.Equal(t, openAIWSBetaV2Value, h.Get("OpenAI-Beta"))
}

func TestOpenAICPSHeadersBypassGlobalSub2APIHeaderPolicyAtFinalSend(t *testing.T) {
	body := []byte(`{"model":"gpt-5.5","stream":true,"metadata":{"timezone":"Asia/Shanghai"}}`)
	s, upstream, account, c, _ := cpsHTTPFixture(t, body, cpsHTTPStream)
	s.settingService = &SettingService{settingRepo: &modelQualitySettingsRepo{}, cfg: s.cfg}
	policy := DefaultCodexRequestStrategyPolicy()
	policy.Enabled, policy.Scope = true, CodexRequestStrategyScopeAll
	policy.RegionMode, policy.AccountRoutingOverride, policy.Residency = CodexRequestRegionOverride, "us_cr", "us"
	policy.ComplianceMode = CodexRequestComplianceStrip
	policy.TimeContextMode, policy.Timezone = CodexRequestTimeContextOverride, "UTC"
	_, err := s.settingService.UpdateCodexRequestStrategyPolicy(t.Context(), policy)
	require.NoError(t, err)
	account.Credentials["chatgpt_account_is_fedramp"] = true
	c.Request.Header.Set("x-codex-region", "client-region")
	c.Request.Header.Set("x-openai-account-routing-override", "client-route")
	request, err := s.buildOpenAICPSRequest(t.Context(), c, account, body, "test-token")
	require.NoError(t, err)
	before := request.Header.Clone()
	_, err = s.sendOpenAICPS(request, account)
	require.NoError(t, err)
	require.Equal(t, before, upstream.lastReq.Header, "最终发送层不能套用 sub2api 的全局头部策略")
	require.Empty(t, upstream.lastReq.Header.Get("x-openai-account-routing-override"))
	require.Empty(t, upstream.lastReq.Header.Get("x-openai-internal-codex-residency"))
	require.Equal(t, "client-region", upstream.lastReq.Header.Get("x-codex-region"))
	require.Equal(t, "true", upstream.lastReq.Header.Get("x-openai-fedramp"))
	require.Contains(t, string(cpsDecodeRequest(t, upstream.lastReq)), `"timezone":"Asia/Shanghai"`)
}

func TestOpenAICPSHeaderPooledWSProjectsLiteWithoutHandshakeHeader(t *testing.T) {
	body := []byte(`{"model":"gpt-5.5","stream":true}`)
	s, _, account, c, _ := cpsHTTPFixture(t, body, "")
	s.cfg = cpsWSService(newStagedPassthroughConn()).cfg
	account.Concurrency = 2
	account.Extra["openai_oauth_responses_websockets_v2_mode"] = OpenAIWSIngressModeCtxPool
	c.Request.Header.Set(openAICPSResponsesLiteHeader, "true")
	conn := &cpsHTTPWSStagedConn{newStagedPassthroughConn(), make(chan []byte, 1)}
	dialer := &cpsHeaderRecordingDialer{conn: conn}
	pool := s.getOpenAIWSConnPool()
	defer pool.Close()
	pool.setClientDialerForTest(dialer)
	// 捕获实际写入帧；真实池化发送不能依赖 Lite 握手头。
	frames := make(chan []byte, 1)
	go func() {
		select {
		case payload := <-conn.sent:
			frames <- payload
			conn.Send(`{"type":"response.completed","response":` + cpsHTTPFinal + `}`)
		case <-t.Context().Done():
		}
	}()
	_, err := s.Forward(t.Context(), c, account, body)
	require.NoError(t, err)
	require.Equal(t, "true", gjson.GetBytes(<-frames, "client_metadata."+openAICPSResponsesLiteMetadataKey).String())
	require.Empty(t, dialer.headers.Get(openAICPSResponsesLiteHeader))
	require.NotNil(t, dialer.profile)
	require.Equal(t, tlsfingerprint.CPSCompatibilityProfile("ws").CacheKey(), dialer.profile.CacheKey())
}

func TestOpenAICPSImagesUseReferenceHeadersWithoutResponsesContext(t *testing.T) {
	for _, endpoint := range []string{openAIImagesGenerationsEndpoint, openAIImagesEditsEndpoint} {
		t.Run(endpoint, func(t *testing.T) {
			body := []byte(` {"model":"gpt-image-2","prompt":"draw","future":"raw"} `)
			s, upstream, account, c, _ := cpsHTTPFixture(t, body, "")
			upstream.resp.Header.Set("Content-Type", "application/json")
			upstream.resp.Body = io.NopCloser(strings.NewReader(`{"data":[{"b64_json":"AA=="}]}`))
			for _, name := range []string{"User-Agent", "originator", "version", "Authorization", "Cookie", "session-id", "session_id", "thread-id", "x-client-request-id", "x-codex-turn-state", "x-codex-turn-metadata", "x-codex-routing-hint", "x-codex-beta-features", "Accept-Encoding", "X-Future"} {
				c.Request.Header.Set(name, "client-only")
			}
			c.Request.Header.Set("x-codex-image-turn-id", "image-turn")
			parsed := &OpenAIImagesRequest{Endpoint: endpoint, ContentType: "application/json", Model: "gpt-image-2", N: 1}
			_, err := s.ForwardImages(context.Background(), c, account, body, parsed, "")
			require.NoError(t, err)
			require.Equal(t, body, upstream.lastBody)
			h := upstream.lastReq.Header
			require.Equal(t, "*/*", h.Get("Accept"))
			require.Equal(t, "application/json", h.Get("Content-Type"))
			require.Equal(t, "image-turn", h.Get("x-codex-image-turn-id"))
			require.Equal(t, "0.153.4", h.Get("version"))
			require.Equal(t, "Codex Desktop", h.Get("originator"))
			require.NotContains(t, h.Get("Authorization"), "client-only")
			require.Contains(t, h.Get("User-Agent"), "Codex Desktop/0.153.4")
			for _, name := range []string{"Cookie", "session-id", "session_id", "thread-id", "x-client-request-id", "x-codex-turn-state", "x-codex-turn-metadata", "x-codex-routing-hint", "x-codex-beta-features", "Accept-Encoding", "X-Future"} {
				require.Empty(t, h.Get(name), name)
			}
		})
	}
}
