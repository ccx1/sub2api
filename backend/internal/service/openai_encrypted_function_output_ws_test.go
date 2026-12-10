package service

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestEncryptedFunctionOutputWebSocketFailsOver(t *testing.T) {
	for _, event := range []string{
		`{"type":"error","error":{"code":"invalid_encrypted_content","message":"Encrypted function output content could not be decrypted or decoded."}}`,
		`{"type":"response.failed","response":` + encryptedFunctionOutputFailure + `}`,
	} {
		for _, afterOutput := range []bool{false, true} {
			t.Run(event[:20]+fmt.Sprint(afterOutput), func(t *testing.T) {
				conn := &openAIWSCaptureConn{}
				if afterOutput {
					conn.events = append(conn.events, []byte(`{"type":"response.output_text.delta","delta":"partial"}`))
				}
				conn.events = append(conn.events, []byte(event))
				cfg := newOpenAIWSV2TestConfig()
				pool := newOpenAIWSConnPool(cfg)
				pool.setClientDialerForTest(&streamLineageSequenceDialer{conns: []*openAIWSCaptureConn{conn}})
				t.Cleanup(pool.Close)
				svc := &OpenAIGatewayService{cfg: cfg, cache: &stubGatewayCache{}, openaiWSPool: pool,
					openaiWSResolver: NewOpenAIWSProtocolResolver(cfg), toolCorrector: NewCodexToolCorrector()}
				account := newStreamLineageHTTPAccount()
				account.Extra = map[string]any{"responses_websockets_v2_enabled": true}
				c, rec := newNonStreamingFailoverContext(t)
				_, err := svc.Forward(context.Background(), c, account, []byte(`{"model":"gpt-5.1","stream":true,"input":"continue"}`))
				var failure *UpstreamFailoverError
				if afterOutput {
					require.NotErrorAs(t, err, &failure)
					require.Contains(t, rec.Body.String(), "partial")
				} else {
					require.ErrorAs(t, err, &failure)
					require.False(t, failure.RetryableOnSameAccount)
					require.Empty(t, rec.Body.String())
				}
				require.True(t, svc.isOpenAIAccountRequestRuntimeBlocked(account, "gpt-5.1", false))
				conn.mu.Lock()
				defer conn.mu.Unlock()
				require.Len(t, conn.writes, 1)
			})
		}
	}
}

func TestEncryptedFunctionOutputWSHTTPBridgeLaterTurn(t *testing.T) {
	for _, httpError := range []bool{true, false} {
		t.Run(fmt.Sprint(httpError), func(t *testing.T) {
			resp := newStreamLineageSSEResponse(encryptedSSERetryEvent(`{"type":"response.failed","response":` + encryptedFunctionOutputFailure + `}`))
			if httpError {
				resp = newStreamLineageSSEResponse(encryptedFunctionOutputFailure)
				resp.StatusCode = http.StatusBadRequest
				resp.Header.Set("Content-Type", "application/json")
			}
			upstream := &httpUpstreamSequenceRecorder{responses: []*http.Response{resp}}
			svc := newStreamLineageHTTPService(upstream)
			account := newStreamLineageHTTPAccount()
			c, _ := newNonStreamingFailoverContext(t)
			payload := []byte(`{"type":"response.create","model":"gpt-5.1","stream":true,"input":"continue"}`)
			writes := 0
			_, err := svc.proxyOpenAIWSHTTPBridgeTurn(context.Background(), c, account, "synthetic-key",
				payload, len(payload), "gpt-5.1", "", "", "", "", 2, nil, func([]byte) error { writes++; return nil })
			var failure *UpstreamFailoverError
			require.ErrorAs(t, err, &failure)
			require.True(t, failure.IsOpenAIEncryptedFunctionOutput())
			require.Zero(t, writes, "failed second turn must remain replayable")
			require.Equal(t, 1, upstream.callCount)
			require.True(t, svc.isOpenAIAccountRequestRuntimeBlocked(account, "gpt-5.1", false))
		})
	}
}
