package handler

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

type lotteryUserStub struct {
	lotteryUserService
	id      int64
	count   int
	key     string
	filter  lottery.ListFilter
	ruleID  string
	version int64
}

func (s *lotteryUserStub) Draw(_ context.Context, id int64, key string, count int) (*lottery.DrawBatch, error) {
	s.id, s.key, s.count = id, key, count
	return &lottery.DrawBatch{ID: "server-batch", Count: count, Results: []lottery.DrawRecord{}}, nil
}

func (s *lotteryUserStub) Records(_ context.Context, id int64, filter lottery.ListFilter) (*lottery.Page[lottery.DrawRecord], error) {
	s.id, s.filter = id, filter
	return &lottery.Page[lottery.DrawRecord]{Items: []lottery.DrawRecord{}, Page: filter.Page, PageSize: filter.PageSize}, nil
}

func (s *lotteryUserStub) ExchangeByRule(_ context.Context, id int64, key, ruleID string, version int64) (*lottery.ExchangeRecord, error) {
	s.id, s.key, s.ruleID, s.version = id, key, ruleID, version
	return &lottery.ExchangeRecord{ID: 23, RuleVersion: version}, nil
}

func TestLotteryExchangePassesChosenFragmentRuleWithoutClientIdentity(t *testing.T) {
	stub := &lotteryUserStub{}
	c, recorder := lotteryTestContext(`{"rule_id":"basic-to-advanced","rule_version":4,"user_id":99,"balance":999}`, true)
	(&LotteryHandler{service: stub}).Exchange(c)
	require.Equal(t, 200, recorder.Code)
	require.Equal(t, int64(7), stub.id)
	require.Equal(t, "basic-to-advanced", stub.ruleID)
	require.Equal(t, int64(4), stub.version)
	require.Equal(t, "original-batch-key", stub.key)
}

func lotteryTestContext(body string, authenticated bool) (*gin.Context, *httptest.ResponseRecorder) {
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest("POST", "/lottery/draw", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Request.Header.Set("Idempotency-Key", "original-batch-key")
	if authenticated {
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 7})
	}
	return c, recorder
}

func TestLotteryHandlerUsesAuthenticatedUserAndOriginalKey(t *testing.T) {
	stub := &lotteryUserStub{}
	h := &LotteryHandler{service: stub}
	c, recorder := lotteryTestContext(`{"count":10,"user_id":99}`, true)
	h.Draw(c)
	require.Equal(t, 200, recorder.Code)
	require.Equal(t, int64(7), stub.id)
	require.Equal(t, 10, stub.count)
	require.Equal(t, "original-batch-key", stub.key)
	require.Contains(t, recorder.Body.String(), "server-batch")
}

func TestLotteryHandlerRejectsUnauthenticatedAndUnsupportedCount(t *testing.T) {
	for _, test := range []struct {
		body   string
		auth   bool
		status int
	}{
		{`{"count":1}`, false, 401}, {`{"count":9}`, true, 400}, {`{"count":0}`, true, 400}, {`{"count":-1}`, true, 400},
	} {
		stub := &lotteryUserStub{}
		c, recorder := lotteryTestContext(test.body, test.auth)
		(&LotteryHandler{service: stub}).Draw(c)
		require.Equal(t, test.status, recorder.Code)
		require.Zero(t, stub.count)
	}
}

func TestLotteryHistoryCannotSelectAnotherUser(t *testing.T) {
	stub := &lotteryUserStub{}
	c, recorder := lotteryTestContext("", true)
	c.Request = httptest.NewRequest("GET", "/lottery/records?user_id=99&page=3&page_size=5&wins_only=true", nil)
	(&LotteryHandler{service: stub}).Records(c)
	require.Equal(t, 200, recorder.Code)
	require.Equal(t, int64(7), stub.id)
	require.Zero(t, stub.filter.UserID)
	require.Equal(t, 3, stub.filter.Page)
	require.Equal(t, 5, stub.filter.PageSize)
	require.True(t, stub.filter.WinsOnly)
}
