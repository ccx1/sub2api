package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOpenAICPSHTTPBodySignalKeepsOriginalResponsesPath(t *testing.T) {
	for _, path := range []string{"/v1/responses", "/openai/v1/responses", "/responses", "/backend-api/codex/responses"} {
		t.Run(path, func(t *testing.T) {
			body := []byte(` {"model":"gpt-5.5","stream":false,"input":[{"type":"compaction_trigger"}],"unknown":"same"} `)
			s, upstream, account, c, w := cpsHTTPFixture(t, body, cpsHTTPStream, path)
			// 普通账号的前置兼容步骤会提升路径并剔除 stream；CPS 不能继承它。
			c.Request.URL.Path = path + "/compact"
			result, err := s.Forward(c.Request.Context(), c, account, []byte(`{"model":"gpt-5.5","input":[]}`))
			require.NoError(t, err)
			require.Equal(t, chatgptCodexURL, upstream.lastReq.URL.String())
			require.Equal(t, "text/event-stream", upstream.lastReq.Header.Get("Accept"))
			forwarded := cpsDecodeRequest(t, upstream.lastReq)
			require.Contains(t, string(forwarded), `"stream":true`)
			require.Contains(t, string(forwarded), `"store":false`)
			require.Contains(t, string(forwarded), `"input":[{"type":"compaction_trigger"}]`)
			require.Contains(t, upstream.lastReq.Header.Get("x-codex-beta-features"), "remote_compaction_v2")
			require.False(t, result.Stream)
			require.Equal(t, cpsHTTPFinal, w.Body.String())
			require.Equal(t, path+"/compact", c.Request.URL.Path, "每次尝试结束不能污染普通账号的兼容路径")
		})
	}
}

func TestOpenAICPSHTTPExplicitCompactKeepsPathAndOriginalBody(t *testing.T) {
	body := []byte(`{"model":"gpt-5.5","input":[],"unknown":"same"}`)
	s, upstream, account, c, _ := cpsHTTPFixture(t, body, cpsHTTPFinal, "/v1/responses/compact")
	upstream.resp.Header.Set("Content-Type", "application/json")
	s.cfg.Gateway.OpenAIFirstOutputTimeoutSeconds = 1
	_, err := s.Forward(c.Request.Context(), c, account, body)
	require.NoError(t, err)
	require.Equal(t, chatgptCodexURL+"/compact", upstream.lastReq.URL.String())
	normalized, normalizeErr := normalizeOpenAICPSBody(body)
	require.NoError(t, normalizeErr)
	normalized, normalizeErr = s.scopeOpenAICPSBody(c, account, normalized)
	require.NoError(t, normalizeErr)
	require.Equal(t, normalized, cpsDecodeRequest(t, upstream.lastReq))
	require.Equal(t, "application/json", upstream.lastReq.Header.Get("Accept"))
	require.Zero(t, s.openAICPSFirstOutputTimeout(c, body))
}

func TestOpenAICPSBodySignalSchedulingIgnoresLegacyCompactCapability(t *testing.T) {
	body := []byte(`{"model":"gpt-5.5","stream":false,"input":[{"type":"compaction_trigger"}]}`)
	s, _, account, c, _ := cpsHTTPFixture(t, body, "")
	account.Extra["openai_compact_supported"] = false
	account.Extra["openai_compact_mode"] = "off"
	// 使用仍受订阅账号支持的模型，隔离 legacy compact 能力这一受测条件。
	account.Credentials["model_mapping"] = map[string]any{"gpt-5.4": "gpt-5.4"}
	ctx := c.Request.Context()
	scoped := openAICPSAccountForContext(ctx, account)
	require.True(t, scoped.openaiCPSRawResponses)
	require.Equal(t, 2, openAICompactSupportTier(scoped), "实际出站为 Responses，不能按 legacy compact 能力排除")
	require.Zero(t, openAICompactSupportTier(account), "原账号与其他请求不受影响")
	account.Status, account.Schedulable = StatusActive, true
	s.accountRepo = schedulerTestOpenAIAccountRepo{accounts: []Account{*account}}
	selected := s.resolveFreshSchedulableOpenAIAccountBeforeProfit(ctx, account, nil, PlatformOpenAI, "gpt-5.4", true, OpenAIEndpointCapabilityResponses)
	require.NotNil(t, selected)
	require.True(t, selected.openaiCPSRawResponses)
	require.Equal(t, openAITurnRouteFingerprint(account), openAITurnRouteFingerprint(selected))
	require.False(t, account.openaiCPSRawResponses, "请求标记不能污染源账号")
}

func TestOpenAICPSBodySignalKeepsBorrowedRouteAndImageExclusion(t *testing.T) {
	s, repo, account := astraSchedulingProxyFixture()
	account.Extra[OpenAICPSEnabledExtraKey] = true
	account.Extra[OpenAICPSTicketEnabledExtraKey] = true
	body := []byte(`{"model":"gpt-6-astra","stream":false,"input":[{"type":"compaction_trigger"}]}`)
	_, _, _, c, _ := cpsHTTPFixture(t, body, "")
	ctx := withAstraSchedulingProxyRequest(c.Request.Context(), "gpt-6-astra", false)
	selected, err := s.hydrateSelectedAccount(ctx, account)
	require.NoError(t, err)
	require.True(t, selected.astraBorrowingRequired)
	require.Nil(t, selected.Proxy)
	require.Zero(t, repo.calls)
	account.Extra[OpenAICPSTicketEnabledExtraKey] = false
	require.False(t, s.astraSchedulingUsesBorrowedProxy(ctx, account, astraSchedulingProxyRequest{model: "gpt-6-astra", allowed: false}))
	imageCtx := withOpenAICPSImagesScope(ctx)
	image := openAICPSAccountForContext(imageCtx, account)
	require.True(t, image.IsOpenAICPSModeEnabled())
	require.True(t, openAICPSUsesRawResponses(imageCtx, image))
}
