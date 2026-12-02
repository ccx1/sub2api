package admin

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/lottery"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type lotteryGrantStub struct {
	lotteryAdminService
	actor int64
	key   string
	input lottery.GrantRequest
}

func (s *lotteryGrantStub) GrantChances(_ context.Context, actor int64, key string, input lottery.GrantRequest) (*lottery.GrantRecord, error) {
	s.actor, s.key, s.input = actor, key, input
	return &lottery.GrantRecord{ID: 3, UserID: input.UserID, Count: input.Count, OperatorID: actor}, nil
}

func TestLotteryAdminGrantUsesServerActor(t *testing.T) {
	stub := &lotteryGrantStub{}
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest("POST", "/admin/lottery/grants", strings.NewReader(`{"user_id":9,"count":150,"reason":"补偿","operator_id":99}`))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Request.Header.Set("Idempotency-Key", "grant-operation")
	c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 1})
	(&LotteryHandler{service: stub}).Grant(c)
	require.Equal(t, 200, recorder.Code)
	require.Equal(t, int64(1), stub.actor)
	require.Equal(t, int64(9), stub.input.UserID)
	require.Equal(t, int64(150), stub.input.Count)
	require.Equal(t, "grant-operation", stub.key)
}
