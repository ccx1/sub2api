package service

import (
	"context"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"net/http"
	"strings"
	"testing"
	"time"

	coderws "github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type cpsWSHeaderScopeDialer struct {
	conn    *stagedPassthroughConn
	headers http.Header
}

func (d *cpsWSHeaderScopeDialer) DialWithTLS(ctx context.Context, endpoint string, headers http.Header, proxy string, _ *tlsfingerprint.Profile) (openAIWSClientConn, int, http.Header, error) {
	return d.Dial(ctx, endpoint, headers, proxy)
}

func (d *cpsWSHeaderScopeDialer) Dial(_ context.Context, _ string, h http.Header, _ string) (openAIWSClientConn, int, http.Header, error) {
	d.headers = h.Clone()
	return d.conn, http.StatusSwitchingProtocols, http.Header{}, nil
}

func TestOpenAICPSWSFirstWriteUsesAccountScopedHeaderMetadata(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, test := range []struct {
		name      string
		origin    string
		wantState string
	}{
		{name: "unknown"},
		{name: "foreign", origin: "foreign"},
		{name: "expired", origin: "expired"},
		{name: "same-account", origin: "same", wantState: "client-turn-state"},
	} {
		t.Run(test.name, func(t *testing.T) {
			upstream := newStagedPassthroughConn()
			svc, account := cpsWSService(upstream), cpsWSAccount()
			dialer := &cpsWSHeaderScopeDialer{conn: upstream}
			svc.openaiWSPassthroughDialer = dialer
			server, done := startPassthroughLifecycleServerWithHooks(t, t.Context(), svc, account, func(c *gin.Context) *OpenAIWSIngressHooks {
				if test.origin != "" {
					origin := openAICodexTurnStateOrigin{accountID: account.ID, expiresAt: time.Now().Add(time.Hour)}
					if test.origin == "foreign" {
						origin.accountID++
					}
					if test.origin == "expired" {
						origin.expiresAt = time.Now().Add(-time.Hour)
					}
					svc.openaiCodexTurnStateOrigins.Store(openAICodexTurnStateSeed(c), origin)
				}
				return nil
			})
			defer server.Close()
			headers := make(http.Header)
			headers.Set("session-id", "header-scope-session")
			headers.Set(openAICodexTurnStateHeader, "client-turn-state")
			headers.Set(openAICPSResponsesLiteHeader, "true")
			client, _, err := coderws.Dial(t.Context(), "ws"+strings.TrimPrefix(server.URL, "http"), &coderws.DialOptions{HTTPHeader: headers})
			require.NoError(t, err)
			defer client.CloseNow()
			first := []byte(`{"type":"response.create","model":"gpt-5.1","client_metadata":{"custom":"keep"}}`)
			require.NoError(t, client.Write(t.Context(), coderws.MessageText, first))
			forwarded := requirePassthroughUpstreamWrite(t, upstream, 2*time.Second)
			require.Equal(t, test.wantState, dialer.headers.Get(openAICodexTurnStateHeader))
			require.Equal(t, test.wantState, gjson.GetBytes(forwarded, "client_metadata.x-codex-turn-state").String())
			if test.wantState == "" {
				require.False(t, gjson.GetBytes(forwarded, "client_metadata.x-codex-turn-state").Exists())
			}
			require.Equal(t, "true", gjson.GetBytes(forwarded, "client_metadata."+openAICPSResponsesLiteMetadataKey).String())
			require.Equal(t, "keep", gjson.GetBytes(forwarded, "client_metadata.custom").String())
			upstream.Send(`{"type":"response.completed","response":{"id":"scope-response","model":"gpt-5.1","usage":{"input_tokens":1,"output_tokens":1}}}`)
			_, err = readPassthroughLifecycleFrame(t, client, 2*time.Second)
			require.NoError(t, err)
			require.NoError(t, client.Close(coderws.StatusNormalClosure, "done"))
			select {
			case err := <-done:
				require.NoError(t, err)
			case <-time.After(3 * time.Second):
				t.Fatal("CPS scoped first-frame relay did not stop")
			}
		})
	}
}
