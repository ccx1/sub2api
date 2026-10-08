//go:build unit

package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type exclusiveFilterRepo struct {
	service.SharedPoolRepository
	ctx context.Context
}

func (r *exclusiveFilterRepo) ListSharedAccounts(ctx context.Context, _ int64, _, _ int) ([]service.SharedPoolAccountRecord, int64, error) {
	r.ctx = ctx
	return nil, 0, service.ErrSharedPoolAccountNotFound
}

func TestExclusiveAdminIdentityFilterValidationAndForwarding(t *testing.T) {
	for _, tc := range []struct {
		query   string
		missing bool
		status  int
	}{
		{"?search=fixture&identity_missing=true", true, http.StatusNotFound},
		{"?search=fixture&identity_missing=false", false, http.StatusNotFound},
		{"?search=fixture", false, http.StatusNotFound},
		{"?search=fixture&identity_missing=invalid", false, http.StatusBadRequest},
	} {
		t.Run(tc.query, func(t *testing.T) {
			repo := &exclusiveFilterRepo{}
			h := &SharedPoolHandler{pool: service.NewSharedPoolService(repo, nil, nil, nil, nil, nil, nil)}
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodGet, "/admin/shared-pool/accounts"+tc.query, nil)
			h.AdminAccounts(c)
			require.Equal(t, tc.status, w.Code)
			if tc.status == http.StatusBadRequest {
				require.Nil(t, repo.ctx)
				return
			}
			require.Equal(t, "fixture", service.SharedPoolSearch(repo.ctx))
			require.Equal(t, tc.missing, service.SharedPoolIdentityMissing(repo.ctx))
		})
	}
}
