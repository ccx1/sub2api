//go:build unit

package admin

import (
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestAccountOpsRefreshHandlerRejectsInvalidIDsBeforeCollection(t *testing.T) {
	h := NewAccountHandler(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	r := gin.New()
	r.POST("/account-ops/accounts/:id/balance/refresh", h.RefreshAccountOpsBalance)
	for _, id := range []string{"0", "-1", "invalid", "9223372036854775808"} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("POST", "/account-ops/accounts/"+id+"/balance/refresh", nil))
		require.Equal(t, 400, w.Code)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("POST", "/account-ops/accounts/1/balance/refresh", nil))
	require.Equal(t, 503, w.Code)
}
