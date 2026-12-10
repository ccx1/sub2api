//go:build unit && integration

package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/Wei-Shaw/sub2api/migrations"
	_ "github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func uidPostgresFixture(t *testing.T) (*PaymentService, *sql.DB) {
	t.Helper()
	dsn := os.Getenv("SUB2API_UID_TEST_DSN")
	if dsn == "" {
		t.Skip("SUB2API_UID_TEST_DSN required")
	}
	u, err := url.Parse(dsn)
	require.NoError(t, err)
	require.Contains(t, []string{"postgres", "postgresql"}, u.Scheme)
	require.Equal(t, "127.0.0.1", u.Hostname())
	require.Equal(t, "/sub2api_uid_test", u.Path)
	require.NotEmpty(t, u.Port())
	for key := range u.Query() {
		require.Equal(t, "sslmode", key, "reject connection target overrides")
	}
	admin, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	require.NoError(t, admin.PingContext(t.Context()))
	schema := fmt.Sprintf("uid_%d", time.Now().UnixNano())
	_, err = admin.ExecContext(t.Context(), "CREATE SCHEMA "+schema)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = admin.Exec("DROP SCHEMA " + schema + " CASCADE"); _ = admin.Close() })
	query := u.Query()
	query.Set("search_path", schema)
	u.RawQuery = query.Encode()
	db, err := sql.Open("postgres", u.String())
	require.NoError(t, err)
	db.SetMaxOpenConns(12)
	client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	t.Cleanup(func() { _ = client.Close() })
	require.NoError(t, client.Schema.Create(t.Context()))
	for _, name := range []string{"335_binance_uid_payment.sql", "336_okx_uid_payment.sql"} {
		raw, readErr := migrations.FS.ReadFile(name)
		require.NoError(t, readErr)
		for range 2 {
			_, err = db.ExecContext(t.Context(), string(raw))
			require.NoError(t, err, "migration must be repeatable: %s", name)
		}
	}
	settings := &paymentFulfillmentSettingRepoStub{values: map[string]string{
		SettingPaymentEnabled: "true", SettingBalanceRechargeMult: "2", SettingMaxPendingOrders: "20",
	}}
	config := NewPaymentConfigService(client, settings, nil)
	require.NoError(t, config.SaveUIDRatePolicy(t.Context(), UIDRatePolicy{Currency: "CNY", Source: "manual", FixedRate: "6.6"}))
	return &PaymentService{entClient: client, configService: config, registry: payment.NewRegistry(),
		loadBalancer: payment.NewDefaultLoadBalancer(client, nil)}, db
}

func uidPostgresUser(t *testing.T, s *PaymentService) *User {
	t.Helper()
	user, err := s.entClient.User.Create().SetEmail(fmt.Sprintf("uid-%d@example.invalid", time.Now().UnixNano())).
		SetUsername("synthetic-uid-user").SetPasswordHash("synthetic").Save(t.Context())
	require.NoError(t, err)
	return &User{ID: user.ID, Email: user.Email, Username: user.Username, Status: StatusActive}
}

func uidPostgresSelection(t *testing.T, s *PaymentService, kind string) *payment.InstanceSelection {
	t.Helper()
	config := map[string]string{"apiKey": "synthetic-key", "secretKey": "synthetic-secret", "passphrase": "synthetic-passphrase",
		"receiverId": "123456789", "currency": "CNY", "orderTimeoutMinutes": "5"}
	raw, err := json.Marshal(config)
	require.NoError(t, err)
	instance, err := s.entClient.PaymentProviderInstance.Create().SetProviderKey(kind).SetName("synthetic-" + kind).
		SetConfig(string(raw)).SetEnabled(true).SetSupportedTypes(kind).Save(t.Context())
	require.NoError(t, err)
	return &payment.InstanceSelection{InstanceID: strconv.FormatInt(instance.ID, 10), ProviderKey: kind, Config: config, SupportedTypes: kind}
}

func uidPostgresOrderRequest(t *testing.T, s *PaymentService, sel *payment.InstanceSelection, user *User) CreateOrderRequest {
	t.Helper()
	req := CreateOrderRequest{UserID: user.ID, Amount: 66, PaymentType: sel.ProviderKey, OrderType: payment.OrderTypeBalance,
		ClientIP: "127.0.0.1", SrcHost: "merchant.invalid", ReturnURL: "https://merchant.invalid/payment/result"}
	require.NoError(t, s.quoteUIDOrder(t.Context(), &req, sel, "CNY", "66.00"))
	return req
}

func uidPostgresCreate(s *PaymentService, ctx context.Context, req CreateOrderRequest, sel *payment.InstanceSelection, user *User) (*dbent.PaymentOrder, error) {
	return s.createOrderInTx(ctx, req, user, nil, &PaymentConfig{MaxPendingOrders: 20, OrderTimeoutMin: 5}, 132, 66, 0, 66, 0, sel)
}

func uidPostgresMetadata(order *dbent.PaymentOrder) map[string]string {
	return map[string]string{"crypto_amount": psSnapshotStringValue(order.ProviderSnapshot["crypto_amount"]), "currency": "USDT",
		"receiver_id":         psSnapshotStringValue(order.ProviderSnapshot["merchant_id"]),
		"payment_reference":   psSnapshotStringValue(order.ProviderSnapshot["payment_reference"]),
		"transaction_time_ms": strconv.FormatInt(order.CreatedAt.Add(time.Second).UnixMilli(), 10)}
}

func TestUIDPostgresRatePersistence(t *testing.T) {
	s, db := uidPostgresFixture(t)
	ctx := t.Context()
	policy := UIDRatePolicy{Currency: "CNY", Source: "manual", FixedRate: "6.6200", Adjustment: "-0.7"}
	require.NoError(t, s.configService.SaveUIDRatePolicy(ctx, policy))
	restarted := NewPaymentConfigService(s.entClient, nil, nil)
	rate, at, err := restarted.QuoteUIDRate(ctx, "CNY")
	require.NoError(t, err)
	require.Equal(t, "6.62", rate.String())
	require.False(t, at.IsZero())
	_, err = restarted.SyncUIDRate(ctx, "CNY")
	require.NoError(t, err)
	var raw string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key=$1`, uidRateSettingKey("CNY")).Scan(&raw))
	var record uidRateRecord
	require.NoError(t, json.Unmarshal([]byte(raw), &record))
	require.Equal(t, "0", record.Policy.Adjustment)
	require.Equal(t, "6.62", record.BaseRate)
	require.NoError(t, restarted.SaveChainRatePolicy(ctx, UIDRatePolicy{Crypto: "USDT", Currency: "CNY", Source: "manual", FixedRate: "7.01"}))
	chain, _, err := restarted.QuoteChainRate(ctx, "USDT", "CNY")
	require.NoError(t, err)
	require.Equal(t, "7.01", chain.String())
	rate, _, err = restarted.QuoteUIDRate(ctx, "CNY")
	require.NoError(t, err)
	require.Equal(t, "6.62", rate.String(), "chain and UID strategy namespaces must remain separate")
}
