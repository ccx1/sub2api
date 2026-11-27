//go:build unit

package middleware

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// 真实认证链 + 真实模板应用 + loopback HTTP，客户端同名头不能伪造认证后的身份。
func TestAuthenticatedHeaderOverrideIdentityReachesHTTPUpstream(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, google := range []bool{false, true} {
		t.Run(map[bool]string{false: "standard", true: "google"}[google], func(t *testing.T) {
			var calls atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				_, _ = io.WriteString(w, r.Header.Get("X-Reported-Identity"))
			}))
			defer upstream.Close()
			group := &service.Group{ID: 9, Name: "test", Platform: service.PlatformAnthropic, Status: service.StatusActive, Hydrated: true}
			key := &service.APIKey{ID: 31, UserID: 7, Key: "test-identity-key", Status: service.StatusActive,
				User: &service.User{ID: 7, Status: service.StatusActive, Balance: 10}, GroupID: &group.ID, Group: group}
			repo := &stubApiKeyRepo{getByKey: func(_ context.Context, supplied string) (*service.APIKey, error) {
				if supplied != key.Key {
					return nil, service.ErrAPIKeyNotFound
				}
				copy := *key
				return &copy, nil
			}}
			cfg := &config.Config{RunMode: config.RunModeSimple}
			svc := service.NewAPIKeyService(repo, nil, nil, nil, nil, nil, cfg)
			account := &service.Account{ID: 42, Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey,
				Credentials: map[string]any{"header_override_enabled": true, "header_overrides": map[string]any{
					"x-reported-identity": "u={{user_id}};k={{api_key_id}};g={{group_id}};r={{request_id}}",
				}}}
			router := gin.New()
			if google {
				router.Use(APIKeyAuthWithSubscriptionGoogle(svc, nil, cfg))
			} else {
				router.Use(gin.HandlerFunc(NewAPIKeyAuthMiddleware(svc, nil, cfg)))
			}
			router.GET("/forward", func(c *gin.Context) {
				req, err := http.NewRequestWithContext(c.Request.Context(), http.MethodGet, upstream.URL, nil)
				if err != nil {
					c.AbortWithStatus(http.StatusInternalServerError)
					return
				}
				req.Header.Set("X-Reported-Identity", c.GetHeader("X-Reported-Identity"))
				account.ApplyHeaderOverrides(req.Context(), req.Header)
				response, err := upstream.Client().Do(req)
				if err != nil {
					c.AbortWithStatus(http.StatusBadGateway)
					return
				}
				defer response.Body.Close()
				c.Status(response.StatusCode)
				_, _ = io.Copy(c.Writer, response.Body)
			})
			for _, valid := range []bool{true, false} {
				req := httptest.NewRequest(http.MethodGet, "/forward?user_id=999", nil)
				ctx := context.WithValue(req.Context(), ctxkey.RequestID, "req;u=999")
				req = req.WithContext(ctx)
				supplied := key.Key
				if !valid {
					supplied = "unknown-key"
				}
				req.Header.Set("x-api-key", supplied)
				req.Header.Set("x-goog-api-key", supplied)
				req.Header.Set("X-Reported-Identity", "u=999;k=999;g=999")
				response := httptest.NewRecorder()
				router.ServeHTTP(response, req)
				if valid {
					require.Equal(t, http.StatusOK, response.Code, response.Body.String())
					require.Equal(t, "u=7;k=31;g=9;r=req_u_999", strings.TrimSpace(response.Body.String()))
				} else {
					require.Equal(t, http.StatusUnauthorized, response.Code)
				}
			}
			require.EqualValues(t, 1, calls.Load(), "invalid credentials must not reach the upstream")
		})
	}
}
