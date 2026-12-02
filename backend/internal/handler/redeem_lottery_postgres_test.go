package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/lottery"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type lotteryChanceRedeemUserReader struct {
	service.UserRepository
	db *sql.DB
}

func (r lotteryChanceRedeemUserReader) GetByID(ctx context.Context, id int64) (*service.User, error) {
	var u service.User
	err := r.db.QueryRowContext(ctx, `SELECT id,status FROM users WHERE id=$1`, id).Scan(&u.ID, &u.Status)
	return &u, err
}

func lotteryChanceRedeemFixture(t *testing.T) (*service.RedeemService, *RedeemHandler, *sql.DB, *lottery.Service) {
	t.Helper()
	client, db := lotteryHTTPDatabase(t)
	_, err := db.Exec(`UPDATE users SET balance=100,total_recharged=25 WHERE id=2; INSERT INTO users(id,email,balance) VALUES(3,'other@example.test',100)`)
	require.NoError(t, err)
	svc := service.NewRedeemService(repository.NewRedeemCodeRepository(client), lotteryChanceRedeemUserReader{db: db}, nil, nil, nil, client, nil, nil)
	return svc, NewRedeemHandler(svc), db, lottery.NewService(client, db, nil)
}

func lotteryChanceRedeemHTTP(h *RedeemHandler, id int64, code string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/api/v1/redeem", strings.NewReader(fmt.Sprintf(`{"code":%q}`, code)))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: id})
	h.Redeem(c)
	return w
}

func lotteryChanceCount(t *testing.T, db *sql.DB, id int64) int64 {
	t.Helper()
	var count int64
	require.NoError(t, db.QueryRow(`SELECT COALESCE((SELECT granted_chances FROM lottery_accounts WHERE user_id=$1),0)`, id).Scan(&count))
	return count
}

func TestLotteryRedeemPostgresHTTPAndHistory(t *testing.T) {
	svc, h, db, lotto := lotteryChanceRedeemFixture(t)
	codes, err := svc.GenerateCodes(context.Background(), service.GenerateCodesRequest{Count: 2, Type: service.RedeemTypeLotteryChances, Value: 7})
	require.NoError(t, err)
	require.Len(t, codes, 2)
	w := lotteryChanceRedeemHTTP(h, 2, codes[0].Code)
	require.Equal(t, 200, w.Code, w.Body.String())
	var payload struct {
		Data map[string]any `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &payload))
	require.Equal(t, "lottery_chances", payload.Data["type"])
	require.Equal(t, float64(7), payload.Data["value"])
	require.NotContains(t, payload.Data, "new_balance")
	require.NotContains(t, payload.Data, "new_concurrency")
	require.Equal(t, int64(7), lotteryChanceCount(t, db, 2))
	state, err := lotto.Current(context.Background(), 2)
	require.NoError(t, err)
	require.Equal(t, int64(7), state.Account.GrantedChances)
	require.GreaterOrEqual(t, state.Account.AvailableChances, int64(7))
	history := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(history)
	c.Request = httptest.NewRequest("GET", "/api/v1/redeem/history?page=1&page_size=20", nil)
	c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 2})
	h.GetHistory(c)
	require.Equal(t, 200, history.Code, history.Body.String())
	require.Contains(t, history.Body.String(), `"type":"lottery_chances"`)
	require.Contains(t, history.Body.String(), `"value":7`)
	require.NotContains(t, history.Body.String(), codes[1].Code)
	require.Equal(t, 409, lotteryChanceRedeemHTTP(h, 3, codes[0].Code).Code)
	require.Zero(t, lotteryChanceCount(t, db, 3))
	var balance, recharged float64
	require.NoError(t, db.QueryRow(`SELECT balance,total_recharged FROM users WHERE id=2`).Scan(&balance, &recharged))
	require.Equal(t, float64(100), balance)
	require.Equal(t, float64(25), recharged)
	var grants int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM lottery_grants`).Scan(&grants))
	require.Zero(t, grants)
}

func TestLotteryRedeemPostgresConcurrentSameAndDistinctCodes(t *testing.T) {
	for _, sameCode := range []bool{true, false} {
		t.Run(fmt.Sprint(sameCode), func(t *testing.T) {
			svc, h, db, _ := lotteryChanceRedeemFixture(t)
			const workers = 12
			codes, err := svc.GenerateCodes(context.Background(), service.GenerateCodesRequest{Count: workers, Type: service.RedeemTypeLotteryChances, Value: 3})
			require.NoError(t, err)
			statuses := make([]int, workers)
			var wg sync.WaitGroup
			start := make(chan struct{})
			for i := range workers {
				wg.Add(1)
				go func() {
					defer wg.Done()
					<-start
					code, userID := codes[i].Code, int64(2)
					if sameCode {
						code, userID = codes[0].Code, int64(2+i%2)
					}
					statuses[i] = lotteryChanceRedeemHTTP(h, userID, code).Code
				}()
			}
			close(start)
			wg.Wait()
			successes := 0
			for _, status := range statuses {
				if status == 200 {
					successes++
				} else {
					require.Equal(t, 409, status)
				}
			}
			if sameCode {
				require.Equal(t, 1, successes)
				require.Equal(t, int64(3), lotteryChanceCount(t, db, 2)+lotteryChanceCount(t, db, 3))
			} else {
				require.Equal(t, workers, successes)
				require.Equal(t, int64(workers*3), lotteryChanceCount(t, db, 2))
			}
		})
	}
}

func TestLotteryRedeemPostgresFailureRollsBackAndCanRetry(t *testing.T) {
	svc, h, db, _ := lotteryChanceRedeemFixture(t)
	code := &service.RedeemCode{Code: "rollback-chances", Type: service.RedeemTypeLotteryChances, Value: 5}
	require.NoError(t, svc.CreateCode(context.Background(), code))
	_, err := db.Exec(`CREATE FUNCTION reject_chance_grant() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'grant rejected'; END $$;
	CREATE TRIGGER reject_chance_grant BEFORE INSERT OR UPDATE ON lottery_accounts FOR EACH ROW EXECUTE FUNCTION reject_chance_grant()`)
	require.NoError(t, err)
	w := lotteryChanceRedeemHTTP(h, 2, code.Code)
	require.Equal(t, 500, w.Code, w.Body.String())
	require.Zero(t, lotteryChanceCount(t, db, 2))
	stored, err := svc.GetByCode(context.Background(), code.Code)
	require.NoError(t, err)
	require.Equal(t, service.StatusUnused, stored.Status)
	require.Nil(t, stored.UsedBy)
	_, err = db.Exec(`DROP TRIGGER reject_chance_grant ON lottery_accounts`)
	require.NoError(t, err)
	require.Equal(t, 200, lotteryChanceRedeemHTTP(h, 2, code.Code).Code)
	require.Equal(t, int64(5), lotteryChanceCount(t, db, 2))
}

func TestLotteryRedeemPostgresRejectsInactiveExpiredAndOverflow(t *testing.T) {
	for _, condition := range []string{"disabled", "deleted", "expired", "overflow", "total-overflow"} {
		t.Run(condition, func(t *testing.T) {
			svc, h, db, _ := lotteryChanceRedeemFixture(t)
			code := &service.RedeemCode{Code: "guard-chances", Type: service.RedeemTypeLotteryChances, Value: 5}
			require.NoError(t, svc.CreateCode(context.Background(), code))
			var err error
			before := int64(0)
			expected := 404
			switch condition {
			case "disabled":
				_, err = db.Exec(`UPDATE users SET status='disabled' WHERE id=2`)
			case "deleted":
				_, err = db.Exec(`UPDATE users SET deleted_at=NOW() WHERE id=2`)
			case "expired":
				_, err = db.Exec(`UPDATE redeem_codes SET expires_at=$1 WHERE code=$2`, time.Now().Add(-time.Hour), code.Code)
				expected = 409
			case "overflow":
				before = 9007199254740990
				_, err = db.Exec(`INSERT INTO lottery_accounts(user_id,granted_chances) VALUES(2,$1)`, before)
				expected = 400
			case "total-overflow":
				before = 9007199254740986
				_, err = db.Exec(`INSERT INTO lottery_accounts(user_id,granted_chances) VALUES(2,$1)`, before)
				require.NoError(t, err)
				_, err = db.Exec(`INSERT INTO payment_orders(user_id,order_type,completed_at,amount,pay_amount,fee_rate,refund_amount,status) VALUES(2,'balance',NOW(),50,50,0,0,'COMPLETED')`)
				expected = 400
			}
			require.NoError(t, err)
			w := lotteryChanceRedeemHTTP(h, 2, code.Code)
			require.Equal(t, expected, w.Code, w.Body.String())
			require.Equal(t, before, lotteryChanceCount(t, db, 2))
			stored, err := svc.GetByCode(context.Background(), code.Code)
			require.NoError(t, err)
			require.Equal(t, service.StatusUnused, stored.Status)
			require.Nil(t, stored.UsedBy)
		})
	}
}

func TestLotteryRedeemPostgresRefundDebtDoesNotConsumeCodeAndPauseAllowsRedeem(t *testing.T) {
	svc, h, db, _ := lotteryChanceRedeemFixture(t)
	code := &service.RedeemCode{Code: "debt-chances", Type: service.RedeemTypeLotteryChances, Value: 7}
	require.NoError(t, svc.CreateCode(context.Background(), code))
	_, err := db.Exec(`INSERT INTO lottery_accounts(user_id,used_chances) VALUES(2,5)`)
	require.NoError(t, err)
	w := lotteryChanceRedeemHTTP(h, 2, code.Code)
	require.Equal(t, 409, w.Code, w.Body.String())
	require.Zero(t, lotteryChanceCount(t, db, 2))
	stored, err := svc.GetByCode(context.Background(), code.Code)
	require.NoError(t, err)
	require.Equal(t, service.StatusUnused, stored.Status)
	require.Nil(t, stored.UsedBy)
	_, err = db.Exec(`INSERT INTO payment_orders(user_id,order_type,completed_at,amount,pay_amount,fee_rate,refund_amount,status) VALUES(2,'balance',NOW(),250,250,0,0,'COMPLETED')`)
	require.NoError(t, err)
	// 测试库默认活动关闭，恢复充值资格后仍允许储存完整七次。
	w = lotteryChanceRedeemHTTP(h, 2, code.Code)
	require.Equal(t, 200, w.Code, w.Body.String())
	require.Equal(t, int64(7), lotteryChanceCount(t, db, 2))
}
