//go:build unit && integration

package service

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

func TestUIDPostgresConcurrentAllocationsAndPendingReuse(t *testing.T) {
	for _, kind := range []string{payment.TypeBinancePay, payment.TypeOKXPay} {
		t.Run(kind, func(t *testing.T) {
			s, db := uidPostgresFixture(t)
			sel := uidPostgresSelection(t, s, kind)
			users := make([]*User, 4)
			requests := make([]CreateOrderRequest, len(users))
			for i := range users {
				users[i] = uidPostgresUser(t, s)
				requests[i] = uidPostgresOrderRequest(t, s, sel, users[i])
			}
			type result struct {
				order *dbent.PaymentOrder
				err   error
			}
			results := make(chan result, len(users))
			var workers sync.WaitGroup
			for i := range users {
				workers.Add(1)
				go func(i int) {
					defer workers.Done()
					o, err := uidPostgresCreate(s, t.Context(), requests[i], sel, users[i])
					results <- result{o, err}
				}(i)
			}
			workers.Wait()
			close(results)
			amounts, references := map[string]bool{}, map[string]bool{}
			orders := make([]*dbent.PaymentOrder, 0, len(users))
			for result := range results {
				require.NoError(t, result.err)
				amount := psSnapshotStringValue(result.order.ProviderSnapshot["crypto_amount"])
				reference := psSnapshotStringValue(result.order.ProviderSnapshot["payment_reference"])
				require.False(t, amounts[amount], "concurrent amount allocations must differ")
				require.False(t, references[reference])
				amounts[amount], references[reference] = true, true
				orders = append(orders, result.order)
			}
			first := orders[0]
			var firstUser *User
			var firstRequest CreateOrderRequest
			for i, user := range users {
				if user.ID == first.UserID {
					firstUser, firstRequest = user, requests[i]
				}
			}
			_, err := uidPostgresCreate(s, t.Context(), firstRequest, sel, firstUser)
			require.ErrorContains(t, err, "prepared")
			s.entClient.PaymentOrder.UpdateOneID(first.ID).SetPayURL("/payment/synthetic").ExecX(t.Context())
			reused, err := uidPostgresCreate(s, t.Context(), firstRequest, sel, firstUser)
			require.NoError(t, err)
			require.Equal(t, first.ID, reused.ID)
			changed := firstRequest
			changed.Amount++
			_, err = uidPostgresCreate(s, t.Context(), changed, sel, firstUser)
			require.Contains(t, infraerrors.FromError(err).Reason, "PENDING_ORDER")
			table := "binance_payment_allocations"
			if kind == payment.TypeOKXPay {
				table = "okx_payment_allocations"
			}
			var count int
			require.NoError(t, db.QueryRow("SELECT count(*) FROM "+table).Scan(&count))
			require.Equal(t, len(users), count)
			s.entClient.PaymentOrder.UpdateOneID(first.ID).SetStatus(OrderStatusCancelled).ExecX(t.Context())
			require.NoError(t, s.entClient.PaymentOrder.DeleteOneID(orders[1].ID).Exec(t.Context()))
			for range 2 {
				user := uidPostgresUser(t, s)
				order, createErr := uidPostgresCreate(s, t.Context(), uidPostgresOrderRequest(t, s, sel, user), sel, user)
				require.NoError(t, createErr)
				amount := psSnapshotStringValue(order.ProviderSnapshot["crypto_amount"])
				require.False(t, amounts[amount], "cancelled/deleted allocation must remain reserved")
				amounts[amount] = true
			}
			require.NoError(t, db.QueryRow("SELECT count(*) FROM "+table).Scan(&count))
			require.Equal(t, len(users)+2, count)
		})
	}
}

type uidPostgresHTTPTransport struct {
	t     *testing.T
	calls map[string]int
}

func (f *uidPostgresHTTPTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method != http.MethodGet || (r.URL.Host != "api.binance.com" && r.URL.Host != "www.okx.com") {
		return nil, fmt.Errorf("unmodeled provider request blocked")
	}
	f.calls[r.URL.Path]++
	var body string
	switch r.URL.Path {
	case "/api/v3/time":
		body = fmt.Sprintf(`{"serverTime":%d}`, time.Now().UnixMilli())
	case "/sapi/v1/account/apiRestrictions":
		body = `{"enableReading":true,"enableWithdrawals":false}`
	case "/api/v3/account":
		body = `{"uid":123456789}`
	case "/api/v5/public/time":
		body = fmt.Sprintf(`{"code":"0","data":[{"ts":"%d"}]}`, time.Now().UnixMilli())
	case "/api/v5/account/config":
		body = `{"code":"0","data":[{"uid":"123456789","mainUid":"123456789","perm":"read_only"}]}`
	default:
		return nil, fmt.Errorf("unmodeled provider endpoint blocked")
	}
	if r.URL.Path == "/api/v3/account" || r.URL.Path == "/sapi/v1/account/apiRestrictions" {
		require.Equal(f.t, "synthetic-key", r.Header.Get("X-MBX-APIKEY"))
		require.NotEmpty(f.t, r.URL.Query().Get("signature"))
	}
	if r.URL.Path == "/api/v5/account/config" {
		require.Equal(f.t, "synthetic-key", r.Header.Get("OK-ACCESS-KEY"))
		require.NotEmpty(f.t, r.Header.Get("OK-ACCESS-SIGN"))
	}
	return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
}

func TestUIDPostgresFullCheckoutUsesFrozenQuote(t *testing.T) {
	for _, kind := range []string{payment.TypeBinancePay, payment.TypeOKXPay} {
		t.Run(kind, func(t *testing.T) {
			s, db := uidPostgresFixture(t)
			user := uidPostgresUser(t, s)
			uidPostgresSelection(t, s, kind)
			s.userRepo = &mockUserRepo{getByIDUser: user}
			transport := &uidPostgresHTTPTransport{t: t, calls: map[string]int{}}
			previous := http.DefaultTransport
			http.DefaultTransport = transport
			t.Cleanup(func() { http.DefaultTransport = previous })
			req := CreateOrderRequest{UserID: user.ID, Amount: 66, PaymentType: kind, OrderType: payment.OrderTypeBalance,
				ReturnURL: "https://merchant.invalid/payment/result", SrcHost: "merchant.invalid", ClientIP: "127.0.0.1"}
			created, err := s.CreateOrder(t.Context(), req)
			require.NoError(t, err)
			require.NotEmpty(t, created.PayURL)
			order := s.entClient.PaymentOrder.GetX(t.Context(), created.OrderID)
			require.Equal(t, "10.00", psSnapshotStringValue(order.ProviderSnapshot["crypto_amount"]))
			require.Equal(t, "6.6", psSnapshotStringValue(order.ProviderSnapshot["crypto_rate"]))
			require.Equal(t, 132.0, order.Amount)
			require.Equal(t, 66.0, order.PayAmount)
			require.NoError(t, s.configService.SaveUIDRatePolicy(t.Context(), UIDRatePolicy{Currency: "CNY", Source: "manual", FixedRate: "3.3"}))
			reopened, err := s.CreateOrder(t.Context(), req)
			require.NoError(t, err)
			require.Equal(t, created.OrderID, reopened.OrderID)
			require.Equal(t, created.ExpiresAt, reopened.ExpiresAt)
			frozen := s.entClient.PaymentOrder.GetX(t.Context(), created.OrderID)
			require.Equal(t, order.ProviderSnapshot, frozen.ProviderSnapshot)
			table, endpoint := "binance_payment_allocations", "/api/v3/account"
			if kind == payment.TypeOKXPay {
				table, endpoint = "okx_payment_allocations", "/api/v5/account/config"
			}
			require.Equal(t, 1, transport.calls[endpoint], "pending reopening must not revalidate or allocate")
			var count int
			require.NoError(t, db.QueryRow("SELECT count(*) FROM "+table).Scan(&count))
			require.Equal(t, 1, count)
		})
	}
}
