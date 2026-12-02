package lottery

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

func purchaseHistoryRows() *sqlmock.Rows {
	return sqlmock.NewRows([]string{"id", "user_id", "user_email", "option_id", "count", "cost", "balance_after", "config_version", "created_at"})
}

func TestLotteryPurchasesFiltersAndPagesHistoricalValues(t *testing.T) {
	s, mock, _ := testService(t)
	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM lottery_chance_purchases p LEFT JOIN users u ON u.id=p.user_id WHERE TRUE AND p.user_id=\$1 AND u.email ILIKE \$2`).
		WithArgs(int64(2), "%Alice%").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(3))
	mock.ExpectQuery(`SELECT p.id,p.user_id,COALESCE\(u.email,''\),p.option_id,p.count,p.cost,p.balance_after,p.config_version,p.created_at FROM lottery_chance_purchases p LEFT JOIN users u ON u.id=p.user_id WHERE TRUE AND p.user_id=\$1 AND u.email ILIKE \$2 ORDER BY p.id DESC LIMIT \$3 OFFSET \$4`).
		WithArgs(int64(2), "%Alice%", 2, 2).WillReturnRows(purchaseHistoryRows().AddRow(7, 2, "alice@example.test", "removed-option", 7, "0.00000007", "9.99999993", 3, testTime))
	got, err := s.Purchases(context.Background(), PurchaseListFilter{Page: 2, PageSize: 2, UserID: 2, Search: " Alice "})
	require.NoError(t, err)
	require.Equal(t, int64(3), got.Total)
	require.Equal(t, int64(2), got.Pages)
	require.Equal(t, 2, got.Page)
	require.Equal(t, 2, got.PageSize)
	require.Len(t, got.Items, 1)
	r := got.Items[0]
	require.Equal(t, int64(2), r.UserID)
	require.Equal(t, "alice@example.test", r.UserEmail)
	require.Equal(t, "removed-option", r.OptionID)
	require.Equal(t, 7, r.Count)
	require.InDelta(t, .00000007, r.Cost, 1e-12)
	require.InDelta(t, 9.99999993, r.BalanceAfter, 1e-12)
	require.Equal(t, int64(3), r.ConfigVersion)
	require.Equal(t, testTime, r.CreatedAt)
}

func TestLotteryPurchasesEmptyPageAndPageSizeCap(t *testing.T) {
	s, mock, _ := testService(t)
	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM lottery_chance_purchases`).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectQuery(`SELECT p.id,p.user_id,COALESCE`).WithArgs(100, 0).WillReturnRows(purchaseHistoryRows())
	got, err := s.Purchases(context.Background(), PurchaseListFilter{PageSize: 200})
	require.NoError(t, err)
	require.Equal(t, 1, got.Page)
	require.Equal(t, 100, got.PageSize)
	require.Zero(t, got.Total)
	require.NotNil(t, got.Items)
	require.Empty(t, got.Items)
}

func TestLotteryPurchasesInvalidFilterDoesNotQuery(t *testing.T) {
	for _, filter := range []PurchaseListFilter{{UserID: -1}, {UserID: 9007199254740992}, {Page: 10000001}, {Search: strings.Repeat("a", 255)}} {
		s, _, _ := testService(t)
		_, err := s.Purchases(context.Background(), filter)
		require.Error(t, err)
	}
}

func TestLotteryPurchasesPropagatesDatabaseFailures(t *testing.T) {
	for _, stage := range []string{"count", "query", "scan", "rows"} {
		t.Run(stage, func(t *testing.T) {
			s, mock, _ := testService(t)
			failure := errors.New("purchase history unavailable")
			count := mock.ExpectQuery(`SELECT COUNT\(\*\) FROM lottery_chance_purchases`)
			if stage == "count" {
				count.WillReturnError(failure)
			} else {
				count.WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
				query := mock.ExpectQuery(`SELECT p.id,p.user_id,COALESCE`).WithArgs(20, 0)
				switch stage {
				case "query":
					query.WillReturnError(failure)
				case "scan":
					query.WillReturnRows(purchaseHistoryRows().AddRow(1, 2, "a@example.test", "five", 5, "invalid", 2, 1, testTime))
				case "rows":
					query.WillReturnRows(purchaseHistoryRows().AddRow(1, 2, "a@example.test", "five", 5, 1, 2, 1, testTime).RowError(0, failure))
				}
			}
			got, err := s.Purchases(context.Background(), PurchaseListFilter{})
			require.Error(t, err)
			require.Nil(t, got)
		})
	}
}
