package service

import (
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAstraStateProbePreservesStructuredFailuresAcrossBothShots(t *testing.T) {
	for _, tc := range []struct {
		name, payload, failure, reason string
	}{
		{"auth", `{"type":"response.failed","response":{"status":"failed","error":{"code":"invalid_api_key","message":"Credential rejected"}}}`, OpenAICodexStateFailureAccountError, "target_probe_auth_failed"},
		{"rate", `{"type":"error","code":"rate_limit_exceeded","message":"Try later"}`, OpenAICodexStateFailureRateLimited, "target_probe_rate_limited"},
		{"quota", `{"type":"response.incomplete","response":{"status":"incomplete","error":{"type":"insufficient_quota","message":"Quota exhausted"}}}`, "quota_exhausted", "target_probe_quota_exhausted"},
		{"unsupported", `{"type":"error","error":{"code":"model_not_supported","message":"Unavailable"}}`, OpenAICodexStateFailureModelUnsupported, "target_probe_unsupported"},
	} {
		for _, continuation := range []bool{false, true} {
			phase := "mint"
			if continuation {
				phase = "continue"
			}
			t.Run(tc.name+"/"+phase, func(t *testing.T) {
				replies := []stateProbeReply{}
				if continuation {
					replies = append(replies, stateProbeMint("first-ticket"))
				}
				replies = append(replies, stateProbeReply{status: http.StatusOK, state: "new-ticket", body: "data: " + tc.payload + "\n\n"})
				result, calls := runAstraFailureRouteProbe(t, replies)
				require.Equal(t, OpenAICodexStateInconclusive, result.Verdict)
				require.Equal(t, tc.failure, result.Failure)
				require.Equal(t, tc.reason, AstraProbeFailureReason(result))
				require.True(t, AstraProbeFailureNonRetryable(AstraProbeFailureReason(result)))
				require.Equal(t, continuation, result.Minted)
				require.False(t, result.NewTicket, "failed continuation must not become a degraded verdict")
				require.Equal(t, len(replies), calls)
				if tc.name == "quota" {
					require.Equal(t, "Quota exhausted", result.Detail, "public detail remains a sanitized message")
				}
			})
		}
	}
}

func runAstraFailureRouteProbe(t *testing.T, replies []stateProbeReply) (*OpenAICodexStateProbeResult, int) {
	t.Helper()
	upstream := &stateProbeUpstream{replies: replies}
	template, err := http.NewRequestWithContext(t.Context(), http.MethodPost, chatgptCodexURL, nil)
	require.NoError(t, err)
	template.Header.Set("Cookie", "__oailb=oai-route")
	result := ProbeOpenAICodexStateRoute(t.Context(), upstream, template, "", 7, 1, nil)
	return result, len(upstream.calls)
}

func TestAstraStateProbeKeepsUnclassifiedFailuresRetryable(t *testing.T) {
	for name, reply := range map[string]stateProbeReply{
		"network": {err: errors.New("proxy authentication_error insufficient_quota")},
		"stream":  {status: http.StatusOK, state: "ticket", body: stateProbeFailedStream},
		"broken":  {status: http.StatusOK, state: "ticket", body: "data: {broken}\n\n"},
	} {
		t.Run(name, func(t *testing.T) {
			result, _ := runAstraFailureRouteProbe(t, []stateProbeReply{reply})
			require.Equal(t, OpenAICodexStateInconclusive, result.Verdict)
			require.Equal(t, "target_probe_failed", AstraProbeFailureReason(result))
			require.False(t, AstraProbeFailureNonRetryable(AstraProbeFailureReason(result)))
		})
	}
}

func TestAstraStateProbeIgnoresFailureWordsInSuccessfulOutput(t *testing.T) {
	body := "data: {\"type\":\"response.output_text.delta\",\"delta\":\"insufficient_quota authentication_error model_not_supported\"}\n\n" + stateProbeCompletedStream
	mint := stateProbeMint("first-ticket")
	mint.body = body
	result, calls := runAstraFailureRouteProbe(t, []stateProbeReply{mint, {status: http.StatusOK, body: body}})
	require.Equal(t, 2, calls)
	require.Equal(t, OpenAICodexStateHealthy, result.Verdict)
	require.Empty(t, result.Failure)
	require.Empty(t, AstraProbeFailureReason(result))
}
