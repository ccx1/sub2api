package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestKeyReadAuthoritativeStateAndBillingException(t *testing.T) {
	for _, tc := range []struct {
		name, path string
		fresh      func(*service.APIKey) *service.APIKey
		want       int
	}{
		{"records balance zero", gatewayUsageRecordsPath, func(k *service.APIKey) *service.APIKey {
			k.User.Balance = 0
			k.Status = service.StatusAPIKeyQuotaExhausted
			return k
		}, 200},
		{"records expired", gatewayUsageRecordsPath, func(k *service.APIKey) *service.APIKey {
			v := time.Now().Add(-time.Hour)
			k.ExpiresAt = &v
			k.Status = service.StatusAPIKeyExpired
			return k
		}, 200},
		{"health expired", gatewayGroupHealthPath, func(k *service.APIKey) *service.APIKey {
			v := time.Now().Add(-time.Hour)
			k.ExpiresAt = &v
			k.Status = service.StatusAPIKeyExpired
			return k
		}, 403},
		{"revoked", gatewayUsageRecordsPath, func(*service.APIKey) *service.APIKey { return nil }, 401},
		{"disabled", gatewayUsageRecordsPath, func(k *service.APIKey) *service.APIKey { k.Status = service.StatusDisabled; return k }, 401},
		{"other owner", gatewayUsageRecordsPath, func(k *service.APIKey) *service.APIKey { k.UserID = 9; return k }, 401},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			repo := &stubApiKeyRepo{getByKey: func(context.Context, string) (*service.APIKey, error) {
				calls++
				group := &service.Group{ID: 42, Platform: service.PlatformOpenAI, Status: service.StatusActive, Hydrated: true}
				key := &service.APIKey{ID: 5, UserID: 7, Key: "synthetic", Status: service.StatusActive, GroupID: &group.ID, Group: group, User: &service.User{ID: 7, Role: service.RoleUser, Status: service.StatusActive, Balance: 10, Concurrency: 3}}
				if calls > 1 {
					key = tc.fresh(key)
					if key == nil {
						return nil, service.ErrAPIKeyNotFound
					}
				}
				return key, nil
			}}
			cfg := &config.Config{RunMode: config.RunModeStandard}
			keys := service.NewAPIKeyService(repo, nil, nil, nil, nil, nil, cfg)
			r := gin.New()
			r.Use(gin.HandlerFunc(NewAPIKeyAuthMiddleware(keys, nil, cfg)))
			r.GET(tc.path, func(c *gin.Context) {
				key, ok := GetAPIKeyFromContext(c)
				require.True(t, ok)
				require.Equal(t, int64(7), key.UserID)
				c.Status(200)
			})
			w := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodGet, tc.path, nil)
			request.Header.Set("Authorization", "Bearer synthetic")
			r.ServeHTTP(w, request)
			require.Equal(t, tc.want, w.Code, w.Body.String())
			require.GreaterOrEqual(t, calls, 2, "authoritative check must bypass initial cache")
		})
	}
}
