//go:build unit

package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

// 保留真实 HTTP 客户端、序列化与错误处理，只把固定供应商地址路由到隔离 HTTPS 服务。
func TestResendSavedProviderUsesRealHTTPAndNeverRetriesOrFallsBack(t *testing.T) {
	for _, tc := range []struct {
		status int
		want   string
	}{
		{http.StatusCreated, ""},
		{http.StatusUnauthorized, "authentication or permission"},
		{http.StatusTooManyRequests, "rate limit"},
		{http.StatusUnprocessableEntity, "rejected"},
		{http.StatusServiceUnavailable, "unavailable"},
		{http.StatusTemporaryRedirect, "request failed"},
	} {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			smtp := startNotificationEmailTestSMTPServer(t)
			settings := newNotificationEmailMemorySettingRepo()
			values := smtp.settings()
			values[SettingKeyEmailProvider] = EmailProviderResend
			values[SettingKeyResendAPIKey] = "encrypted:re_loopback_fixture"
			require.NoError(t, settings.SetMultiple(context.Background(), values))
			var calls atomic.Int32
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				calls.Add(1)
				require.Equal(t, "/emails", req.URL.Path)
				require.Equal(t, http.MethodPost, req.Method)
				require.Equal(t, "Bearer re_loopback_fixture", req.Header.Get("Authorization"))
				var payload resendSendEmailRequest
				require.NoError(t, json.NewDecoder(req.Body).Decode(&payload))
				require.Equal(t, []string{"user@example.net"}, payload.To)
				require.Equal(t, "<p>Body</p>", payload.HTML)
				w.Header().Set("Location", "/redirected")
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(`{"detail":"private-provider-body"}`))
			}))
			defer server.Close()
			target, err := url.Parse(server.URL)
			require.NoError(t, err)
			svc := ProvideEmailService(settings, nil, resendTestEncryptor{})
			svc.SetResendHTTPTransport(resendRoundTripperFunc(func(req *http.Request) (*http.Response, error) {
				require.Equal(t, resendSendEmailEndpoint, req.URL.String())
				clone := req.Clone(req.Context())
				clone.URL.Scheme, clone.URL.Host = target.Scheme, target.Host
				return server.Client().Transport.RoundTrip(clone)
			}))
			err = svc.SendEmail(context.Background(), "user@example.net", "Subject", "<p>Body</p>")
			if tc.want == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tc.want)
				require.NotContains(t, err.Error(), "private-provider-body")
				require.NotContains(t, err.Error(), "re_loopback_fixture")
			}
			require.EqualValues(t, 1, calls.Load())
			require.Zero(t, smtp.messageCount())
		})
	}
}
