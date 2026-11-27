package service

import (
	"context"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
)

type cpsRecoveryHTTPSequence struct {
	replies  []string
	statuses []int
	calls    int
}

func (s *cpsRecoveryHTTPSequence) DoWithTLS(req *http.Request, proxy string, id int64, concurrency int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	return s.Do(req, proxy, id, concurrency)
}

func (s *cpsRecoveryHTTPSequence) Do(*http.Request, string, int64, int) (*http.Response, error) {
	index := s.calls
	s.calls++
	if index >= len(s.replies) {
		index = len(s.replies) - 1
	}
	status := http.StatusOK
	if len(s.statuses) > 0 {
		status = s.statuses[min(index, len(s.statuses)-1)]
	}
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(s.replies[index]))}, nil
}

func TestOpenAICPSPrecommitHTTPRejectionsRequireSafeProof(t *testing.T) {
	for _, payload := range []string{
		`{"error":{"code":"server_error","message":"unknown execution"}}`,
		`{"error":{"code":"flex_unavailable"}}`,
		`{"error":{"code":"server_is_overloaded"},"response":{"output":[{"type":"mcp_call"}]}}`,
		`{"error":{"code":"server_is_overloaded"},"padding":"` + strings.Repeat("x", openAICPSPrecommitMaxBytes) + `"}`,
		`{"error":{"code":"server_is_overloaded"},"truncated":`,
	} {
		body := []byte(`{"model":"gpt-5.5","stream":true}`)
		s, _, a, c, w := cpsHTTPFixture(t, body, "")
		c.Set("api_key", &APIKey{ID: 91})
		u := &cpsRecoveryHTTPSequence{replies: []string{payload}, statuses: []int{503}}
		s.httpUpstream = u
		_, err := s.Forward(t.Context(), c, a, body)
		var failover *UpstreamFailoverError
		require.Error(t, err)
		require.NotErrorAs(t, err, &failover)
		require.Equal(t, 1, u.calls)
		require.Equal(t, payload, w.Body.String())
	}
}

func TestOpenAICPSPrecommitHTTPCapacityRetriesBeforeOutput(t *testing.T) {
	body := []byte(`{"model":"gpt-5.5","stream":true}`)
	s, _, a, c, w := cpsHTTPFixture(t, body, "")
	u := &cpsRecoveryHTTPSequence{replies: []string{`{"error":{"code":"server_is_overloaded"}}`, cpsHTTPStream}, statuses: []int{503, 200}}
	s.httpUpstream = u
	_, err := s.Forward(t.Context(), c, a, body)
	require.NoError(t, err)
	require.Equal(t, 2, u.calls)
	require.Equal(t, cpsHTTPStream, w.Body.String())
}

func TestOpenAICPSPrecommitHTTPAuthProofIsNotClientOutput(t *testing.T) {
	body := []byte(`{"model":"gpt-5.5","stream":true}`)
	s, _, a, c, w := cpsHTTPFixture(t, body, "")
	c.Set("api_key", &APIKey{ID: 91})
	u := &cpsRecoveryHTTPSequence{replies: []string{`{"error":{"code":"token_revoked"}}`}, statuses: []int{401}}
	s.httpUpstream = u
	_, err := s.Forward(t.Context(), c, a, body)
	var failover *UpstreamFailoverError
	require.ErrorAs(t, err, &failover)
	require.Equal(t, 401, failover.StatusCode)
	require.Equal(t, 1, u.calls)
	require.Empty(t, w.Body.String())
}

func TestOpenAICPSPrecommitCapacityRejectionRetriesSameAccountBeforeOutput(t *testing.T) {
	body := []byte(`{"model":"gpt-5.5","stream":true}`)
	s, _, a, c, w := cpsHTTPFixture(t, body, "")
	rejected := "data: {\"type\":\"response.created\",\"response\":{\"id\":\"discard\"}}\n\ndata: {\"type\":\"response.failed\",\"response\":{\"error\":{\"code\":\"server_is_overloaded\"}}}\n\n"
	u := &cpsRecoveryHTTPSequence{replies: []string{rejected, cpsHTTPStream}}
	s.httpUpstream = u
	result, err := s.Forward(t.Context(), c, a, body)
	require.NoError(t, err)
	require.Equal(t, 2, u.calls)
	require.Equal(t, cpsHTTPStream, w.Body.String())
	require.Equal(t, "resp_cps_http", result.ResponseID)
}

func TestOpenAICPSPrecommitNeverReplaysSemanticOutputUnknownFailureOrContinuation(t *testing.T) {
	failed := "data: {\"type\":\"response.failed\",\"response\":{\"error\":{\"code\":\"server_is_overloaded\"}}}\n\n"
	for _, before := range []string{"data: {\"type\":\"response.output_text.delta\",\"delta\":\"seen\"}\n\n", "data: {\"type\":\"response.output_item.added\",\"item\":{\"type\":\"function_call\",\"name\":\"exec\"}}\n\n"} {
		body := []byte(`{"model":"gpt-5.5","stream":true}`)
		s, _, a, c, w := cpsHTTPFixture(t, body, "")
		u := &cpsRecoveryHTTPSequence{replies: []string{before + failed, cpsHTTPStream}}
		s.httpUpstream = u
		_, err := s.Forward(t.Context(), c, a, body)
		require.Error(t, err)
		require.Equal(t, 1, u.calls)
		require.Equal(t, before+failed, w.Body.String())
	}
	require.Nil(t, openAICPSFailureProof([]byte(`{"type":"error","error":{"code":"flex_unavailable"}}`)))
	require.Nil(t, openAICPSFailureProof([]byte(`{"type":"error","error":{"code":"unknown_failure"}}`)))
	require.Nil(t, openAICPSFailureProof([]byte(`{"type":"response.failed","response":{"output":[{"type":"image_generation_call","status":"in_progress"}],"error":{"code":"server_is_overloaded"}}}`)))
}

func TestOpenAICPSPrecommitSemanticVariantsNeverPermitReplay(t *testing.T) {
	for _, payload := range []string{
		`{"type":"response.refusal.done","refusal":"cannot comply"}`,
		`{"type":"response.reasoning_text.done","summary":"reasoning"}`,
		`{"type":"response.image_generation_call.partial_image","partial_image":"AA=="}`,
		`{"type":"response.output_item.done","item":{"type":"image_generation_call"}}`,
		`{"type":"response.output_item.done","item":{"type":"file_search_call"}}`,
		`{"type":"response.future.done","output":{"value":"seen"}}`,
	} {
		scan := &openAICPSPrecommitScan{}
		scan.push([]byte("data: " + payload + "\n\ndata: {\"type\":\"error\",\"error\":{\"code\":\"server_is_overloaded\"}}\n\n"))
		require.True(t, scan.semantic, payload)
		require.Nil(t, scan.proof, payload)
	}
}

func TestOpenAICPSPrecommitGraceAndByteLimitCommitWithoutRecovery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, upstream, a, c, w := cpsHTTPFixture(t, []byte(`{"model":"gpt-5.5","stream":true}`), "")
		reader, writer := io.Pipe()
		upstream.resp.Body = reader
		progress := "data: {\"type\":\"response.created\",\"response\":{\"id\":\"progress\"}}\n\n"
		go func() {
			defer writer.Close()
			io.WriteString(writer, progress)
			time.Sleep(3 * time.Second)
			io.WriteString(writer, cpsHTTPStream)
		}()
		_, err := s.Forward(context.Background(), c, a, []byte(`{"model":"gpt-5.5","stream":true}`))
		require.NoError(t, err)
		require.Equal(t, progress+cpsHTTPStream, w.Body.String())
	})
	s, _, a, c, _ := cpsHTTPFixture(t, nil, "")
	large := "data: {\"type\":\"response.created\",\"padding\":\"" + strings.Repeat("x", openAICPSPrecommitMaxBytes) + "\"}\n\n"
	u := &cpsRecoveryHTTPSequence{replies: []string{large + "data: {\"type\":\"error\",\"error\":{\"code\":\"server_is_overloaded\"}}\n\n"}}
	s.httpUpstream = u
	_, err := s.Forward(t.Context(), c, a, []byte(`{"model":"gpt-5.5","stream":true}`))
	require.Error(t, err)
	require.Equal(t, 1, u.calls)
}

func TestOpenAICPSPrecommitFailedOutputNeverPermitsReplay(t *testing.T) {
	for _, output := range []string{
		`{"type":"file_search_call"}`,
		`{"type":"mcp_call"}`,
		`{"type":"message","content":[{"type":"refusal","refusal":"cannot comply"}]}`,
		`{"type":"reasoning","summary":"already reasoned"}`,
		`{"type":"reasoning","summary":[{"type":"summary_text","text":"reasoned"}]}`,
		`{"type":"message","content":[{"type":"output_audio","transcript":"spoken"}]}`,
	} {
		t.Run(output, func(t *testing.T) {
			failed := `{"type":"response.failed","response":{"error":{"code":"server_is_overloaded"},"output":[` + output + `]}}`
			require.Nil(t, openAICPSFailureProof([]byte(failed)))
			scan := &openAICPSPrecommitScan{}
			scan.push([]byte("data: " + failed + "\n\n"))
			require.True(t, scan.semantic)
			require.Nil(t, scan.proof)
			body := []byte(`{"model":"gpt-5.5","stream":true}`)
			s, _, a, c, w := cpsHTTPFixture(t, body, "")
			u := &cpsRecoveryHTTPSequence{replies: []string{"data: " + failed + "\n\n", cpsHTTPStream}}
			s.httpUpstream = u
			_, err := s.Forward(t.Context(), c, a, body)
			require.Error(t, err)
			require.Equal(t, 1, u.calls)
			require.Contains(t, w.Body.String(), failed)
		})
	}
}
