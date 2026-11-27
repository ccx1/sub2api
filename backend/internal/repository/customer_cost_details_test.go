//go:build unit

package repository

import (
	"context"
	"database/sql/driver"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestCustomerCostDetailsSQLSerializationRoundTrip(t *testing.T) {
	for _, snapshot := range []*service.CustomerCostDetails{nil, {Version: 1, FreeUltrafast: true, TotalCost: .2, ActualCost: .1, Multiplier: .5}} {
		t.Run(map[bool]string{true: "historical unknown", false: "captured quote"}[snapshot == nil], func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			defer db.Close()
			prepared := prepareUsageLogInsert(&service.UsageLog{UserID: 1, APIKeyID: 2, AccountID: 3, Model: "gpt-6.2-sol", CustomerCostDetails: snapshot, CreatedAt: time.Now().UTC()})
			values := append([]driver.Value{int64(42)}, anySliceToDriverValues(prepared.args)...)
			mock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows(strings.Split(usageLogSelectColumns, ", ")).AddRow(values...))
			rows, err := db.QueryContext(context.Background(), "SELECT "+usageLogSelectColumns+" FROM usage_logs")
			require.NoError(t, err)
			defer rows.Close()
			require.True(t, rows.Next())
			log, err := scanUsageLog(rows)
			require.NoError(t, err)
			require.Equal(t, snapshot, log.CustomerCostDetails)
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}
