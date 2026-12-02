package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/lottery"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

type lotteryRedeemRepo struct {
	RedeemCodeRepository
	code        RedeemCode
	created     []RedeemCode
	useErr      error
	useInTx     bool
	createCalls int
}

func (r *lotteryRedeemRepo) GetByCode(context.Context, string) (*RedeemCode, error) {
	clone := r.code
	return &clone, nil
}

func (r *lotteryRedeemRepo) GetByID(_ context.Context, _ int64) (*RedeemCode, error) {
	clone := r.code
	clone.Status = StatusUsed
	return &clone, nil
}

func (r *lotteryRedeemRepo) Use(ctx context.Context, _, _ int64) error {
	r.useInTx = ent.TxFromContext(ctx) != nil
	return r.useErr
}

func (r *lotteryRedeemRepo) Create(_ context.Context, code *RedeemCode) error {
	r.createCalls++
	r.created = append(r.created, *code)
	return nil
}

func (r *lotteryRedeemRepo) CreateBatch(_ context.Context, codes []RedeemCode) error {
	r.createCalls++
	r.created = append(r.created, codes...)
	return nil
}

type lotteryRedeemUserRepo struct{ UserRepository }

func (lotteryRedeemUserRepo) GetByID(_ context.Context, id int64) (*User, error) {
	return &User{ID: id, Status: StatusActive}, nil
}

func TestRedeemLotteryChancesValidationAcrossEntryPoints(t *testing.T) {
	for _, value := range []float64{-10, 0, .5, 1.5, 10001, math.NaN(), math.Inf(1), math.Inf(-1)} {
		t.Run(fmt.Sprint(value), func(t *testing.T) {
			repo := &lotteryRedeemRepo{code: RedeemCode{Type: RedeemTypeLotteryChances, Value: value, Status: StatusUnused}}
			svc := &RedeemService{redeemRepo: repo}
			_, err := svc.GenerateCodes(context.Background(), GenerateCodesRequest{Count: 1, Type: RedeemTypeLotteryChances, Value: value})
			require.True(t, infraerrors.IsBadRequest(err))
			err = svc.CreateCode(context.Background(), &RedeemCode{Code: "CHANCE", Type: RedeemTypeLotteryChances, Value: value})
			require.True(t, infraerrors.IsBadRequest(err))
			_, err = (&adminServiceImpl{redeemCodeRepo: repo}).GenerateRedeemCodes(context.Background(), &GenerateRedeemCodesInput{Count: 1, Type: RedeemTypeLotteryChances, Value: value})
			require.True(t, infraerrors.IsBadRequest(err))
			_, err = svc.Redeem(context.Background(), 2, "CHANCE")
			require.True(t, infraerrors.IsBadRequest(err))
			require.Zero(t, repo.createCalls)
			require.False(t, repo.useInTx)
		})
	}
}

func TestRedeemLotteryChancesGenerateKeepsValueAndExpiry(t *testing.T) {
	for _, value := range []float64{1, 10000} {
		repo := &lotteryRedeemRepo{}
		svc := &RedeemService{redeemRepo: repo}
		codes, err := svc.GenerateCodes(context.Background(), GenerateCodesRequest{Count: 2, Type: RedeemTypeLotteryChances, Value: value})
		require.NoError(t, err)
		require.Len(t, codes, 2)
		require.NotEqual(t, codes[0].Code, codes[1].Code)
		expires := time.Now().Add(time.Hour)
		generated, err := (&adminServiceImpl{redeemCodeRepo: repo}).GenerateRedeemCodes(context.Background(), &GenerateRedeemCodesInput{Count: 1, Type: RedeemTypeLotteryChances, Value: value, ExpiresAt: &expires})
		require.NoError(t, err)
		require.Equal(t, RedeemTypeLotteryChances, generated[0].Type)
		require.Equal(t, value, generated[0].Value)
		require.Equal(t, &expires, generated[0].ExpiresAt)
		require.Equal(t, StatusUnused, generated[0].Status)
	}
}

func TestRedeemLotteryChancesTransactionSuccessAndRollback(t *testing.T) {
	for _, stage := range []string{"success", "used", "inactive", "query", "grant", "overflow", "total-overflow", "debt", "commit"} {
		t.Run(stage, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, mock.ExpectationsWereMet()); _ = db.Close() })
			client := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
			repo := &lotteryRedeemRepo{code: RedeemCode{ID: 4, Code: "CHANCE", Type: RedeemTypeLotteryChances, Value: 7, Status: StatusUnused}}
			svc := NewRedeemService(repo, lotteryRedeemUserRepo{}, nil, nil, nil, client, nil, nil)
			mock.ExpectBegin()
			if stage == "used" {
				repo.useErr = ErrRedeemCodeUsed
			} else {
				query := mock.ExpectQuery(`SELECT id FROM users WHERE id=\$1 AND deleted_at IS NULL AND status='active' FOR NO KEY UPDATE`).WithArgs(int64(2))
				switch stage {
				case "query":
					query.WillReturnError(errors.New("query failed"))
				case "inactive":
					query.WillReturnRows(sqlmock.NewRows([]string{"id"}))
				default:
					query.WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(2))
					config, marshalErr := json.Marshal(lottery.Config{Version: 1, RechargeBasis: "lifetime", ThresholdCNY: 50})
					require.NoError(t, marshalErr)
					mock.ExpectQuery(`SELECT version,config FROM lottery_config WHERE id=1`).WillReturnRows(sqlmock.NewRows([]string{"version", "config"}).AddRow(1, string(config)))
					granted, used := int64(0), int64(0)
					orders := sqlmock.NewRows([]string{"amount", "pay", "fee", "refund", "status", "refund_at", "snapshot"})
					if stage == "total-overflow" {
						granted = 9007199254740984
						orders.AddRow("50", "50", "0", "0", "COMPLETED", nil, nil)
					} else if stage == "debt" {
						used = 5
					}
					mock.ExpectQuery(`SELECT granted_chances,used_chances,fragments,exchanged_balance FROM lottery_accounts WHERE user_id=\$1`).WithArgs(int64(2)).WillReturnRows(sqlmock.NewRows([]string{"granted", "used", "fragments", "exchanged"}).AddRow(granted, used, 0, 0))
					mock.ExpectQuery(`SELECT amount::text,pay_amount::text,fee_rate::text,refund_amount::text,status,refund_at,provider_snapshot`).WithArgs(int64(2)).WillReturnRows(orders)
					if stage == "total-overflow" || stage == "debt" {
						break
					}
					mock.ExpectQuery(`SELECT t.fragment_id,t.name,t.enabled,COALESCE`).WithArgs(int64(2)).WillReturnRows(sqlmock.NewRows([]string{"id", "name", "enabled", "balance"}))
					exec := mock.ExpectExec(`INSERT INTO lottery_accounts`).WithArgs(int64(2), int64(7), int64(9007199254740984))
					switch stage {
					case "grant":
						exec.WillReturnError(errors.New("grant failed"))
					case "overflow":
						exec.WillReturnResult(sqlmock.NewResult(0, 0))
					default:
						exec.WillReturnResult(sqlmock.NewResult(0, 1))
					}
				}
			}
			if stage == "success" {
				mock.ExpectCommit()
			} else if stage == "commit" {
				mock.ExpectCommit().WillReturnError(errors.New("commit failed"))
			} else {
				mock.ExpectRollback()
			}
			got, err := svc.Redeem(context.Background(), 2, "CHANCE")
			require.True(t, repo.useInTx)
			if stage == "success" {
				require.NoError(t, err)
				require.Equal(t, float64(7), got.Value)
				require.Equal(t, StatusUsed, got.Status)
			} else {
				require.Error(t, err)
				require.Nil(t, got)
			}
		})
	}
}
