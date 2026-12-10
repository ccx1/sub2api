package admin

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type userLiveRPMStub struct {
	service.AdminService
	counts map[int64]int
	err    error
}

func (s *userLiveRPMStub) GetUserRPMBatchForDisplay(context.Context, []int64) (map[int64]int, error) {
	return s.counts, s.err
}

func TestUserLiveUsageIndependentMetricsAndStaleFallback(t *testing.T) {
	userDisplayCache.Lock()
	userDisplayCache.entries = map[int64]userDisplaySnapshot{}
	userDisplayCache.Unlock()
	rpm := &userLiveRPMStub{counts: map[int64]int{17: 7}}
	h := &UserHandler{adminService: rpm}
	request := func() string {
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		c.Request = httptest.NewRequest("GET", "/?user_ids=17", nil)
		h.GetLiveUsage(c)
		require.Equal(t, 200, recorder.Code)
		return recorder.Body.String()
	}
	body := request()
	require.Equal(t, int64(7), gjson.Get(body, "data.snapshots.17.rpm.value").Int())
	require.False(t, gjson.Get(body, "data.snapshots.17.rpm.stale").Bool())
	require.Equal(t, gjson.Null, gjson.Get(body, "data.snapshots.17.concurrency.value").Type)
	require.True(t, gjson.Get(body, "data.snapshots.17.concurrency.stale").Bool())
	rpm.err = errors.New("synthetic timeout")
	body = request()
	require.Equal(t, int64(7), gjson.Get(body, "data.snapshots.17.rpm.value").Int())
	require.True(t, gjson.Get(body, "data.snapshots.17.rpm.stale").Bool())
}
func TestUserLiveUsageIDsAreBounded(t *testing.T) {
	for _, raw := range []string{"", "0", "1,1", "a", "-1"} {
		_, err := parseUserDisplayIDs(raw)
		require.Error(t, err)
	}
	ids, err := parseUserDisplayIDs("1,2")
	require.NoError(t, err)
	require.Equal(t, []int64{1, 2}, ids)
}
