package admin

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/lottery"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func purchaseHistoryHandler(t *testing.T) (*LotteryHandler, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, mock.ExpectationsWereMet()); _ = db.Close() })
	return NewLotteryHandler(lottery.NewService(nil, db, nil)), mock
}

func purchaseHistoryRequest(h *LotteryHandler, query string, authenticated bool) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest("GET", "/api/v1/admin/lottery/purchases"+query, nil)
	if authenticated {
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 1})
	}
	h.Purchases(c)
	return recorder
}

func TestLotteryAdminPurchasesHTTPQueriesRealService(t *testing.T) {
	h, mock := purchaseHistoryHandler(t)
	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM lottery_chance_purchases`).WithArgs(int64(9), "%EXAMPLE%").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(11))
	mock.ExpectQuery(`SELECT p.id,p.user_id,COALESCE`).WithArgs(int64(9), "%EXAMPLE%", 10, 10).
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "user_email", "option_id", "count", "cost", "balance_after", "config_version", "created_at"}).
			AddRow(13, 9, "owner@example.test", "old-five", 5, ".00000005", "99.99999995", 2, time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)))
	recorder := purchaseHistoryRequest(h, "?page=2&page_size=10&user_id=9&search=EXAMPLE", true)
	require.Equal(t, 200, recorder.Code)
	var body struct {
		Code int                                  `json:"code"`
		Data lottery.Page[lottery.PurchaseRecord] `json:"data"`
	}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &body))
	require.Zero(t, body.Code)
	require.Equal(t, 2, body.Data.Page)
	require.Equal(t, 10, body.Data.PageSize)
	require.Equal(t, int64(11), body.Data.Total)
	require.Equal(t, int64(2), body.Data.Pages)
	require.Len(t, body.Data.Items, 1)
	require.Equal(t, int64(9), body.Data.Items[0].UserID)
	require.Equal(t, "owner@example.test", body.Data.Items[0].UserEmail)
	require.InDelta(t, .00000005, body.Data.Items[0].Cost, 1e-12)
	require.InDelta(t, 99.99999995, body.Data.Items[0].BalanceAfter, 1e-12)
}

func TestLotteryAdminPurchasesRejectsIdentityAndInvalidFiltersBeforeQuery(t *testing.T) {
	h, _ := purchaseHistoryHandler(t)
	require.Equal(t, 401, purchaseHistoryRequest(h, "", false).Code)
	for _, query := range []string{
		"?user_id=0", "?user_id=-1", "?user_id=abc", "?user_id=1.5", "?user_id=9007199254740992",
		"?page=0", "?page=-1", "?page=abc", "?page=10000001", "?page_size=0", "?page_size=101",
		"?search=" + strings.Repeat("a", 255),
	} {
		t.Run(query, func(t *testing.T) { require.Equal(t, 400, purchaseHistoryRequest(h, query, true).Code) })
	}
}

func TestLotteryAdminPurchasesEmptyAndDatabaseFailure(t *testing.T) {
	for _, fail := range []bool{false, true} {
		h, mock := purchaseHistoryHandler(t)
		query := mock.ExpectQuery(`SELECT COUNT\(\*\) FROM lottery_chance_purchases`)
		if fail {
			query.WillReturnError(errors.New("history unavailable"))
			require.Equal(t, 500, purchaseHistoryRequest(h, "", true).Code)
			continue
		}
		query.WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
		mock.ExpectQuery(`SELECT p.id,p.user_id,COALESCE`).WithArgs(20, 0).
			WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "user_email", "option_id", "count", "cost", "balance_after", "config_version", "created_at"}))
		recorder := purchaseHistoryRequest(h, "", true)
		require.Equal(t, 200, recorder.Code)
		require.Contains(t, recorder.Body.String(), `"items":[]`)
		require.Contains(t, recorder.Body.String(), `"total":0`)
	}
}
