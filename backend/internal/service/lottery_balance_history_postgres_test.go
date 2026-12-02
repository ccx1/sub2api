package service

import (
	"database/sql"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func seedLotteryBalanceHistory(t *testing.T, db *sql.DB) {
	t.Helper()
	_, err := db.Exec(`INSERT INTO lottery_operations(id,kind,actor_id,key_hash,request_hash) VALUES
		('history-draw','draw',2,'history-draw','history'),
		('history-cash','exchange',2,'history-cash','history'),
		('history-fragments','exchange',2,'history-fragments','history'),
		('history-pending','exchange',2,'history-pending','history');
	INSERT INTO lottery_draws(id,batch_id,ordinal,user_id,masked_account,prize,won,status,config_version,drawn_at,fulfilled_at) VALUES
		(11,'history-draw',0,2,'o***@e***.test','{"type":"balance","name":"历史余额奖励","amount":0.12345678}',true,'fulfilled',1,'2026-01-01T01:02:03.123456Z','2026-01-03T04:05:06.234567Z'),
		(12,'history-draw',1,2,'o***@e***.test','{"type":"balance","amount":2}',true,'pending',1,'2026-01-01T01:02:03Z',NULL),
		(13,'history-draw',2,2,'o***@e***.test','{"type":"none"}',false,'none',1,'2026-01-01T01:02:03Z',NULL),
		(14,'history-draw',3,2,'o***@e***.test','{"type":"fragment","fragment_count":20}',true,'fulfilled',1,'2026-01-01T01:02:03Z',NULL);
	INSERT INTO lottery_exchanges(id,operation_id,user_id,masked_account,fragments,balance,rule_version,status,created_at,reward_type,target_fragment_id,target_fragment_count,source_fragment_name) VALUES
		(21,'history-cash',2,'o***@e***.test',20,1.23456789,1,'fulfilled','2026-01-04T07:08:09.345678Z','balance',NULL,0,'星光碎片'),
		(22,'history-fragments',2,'o***@e***.test',20,0,1,'fulfilled','2026-01-04T07:08:09Z','fragment','gold',2,'星光碎片'),
		(23,'history-pending',2,'o***@e***.test',20,3,1,'pending','2026-01-04T07:08:09Z','balance',NULL,0,'星光碎片');
	UPDATE users SET balance=-8.64197533,total_recharged=17.12345678 WHERE id=2`)
	require.NoError(t, err)
}

func runLotteryBalanceHistoryMigration(db *sql.DB) error {
	ddl, err := migrations.FS.ReadFile("320_lottery_balance_history.sql")
	if err != nil {
		return err
	}
	_, err = db.Exec(string(ddl))
	return err
}

type lotteryHistoryUserBalance struct {
	Balance   string
	Recharged string
}

func lotteryHistoryBalances(t *testing.T, db *sql.DB) []lotteryHistoryUserBalance {
	t.Helper()
	rows, err := db.Query(`SELECT balance::text,total_recharged::text FROM users ORDER BY id`)
	require.NoError(t, err)
	defer rows.Close()
	var result []lotteryHistoryUserBalance
	for rows.Next() {
		var balance lotteryHistoryUserBalance
		require.NoError(t, rows.Scan(&balance.Balance, &balance.Recharged))
		result = append(result, balance)
	}
	require.NoError(t, rows.Err())
	return result
}

func TestLotteryPostgresHistoryMigrationBackfillsOnlyPaidBalanceSnapshots(t *testing.T) {
	_, db := lotteryAdapterDatabase(t)
	seedLotteryBalanceHistory(t, db)
	before := lotteryHistoryBalances(t, db)
	require.NoError(t, runLotteryBalanceHistoryMigration(db))
	rows, err := db.Query(`SELECT code,type,value::text,status,used_by,used_at,created_at,notes,group_id,expires_at FROM redeem_codes ORDER BY code`)
	require.NoError(t, err)
	defer rows.Close()
	expected := []struct {
		Code, Type, Value, Stamp, Notes string
	}{
		{"LOTTERY-D-11", "lottery_reward", "0.12345678", "2026-01-03T04:05:06.234567Z", "历史余额奖励"},
		{"LOTTERY-E-21", "lottery_exchange", "1.23456789", "2026-01-04T07:08:09.345678Z", "星光碎片"},
	}
	for _, want := range expected {
		require.True(t, rows.Next())
		var code, kind, amount, status, notes string
		var userID int64
		var usedAt, createdAt time.Time
		var groupID sql.NullInt64
		var expiresAt sql.NullTime
		require.NoError(t, rows.Scan(&code, &kind, &amount, &status, &userID, &usedAt, &createdAt, &notes, &groupID, &expiresAt))
		require.Equal(t, want.Code, code)
		require.Equal(t, want.Type, kind)
		require.Equal(t, want.Value, amount)
		require.Equal(t, "used", status)
		require.Equal(t, int64(2), userID)
		stamp, err := time.Parse(time.RFC3339Nano, want.Stamp)
		require.NoError(t, err)
		require.True(t, stamp.Equal(usedAt), "used_at must preserve the payment source time")
		require.True(t, stamp.Equal(createdAt), "created_at must preserve the payment source time")
		require.Contains(t, notes, want.Notes)
		require.False(t, groupID.Valid)
		require.False(t, expiresAt.Valid)
	}
	require.False(t, rows.Next(), "pending, none, fragment prizes and fragment conversions must be excluded")
	require.NoError(t, rows.Err())
	require.NoError(t, rows.Close())
	require.Equal(t, before, lotteryHistoryBalances(t, db))
	var firstIDs []int64
	require.NoError(t, db.QueryRow(`SELECT ARRAY_AGG(id ORDER BY code) FROM redeem_codes`).Scan(pq.Array(&firstIDs)))
	require.NoError(t, runLotteryBalanceHistoryMigration(db))
	var idsMatch bool
	require.NoError(t, db.QueryRow(`SELECT ARRAY_AGG(id ORDER BY code)=$1::bigint[] AND COUNT(*)=2 FROM redeem_codes`, pq.Array(firstIDs)).Scan(&idsMatch))
	require.True(t, idsMatch, "rerunning migration must keep the original rows")
	require.Equal(t, before, lotteryHistoryBalances(t, db))
}

func TestLotteryPostgresHistoryMigrationRejectsConflictingSourceAtomically(t *testing.T) {
	for _, test := range []struct{ name, update string }{
		{"type", "type='balance'"},
		{"user", "used_by=1"},
		{"amount", "value=1.23456788"},
		{"status", "status='unused'"},
		{"used_at", "used_at=used_at+INTERVAL '1 microsecond'"},
		{"created_at", "created_at=created_at+INTERVAL '1 microsecond'"},
		{"group", "group_id=42"},
		{"expiry", "expires_at='2027-01-01T00:00:00Z'"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, db := lotteryAdapterDatabase(t)
			seedLotteryBalanceHistory(t, db)
			_, err := db.Exec(`INSERT INTO redeem_codes(code,type,value,status,used_by,used_at,created_at,notes)
				SELECT 'LOTTERY-E-'||id::text,'lottery_exchange',balance,'used',user_id,created_at,created_at,'历史说明'
				FROM lottery_exchanges WHERE id=21`)
			require.NoError(t, err)
			_, err = db.Exec(`UPDATE redeem_codes SET ` + test.update + ` WHERE code='LOTTERY-E-21'`)
			require.NoError(t, err)
			before := lotteryHistoryBalances(t, db)
			require.ErrorContains(t, runLotteryBalanceHistoryMigration(db), "lottery balance history source conflict")
			var total, draws int
			require.NoError(t, db.QueryRow(`SELECT COUNT(*),COUNT(*) FILTER(WHERE code='LOTTERY-D-11') FROM redeem_codes`).Scan(&total, &draws))
			require.Equal(t, 1, total)
			require.Zero(t, draws, "a collision must not leave a partially backfilled draw")
			require.Equal(t, before, lotteryHistoryBalances(t, db))
		})
	}
}

func TestLotteryPostgresHistoryMigrationRejectsMissingFulfilledTimestamp(t *testing.T) {
	_, db := lotteryAdapterDatabase(t)
	seedLotteryBalanceHistory(t, db)
	_, err := db.Exec(`UPDATE lottery_draws SET fulfilled_at=NULL WHERE id=11`)
	require.NoError(t, err)
	before := lotteryHistoryBalances(t, db)
	require.ErrorContains(t, runLotteryBalanceHistoryMigration(db), "invalid fulfilled lottery balance source")
	var count int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM redeem_codes`).Scan(&count))
	require.Zero(t, count, "invalid paid history must reject the entire backfill")
	require.Equal(t, before, lotteryHistoryBalances(t, db))
}
