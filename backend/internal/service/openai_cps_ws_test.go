package service

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	coderws "github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func cpsWSAccount() *Account {
	a := ticketTestAccount(801)
	a.Concurrency = 2
	a.Extra = map[string]any{OpenAICPSEnabledExtraKey: true,
		"openai_oauth_responses_websockets_v2_mode": OpenAIWSIngressModeCtxPool}
	a.Extra[OpenAICPSProfileExtraKey] = cpsFixedTestProfile()
	return a
}

func cpsWSService(upstream *stagedPassthroughConn) *OpenAIGatewayService {
	cfg := passthroughLifecycleConfig()
	cfg.Gateway.OpenAIWS.OAuthEnabled = true
	cfg.Gateway.OpenAIWS.IngressInterTurnIdleTimeoutSeconds = 10
	service := newPassthroughLifecycleService(cfg, upstream)
	service.openaiWSPassthroughDialer = &cpsStagedPassthroughDialer{stagedPassthroughDialer: stagedPassthroughDialer{conn: upstream}}
	return service
}

// CPS 默认 compat 画像独立于全局开关，专用假拨号器也必须支持 TLS 契约。
type cpsStagedPassthroughDialer struct {
	stagedPassthroughDialer
	mu       sync.Mutex
	profiles []*tlsfingerprint.Profile
}

func (d *cpsStagedPassthroughDialer) DialWithTLS(ctx context.Context, endpoint string, headers http.Header, proxy string, profile *tlsfingerprint.Profile) (openAIWSClientConn, int, http.Header, error) {
	d.mu.Lock()
	d.profiles = append(d.profiles, profile)
	d.mu.Unlock()
	return d.Dial(ctx, endpoint, headers, proxy)
}

func TestOpenAICPSWSFixtureHonorsDefaultCompatibilityTLS(t *testing.T) {
	upstream := newStagedPassthroughConn()
	service := cpsWSService(upstream)
	require.False(t, service.cfg.Gateway.TLSFingerprint.Enabled)
	connection, status, _, err := service.dialOpenAICPSWSAccountTransport(t.Context(), cpsWSAccount(), http.Header{}, "")
	require.NoError(t, err)
	require.Equal(t, http.StatusSwitchingProtocols, status)
	require.Same(t, upstream, connection)
	dialer := service.openaiWSPassthroughDialer.(*cpsStagedPassthroughDialer)
	dialer.mu.Lock()
	defer dialer.mu.Unlock()
	require.Len(t, dialer.profiles, 1)
	require.NotNil(t, dialer.profiles[0])
	require.Equal(t, tlsfingerprint.CPSCompatibilityProfile("ws").CacheKey(), dialer.profiles[0].CacheKey())
}

func dialCPSLifecycleClient(t *testing.T, server *httptest.Server) *coderws.Conn {
	t.Helper()
	return dialPassthroughLifecycleClientWithPayload(t, server, `{"type":"response.create","model":"gpt-5.1","stream":true}`)
}

func TestOpenAICPSWSNativePreservesFramesAndRunsTurnHooks(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	upstream := newStagedPassthroughConn()
	service := cpsWSService(upstream)
	var mu sync.Mutex
	var calls []string
	results := make(chan *OpenAIForwardResult, 2)
	hooks := &OpenAIWSIngressHooks{
		BeforeRequest:   func(int, []byte, string) error { mu.Lock(); calls = append(calls, "request"); mu.Unlock(); return nil },
		BeforeTurn:      func(int) error { mu.Lock(); calls = append(calls, "turn"); mu.Unlock(); return nil },
		MapRequestModel: func(_ int, model string) (string, error) { return model, nil },
		AfterTurn: func(_ int, result *OpenAIForwardResult, err error) {
			if err == nil {
				results <- result
			}
		},
	}
	server, serverErr := startPassthroughLifecycleServer(t, ctx, service, cpsWSAccount(), hooks)
	defer server.Close()
	first := ` { "type":"response.create", "model":"gpt-5.1", "instructions":"", "stream":true, "store":true, "unknown":{"rank":7}, "tools":[{"type":"function","name":"web_search","parameters":{"type":"object"}}] } `
	client := dialPassthroughLifecycleClientWithPayload(t, server, first)
	defer client.CloseNow()
	firstForwarded := string(requirePassthroughUpstreamWrite(t, upstream, 2*time.Second))
	require.Contains(t, firstForwarded, `"type":"response.create"`)
	require.Contains(t, firstForwarded, `"store":true`)
	response := ` {"type":"response.completed", "response":{"id":"resp_cps_1","model":"gpt-5.1","output":[{"type":"image_generation_call","result":"raw","status":"in_progress"}],"usage":{"input_tokens":10,"output_tokens":2,"input_tokens_details":{"cached_tokens":4}}}} `
	upstream.Send(response)
	got, err := readPassthroughLifecycleFrame(t, client, 2*time.Second)
	require.NoError(t, err)
	require.Equal(t, response, string(got))
	result := <-results
	require.Equal(t, "resp_cps_1", result.ResponseID)
	require.Equal(t, 10, result.Usage.InputTokens)
	require.Equal(t, 4, result.Usage.CacheReadInputTokens)
	second := `{"type":"response.create","model":"gpt-5.1","previous_response_id":"resp_cps_1","client_metadata":{"custom":"untouched"},"unknown2":true}`
	require.NoError(t, client.Write(ctx, coderws.MessageText, []byte(second)))
	secondForwarded := string(requirePassthroughUpstreamWrite(t, upstream, 2*time.Second))
	require.Contains(t, secondForwarded, `"type":"response.create"`)
	require.Contains(t, secondForwarded, `"previous_response_id":"resp_cps_1"`)
	upstream.Send(`{"type":"response.completed","response":{"id":"resp_cps_2","model":"gpt-5.1","usage":{"input_tokens":3,"output_tokens":1}}}`)
	_, err = readPassthroughLifecycleFrame(t, client, 2*time.Second)
	require.NoError(t, err)
	require.Equal(t, "resp_cps_2", (<-results).ResponseID)
	mu.Lock()
	require.Equal(t, []string{"request", "turn", "request", "turn"}, calls)
	mu.Unlock()
	require.NoError(t, client.Close(coderws.StatusNormalClosure, "done"))
	select {
	case err = <-serverErr:
		require.NoError(t, err)
	case <-time.After(3 * time.Second):
		t.Fatal("CPS websocket did not stop after client close")
	}
}

func TestOpenAICPSWSDisconnectNeverReplaysSentRequest(t *testing.T) {
	gin.SetMode(gin.TestMode)
	upstream := newStagedPassthroughConn()
	var settled atomic.Int32
	hooks := &OpenAIWSIngressHooks{AfterTurn: func(_ int, result *OpenAIForwardResult, err error) {
		if result == nil && err != nil {
			settled.Add(1)
		}
	}}
	server, serverErr := startPassthroughLifecycleServer(t, context.Background(), cpsWSService(upstream), cpsWSAccount(), hooks)
	defer server.Close()
	client := dialCPSLifecycleClient(t, server)
	defer client.CloseNow()
	_ = requirePassthroughUpstreamWrite(t, upstream, 2*time.Second)
	upstream.Fail(io.EOF)
	select {
	case err := <-serverErr:
		var failover *UpstreamFailoverError
		require.NotErrorAs(t, err, &failover)
		var closeErr *OpenAIWSClientCloseError
		require.ErrorAs(t, err, &closeErr)
		require.Equal(t, coderws.StatusGoingAway, closeErr.StatusCode())
		require.Equal(t, int32(1), settled.Load())
	case <-time.After(3 * time.Second):
		t.Fatal("CPS websocket ignored a missing terminal event")
	}
	require.Empty(t, upstream.writes)
}

func TestOpenAICPSWSNativeTicketSwitch(t *testing.T) {
	s, a, _ := codexTicketWSFixture(t)
	a.Extra = map[string]any{OpenAICPSEnabledExtraKey: true, OpenAICPSTicketEnabledExtraKey: false}
	ctx := context.Background()
	header, receipt, err := s.buildOpenAICPSWSHeaders(ctx, nil, a, "test-oauth", []byte(`{"type":"response.create","model":"gpt-6-astra"}`))
	require.NoError(t, err)
	require.Nil(t, receipt)
	require.Empty(t, header.Get(openAIWSTurnStateHeader))
	require.Equal(t, "Bearer test-oauth", header.Get("Authorization"))
	require.Equal(t, openAIWSBetaV2Value, header.Get("OpenAI-Beta"))
	a.Extra[OpenAICPSTicketEnabledExtraKey] = true
	header, receipt, err = s.buildOpenAICPSWSHeaders(ctx, nil, a, "test-oauth", []byte(`{"type":"response.create","model":"gpt-6-astra"}`))
	require.NoError(t, err)
	require.NotNil(t, receipt)
	require.NotEmpty(t, header.Get(openAIWSTurnStateHeader))
	require.Equal(t, "Bearer test-oauth", header.Get("Authorization"))
}

func TestOpenAICPSWSPreservesExistingProtocolGates(t *testing.T) {
	cfg := passthroughLifecycleConfig()
	cfg.Gateway.OpenAIWS.OAuthEnabled = true
	a := cpsWSAccount()
	require.Equal(t, OpenAIUpstreamTransportResponsesWebsocketV2, NewOpenAIWSProtocolResolver(cfg).Resolve(a).Transport)
	for _, disable := range []func(){func() { cfg.Gateway.OpenAIWS.Enabled = false },
		func() { cfg.Gateway.OpenAIWS.OAuthEnabled = false }, func() { cfg.Gateway.OpenAIWS.ForceHTTP = true },
		func() { a.Extra["openai_oauth_responses_websockets_v2_mode"] = OpenAIWSIngressModeHTTPBridge }} {
		cfg.Gateway.OpenAIWS.Enabled, cfg.Gateway.OpenAIWS.OAuthEnabled, cfg.Gateway.OpenAIWS.ForceHTTP = true, true, false
		a.Extra["openai_oauth_responses_websockets_v2_mode"] = OpenAIWSIngressModeCtxPool
		disable()
		require.Equal(t, OpenAIUpstreamTransportHTTPSSE, NewOpenAIWSProtocolResolver(cfg).Resolve(a).Transport)
	}
}

type cpsWSRoutePinner struct {
	HTTPUpstream
	cookie, proxy string
	err           error
}

func (p *cpsWSRoutePinner) CodexGatewayPinWSRequest(context.Context, http.Header, string, int64, int) (string, string, func(), error) {
	return p.cookie, p.proxy, func() {}, p.err
}

func TestOpenAICPSWSBorrowedRouteCannotFallBackToDirect(t *testing.T) {
	s := &OpenAIGatewayService{cfg: &config.Config{}, httpUpstream: &cpsWSRoutePinner{cookie: "borrowed-cookie", proxy: "http://borrowed:9000"}}
	a := cpsWSAccount()
	h := http.Header{}
	a.Extra[OpenAICPSTicketEnabledExtraKey] = true
	proxy, anchor, release, err := s.pinOpenAICPSWSRoute(WithAstraBorrowingRequired(context.Background()), a, h, nil, "gpt-6-astra")
	require.NoError(t, err)
	defer release()
	require.Equal(t, "http://borrowed:9000", proxy)
	require.NotNil(t, anchor)
	require.Contains(t, h.Get("Cookie"), "__oailb=borrowed-cookie")
	s.httpUpstream = &cpsWSRoutePinner{}
	_, _, _, err = s.pinOpenAICPSWSRoute(WithAstraBorrowingRequired(context.Background()), a, http.Header{}, nil, "gpt-6-astra")
	require.ErrorIs(t, err, ErrAstraProxyUnavailable)
}
