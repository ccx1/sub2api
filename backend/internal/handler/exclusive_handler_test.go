package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type exclusiveHandlerRepo struct {
	service.ExclusiveHostingRepository
	activation service.ExclusiveActivationInput
	calls      int
}

func (r *exclusiveHandlerRepo) Settings(context.Context) (*service.ExclusiveHostingSettings, error) {
	return &service.ExclusiveHostingSettings{Enabled: true}, nil
}
func (r *exclusiveHandlerRepo) Activate(_ context.Context, in service.ExclusiveActivationInput) (*service.ExclusiveActivationResult, error) {
	r.activation, r.calls = in, r.calls+1
	return &service.ExclusiveActivationResult{Exclusive: &service.ExclusiveAccountState{Active: true, OwnerUserID: in.UserID}}, nil
}

func exclusiveContext(body, key string, user int64) (*gin.Context, *httptest.ResponseRecorder) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/shared-pool/accounts/17/exclusive/redeem", strings.NewReader(body))
	c.Request.Header.Set("Idempotency-Key", key)
	c.Params = gin.Params{{Key: "id", Value: "17"}}
	if user > 0 {
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: user})
	}
	return c, w
}

func TestExclusiveHandlerUsesAuthenticatedOwnerAndIdempotency(t *testing.T) {
	repo := &exclusiveHandlerRepo{}
	h := &SharedPoolHandler{exclusive: service.NewExclusiveHostingService(repo, nil, nil)}
	c, w := exclusiveContext(`{"code":"fixture-code"}`, "retry-1", 7)
	h.ExclusiveActivate(c)
	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, service.ExclusiveActivationInput{UserID: 7, AccountID: 17, Code: "fixture-code", IdempotencyKey: "retry-1"}, repo.activation)
	for _, tc := range []struct {
		body, key string
		user      int64
		status    int
	}{
		{`{"code":"fixture-code","user_id":99}`, "retry-2", 7, 400},
		{`{"code":"fixture-code"}`, "", 7, 400},
		{`{"code":"fixture-code"}`, "retry-3", 0, 401},
	} {
		c, w = exclusiveContext(tc.body, tc.key, tc.user)
		h.ExclusiveActivate(c)
		require.Equal(t, tc.status, w.Code)
	}
	require.Equal(t, 1, repo.calls)
}
