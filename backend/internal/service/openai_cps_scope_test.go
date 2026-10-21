package service

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOpenAICPSChatAndImageRequestScope(t *testing.T) {
	for _, test := range []struct {
		name string
		body string
		cps  bool
	}{
		{"chat", `{"model":"gpt-5.5","input":"hello"}`, true},
		{"image_input_analysis", `{"model":"gpt-5.5","input":[{"type":"message","content":[{"type":"input_image","image_url":"opaque"}]}]}`, true},
		{"passive_namespace", `{"model":"gpt-5.5","tools":[{"type":"namespace","name":"image_gen","tools":[]}]}`, true},
		{"passive_lite_tools", `{"model":"gpt-5.5","input":[{"type":"additional_tools","tools":[{"type":"namespace","name":"image_gen","tools":[]}]}]}`, true},
		{"image_model", `{"model":"gpt-image-2"}`, true},
		{"native_image_tool", `{"model":"gpt-5.5","tools":[{"type":"image_generation","model":"gpt-image-2"}]}`, true},
		{"explicit_image_choice", `{"model":"gpt-5.5","tool_choice":{"type":"function","namespace":"image_gen","name":"imagegen"}}`, true},
		{"actual_image_tool_call", `{"model":"gpt-5.5","input":[{"type":"function_call","namespace":"image_gen","name":"imagegen"}]}`, true},
		{"session_image_tool", `{"type":"session.update","session":{"model":"gpt-5.5","tools":[{"type":"image_generation"}]}}`, true},
		{"image_item", `{"type":"conversation.item.create","item":{"type":"function_call","name":"image_gen.imagegen"}}`, true},
		{"completed_image_history", `{"model":"gpt-5.5","input":[{"type":"image_generation_call","status":"completed","result":"opaque"},{"type":"message","role":"user","content":"explain"}]}`, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			account := cpsWSAccount()
			account.Extra[OpenAICPSTicketEnabledExtraKey] = true
			before, err := json.Marshal(account.Extra)
			require.NoError(t, err)
			ctx := WithOpenAICPSRequestScope(context.Background(), []byte(test.body))
			scoped := openAICPSAccountForContext(ctx, account)
			require.Equal(t, test.cps, scoped.IsOpenAICPSModeEnabled())
			require.Equal(t, test.cps, scoped.IsOpenAICPSCodexTicketEnabled())
			require.True(t, account.IsOpenAICPSModeEnabled(), "请求分流不能改变账号开关")
			after, err := json.Marshal(account.Extra)
			require.NoError(t, err)
			require.Equal(t, before, after)
			require.Equal(t, openAITurnRouteFingerprint(account), openAITurnRouteFingerprint(scoped))
		})
	}
}

func TestOpenAICPSWSImageTurnKeepsRequestedModel(t *testing.T) {
	r := newCPSWSAccountingRuntime()
	r.account.Credentials["model_mapping"] = map[string]any{"draw-alias": "gpt-image-2"}
	require.NoError(t, r.checkRequest(2, []byte(`{"type":"response.create","model":"draw-alias"}`), "draw-alias"))
	require.NoError(t, r.acceptFrame([]byte(`{"type":"session.update","session":{"model":"draw-alias"}}`)))
	require.Equal(t, "draw-alias", r.meta.sessionRequestModel)
}

func TestOpenAICPSImageAliasKeepsCPSOriginalModel(t *testing.T) {
	account := cpsWSAccount()
	account.Credentials["model_mapping"] = map[string]any{"draw-alias": "gpt-image-2"}
	ctx := WithOpenAICPSRequestScope(t.Context(), []byte(`{"model":"draw-alias"}`))
	scoped := openAICPSAccountForContext(ctx, account)
	require.True(t, scoped.IsOpenAICPSModeEnabled())
	require.Equal(t, "draw-alias", resolveOpenAIAccountUpstreamModelForRequest(scoped, "draw-alias", false))
	require.True(t, account.IsOpenAICPSModeEnabled())
}

func TestOpenAICPSImageScopeSurvivesAuthoritativeAccountRefresh(t *testing.T) {
	selected := cpsWSAccount()
	selected = openAICPSAccountForContext(withOpenAICPSImagesScope(t.Context()), selected)
	latest := cpsWSAccount()
	svc := &OpenAIGatewayService{accountRepo: &turnAdmissionRepo{account: latest}}
	admitted, err := svc.admitOpenAITurn(t.Context(), nil, selected, "gpt-image-2")
	require.NoError(t, err)
	require.True(t, admitted.IsOpenAICPSModeEnabled())
	require.True(t, latest.IsOpenAICPSModeEnabled(), "权威快照不能被请求标记污染")
}
