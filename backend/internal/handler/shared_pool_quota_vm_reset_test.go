//go:build unit

package handler

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestSharedQuotaResetVMSnapshotAvoidsSecondQuery(t *testing.T) {
	h, _, quota, _ := newSharedQuotaTestHandler()
	quota.reset.PostResetQuotaKnown, quota.reset.PostResetQuota = true, quota.usage
	c, w := sharedTestContext(7, "")
	h.ResetQuota(c)
	require.Equal(t, http.StatusOK, w.Code)
	require.Zero(t, quota.queryCalls)
	require.Equal(t, []string{"reset", "recover", "cache"}, quota.sequence)
	require.True(t, gjson.GetBytes(w.Body.Bytes(), "data.cache_refreshed").Bool())
	assertSharedQuotaPrivateFieldsAbsent(t, w.Body.String())
}
