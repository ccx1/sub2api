//go:build ranxipayintegration

package repository_test

import (
	"context"
	"crypto/md5"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	_ "github.com/lib/pq"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func creditPaymentDB(t *testing.T) (*sql.DB, *redis.Client) {
	t.Helper()
	u, err := url.Parse(os.Getenv("SUB2API_RANXI_PAYMENT_DSN"))
	require.NoError(t, err)
	require.Equal(t, "127.0.0.1:55459", u.Host)
	require.Equal(t, "/sub2api_ranxi_20261209_payment", u.Path)
	db, err := sql.Open("postgres", u.String())
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, repository.ApplyMigrations(context.Background(), db))
	rdb := redis.NewClient(&redis.Options{Addr: "127.0.0.1:56389", DB: 14})
	t.Cleanup(func() { _ = rdb.Close() })
	require.NoError(t, rdb.Ping(context.Background()).Err())
	return db, rdb
}

type creditPaymentFixture struct {
	db                 *sql.DB
	client             *dbent.Client
	userID, neighborID int64
	order              *dbent.PaymentOrder
	billing            *service.BillingCacheService
	webhook            *handler.PaymentWebhookHandler
	token              string
}

func newCreditPaymentFixture(t *testing.T, db *sql.DB, _ *redis.Client, _ bool) *creditPaymentFixture {
	t.Helper()
	client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	ctx := context.Background()
	u, err := client.User.Create().SetEmail(fmt.Sprintf("review-%d@example.test", time.Now().UnixNano())).SetPasswordHash("fixture").Save(ctx)
	require.NoError(t, err)
	n, err := client.User.Create().SetEmail(fmt.Sprintf("review-neighbor-%d@example.test", u.ID)).SetPasswordHash("fixture").SetBalance(7).Save(ctx)
	require.NoError(t, err)
	return &creditPaymentFixture{db: db, client: client, userID: u.ID, neighborID: n.ID, token: fmt.Sprintf("synthetic-review-token-%d", u.ID)}
}

func (f *creditPaymentFixture) notification(t *testing.T, change func(map[string]any)) string {
	t.Helper()
	fields := map[string]any{"order_id": f.order.OutTradeNo, "trade_id": f.order.PaymentTradeNo, "amount": "28.88", "actual_amount": "4.25", "status": 2, "fiat": "CNY", "trade_type": "usdt.trc20"}
	if change != nil {
		change(fields)
	}
	keys := make([]string, 0, len(fields))
	for k := range fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s=%v", k, fields[k]))
	}
	sum := md5.Sum([]byte(strings.Join(parts, "&") + f.token))
	fields["signature"] = hex.EncodeToString(sum[:])
	raw, err := json.Marshal(fields)
	require.NoError(t, err)
	return string(raw)
}

func (f *creditPaymentFixture) notify(ctx context.Context, raw string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/payment/webhook/bepusdt", strings.NewReader(raw)).WithContext(ctx)
	c.Request.Header.Set("Content-Type", "application/json")
	f.webhook.BEpusdtNotify(c)
	return w
}

func (f *creditPaymentFixture) assertMoney(t *testing.T, want string) {
	t.Helper()
	var balance, recharged, neighbor string
	require.NoError(t, f.db.QueryRow("SELECT balance::text,total_recharged::text FROM users WHERE id=$1", f.userID).Scan(&balance, &recharged))
	require.Equal(t, want, balance)
	require.Equal(t, want, recharged)
	require.NoError(t, f.db.QueryRow("SELECT balance::text FROM users WHERE id=$1", f.neighborID).Scan(&neighbor))
	require.Equal(t, "7.00000000", neighbor)
}
