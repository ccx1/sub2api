package service

import (
	"context"
	"regexp"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/lottery"
	"github.com/stretchr/testify/require"
)

func TestLotteryBalanceRewardUsesOwningTransactionWithoutRecharge(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	client := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	r := &LotteryRewards{client: client}
	mock.ExpectBegin()
	tx, err := client.Tx(context.Background())
	require.NoError(t, err)
	mock.ExpectExec(`UPDATE "users" SET "updated_at" = \$1, "balance" = COALESCE\("users"\."balance", 0\) \+ \$2 WHERE "users"\."id" = \$3 AND "users"\."deleted_at" IS NULL$`).
		WithArgs(sqlmock.AnyArg(), 0.2, int64(7)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta(lotteryDrawHistorySQL)).
		WithArgs(int64(1), int64(7), "0.2", RedeemTypeLotteryReward).WillReturnResult(sqlmock.NewResult(1, 1))
	ctx := ent.NewTxContext(context.Background(), tx)
	require.NoError(t, r.Grant(ctx, lottery.RewardGrant{UserID: 7, Source: "lottery:draw:1", Prize: lottery.Prize{Type: lottery.PrizeBalance, Amount: .2}}))
	mock.ExpectCommit()
	require.NoError(t, tx.Commit())
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestLotteryRewardRejectsOutsideTransaction(t *testing.T) {
	r := &LotteryRewards{}
	require.ErrorContains(t, r.Grant(context.Background(), lottery.RewardGrant{UserID: 7, Prize: lottery.Prize{Type: lottery.PrizeBalance, Amount: 1}}), "owning transaction")
}
