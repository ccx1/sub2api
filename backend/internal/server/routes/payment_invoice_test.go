//go:build unit

package routes

import (
	"database/sql"
	"fmt"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	_ "github.com/Wei-Shaw/sub2api/ent/runtime"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func invoiceDBFixture(t *testing.T) *sql.DB {
	dsn := os.Getenv("INVOICE_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("requires dedicated INVOICE_TEST_POSTGRES_DSN")
	}
	u, err := url.Parse(dsn)
	require.NoError(t, err)
	require.True(t, u.Scheme == "postgres" && u.Hostname() == "127.0.0.1" && u.Path == "/sub2api_invoice_test")
	root, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	schema := "invoice_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	_, err = root.Exec("CREATE SCHEMA " + pq.QuoteIdentifier(schema))
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = root.Exec("DROP SCHEMA " + pq.QuoteIdentifier(schema) + " CASCADE"); _ = root.Close() })
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db, err := sql.Open("postgres", u.String())
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(`CREATE TABLE settings(id BIGSERIAL PRIMARY KEY,key text UNIQUE,value text,updated_at timestamptz);
 CREATE TABLE users(id bigint PRIMARY KEY, balance numeric(20,8),status text DEFAULT 'active',deleted_at timestamptz,updated_at timestamptz);
 CREATE TABLE payment_orders(id bigint PRIMARY KEY,user_id bigint,amount numeric(20,2),bonus_amount numeric(20,2),
 pay_amount numeric(20,2),out_trade_no text,status text,order_type text DEFAULT 'balance',provider_snapshot jsonb,refund_amount numeric DEFAULT 0,
 completed_at timestamptz,paid_at timestamptz,created_at timestamptz DEFAULT NOW());
 CREATE TABLE redeem_codes(code text UNIQUE,type text,value numeric(20,8),status text,used_by bigint,used_at timestamptz,created_at timestamptz,notes text);
 INSERT INTO users(id,balance) VALUES(1,10),(2,0),(9,0);
 INSERT INTO payment_orders(id,user_id,amount,bonus_amount,pay_amount,out_trade_no,status,provider_snapshot) VALUES
 (1,1,100,10,999,'A1','COMPLETED',null),(2,1,120,20,1000,'A2','COMPLETED','{"currency":"CNY"}'),
 (3,2,100,0,200,'B3','COMPLETED',null),(4,1,20,0,200,'A4','REFUNDED',null),
 (5,1,100,0,100,'A5','COMPLETED','{"currency":"USD"}'),(6,1,20,0,200,'A6','PENDING',null)`)
	require.NoError(t, err)
	ddl, err := migrations.FS.ReadFile("346_payment_invoices.sql")
	require.NoError(t, err)
	for range 2 {
		_, err = db.Exec(string(ddl))
		require.NoError(t, err)
	}
	return db
}

func invoiceRouter(t *testing.T, db *sql.DB) *gin.Engine {
	client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	settings := service.NewSettingService(repository.NewSettingRepository(client), &config.Config{})
	_, err := settings.AcceptAdminCompliance(t.Context(), service.AdminComplianceAcceptInput{AdminUserID: 9, Phrase: service.AdminComplianceAckPhraseZH, Language: "zh"})
	require.NoError(t, err)
	svc := service.NewPaymentService(client, nil, nil, nil, nil, nil, nil, nil, nil)
	auth := func(c *gin.Context) {
		id, _ := strconv.ParseInt(c.GetHeader("X-Fixture-User"), 10, 64)
		if id <= 0 {
			c.AbortWithStatus(401)
			return
		}
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: id})
	}
	adm := func(c *gin.Context) {
		if c.GetHeader("X-Fixture-User") != "9" {
			c.AbortWithStatus(403)
			return
		}
		auth(c)
	}
	r := gin.New()
	r.GET("/api/v1/settings/public", handler.NewSettingHandler(settings, "test").GetPublicSettings)
	RegisterPaymentRoutes(r.Group("/api/v1"), handler.NewPaymentHandler(svc, nil), &handler.PaymentWebhookHandler{}, admin.NewPaymentHandler(svc, nil),
		auth, adm, func(c *gin.Context) { c.Next() }, settings, nil, nil)
	return r
}

const (
	userInvoices  = "/api/v1/payment/invoices"
	adminInvoices = "/api/v1/admin/payment/invoices"
	invoiceConfig = `{"enabled":true,"threshold":1000,"fixed_fee":2,"percent":3.125,"instructions":"说明\n请核对抬头"}`
	invoiceApply  = `{"order_id":1,"kind":"company","title":"Acme","tax_id":"ABC123456","email":"info@example.org","expected_fee":"2"}`
	rejectInvoice = `{"status":"rejected","reason":"请核对税号"}`
	issueInvoice  = `{"status":"issued","invoice_no":"INV0001","download_url":"https://example.org/file.pdf"}`
)

type invoiceHTTP struct {
	t *testing.T
	r *gin.Engine
}

func (h invoiceHTTP) send(uid int, path, body string) *httptest.ResponseRecorder {
	method := "GET"
	if body != "" {
		method = "POST"
	}
	if path == adminInvoices+"/settings" && body != "" {
		method = "PUT"
	}
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("X-Fixture-User", strconv.Itoa(uid))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.r.ServeHTTP(w, req)
	return w
}
func (h invoiceHTTP) check(uid int, path, body string, status int) gjson.Result {
	h.t.Helper()
	w := h.send(uid, path, body)
	require.Equal(h.t, status, w.Code, path+" "+w.Body.String())
	if status < 300 {
		require.Equal(h.t, int64(0), gjson.Get(w.Body.String(), "code").Int())
	}
	return gjson.Get(w.Body.String(), "data")
}
func (h invoiceHTTP) race(uid int, path, body string, success int) {
	var wg sync.WaitGroup
	results := make([]int, 6)
	for i := range results {
		wg.Go(func() { results[i] = h.send(uid, path, body).Code })
	}
	wg.Wait()
	require.ElementsMatch(h.t, []int{success, 409, 409, 409, 409, 409}, results)
}

func invoiceBalance(t *testing.T, db *sql.DB, want float64, entries int) {
	t.Helper()
	var amount float64
	var count int
	require.NoError(t, db.QueryRow(`SELECT balance,(SELECT COUNT(*) FROM redeem_codes WHERE used_by=1 AND type='invoice_fee') FROM users WHERE id=1`).Scan(&amount, &count))
	require.Equal(t, want, amount)
	require.Equal(t, entries, count)
}

func TestInvoicePostgresLifecycle(t *testing.T) {
	db := invoiceDBFixture(t)
	h := invoiceHTTP{t, invoiceRouter(t, db)}
	h.check(0, userInvoices, "", 401)
	h.check(1, adminInvoices, "", 403)
	h.check(1, userInvoices, invoiceApply, 403)
	require.False(t, h.check(9, adminInvoices+"/settings", "", 200).Get("enabled").Bool())
	h.check(9, adminInvoices+"/settings", invoiceConfig, 200)
	public := h.check(1, "/api/v1/settings/public", "", 200)
	require.True(t, public.Get("invoice_enabled").Bool())
	require.NotContains(t, public.Raw, "请核对抬头")
	require.Equal(t, "说明\n请核对抬头", h.check(1, userInvoices+"/settings", "", 200).Get("instructions").String())
	orders := h.check(1, userInvoices+"/orders?page_size=1", "", 200)
	require.Equal(t, int64(2), orders.Get("total").Int())
	require.Equal(t, "3.125", orders.Get("items.0.fee").String())
	require.Equal(t, "2", h.check(1, userInvoices+"/orders?page_size=1&page=2", "", 200).Get("items.0.fee").String())
	h.check(1, userInvoices, strings.Replace(invoiceApply, "ABC123456", "", 1), 400)
	for _, id := range []int{3, 4, 5, 6} {
		h.check(1, userInvoices, strings.Replace(invoiceApply, ":1,", fmt.Sprintf(":%d,", id), 1), 409)
	}
	h.check(2, userInvoices, strings.Replace(invoiceApply, ":1,", ":3,", 1), 409)
	h.check(1, userInvoices, strings.Replace(invoiceApply, `"2"`, `"0"`, 1), 409)
	invoiceBalance(t, db, 10, 0)
	h.race(1, userInvoices, invoiceApply, 201)
	invoiceBalance(t, db, 8, 1)
	require.Equal(t, int64(0), h.check(2, userInvoices, "", 200).Get("total").Int())
	id := h.check(9, adminInvoices+"?status=pending&keyword=Acme", "", 200).Get("items.0.id").String()
	decision := adminInvoices + "/" + id + "/decision"
	changed := strings.Replace(invoiceConfig, `"fixed_fee":2`, `"fixed_fee":5`, 1)
	h.check(9, adminInvoices+"/settings", strings.Replace(changed, "true", "false", 1), 200)
	h.check(1, userInvoices, "", 403)
	h.race(9, decision, rejectInvoice, 200)
	invoiceBalance(t, db, 10, 2)
	h.check(9, adminInvoices+"/settings", changed, 200)
	h.check(1, userInvoices, invoiceApply, 409)
	fresh := strings.Replace(invoiceApply, "{", `{"previous_id":`+id+",", 1)
	h.check(1, userInvoices, fresh, 409)
	fresh = strings.Replace(fresh, `"2"`, `"5"`, 1)
	next := h.check(1, userInvoices, fresh, 201).Get("id").String()
	h.check(9, adminInvoices+"/"+next+"/decision", issueInvoice, 200)
	h.check(9, adminInvoices+"/"+next+"/decision", rejectInvoice, 409)
	invoiceBalance(t, db, 5, 3)
	history := h.check(1, userInvoices, "", 200)
	require.Equal(t, int64(2), history.Get("total").Int())
	require.Equal(t, "INV0001", history.Get("items.0.invoice_no").String())
	require.Equal(t, "请核对税号", history.Get("items.1.reason").String())
	require.False(t, history.Get("items.1.eligible").Bool())
	require.Equal(t, int64(1), h.check(1, userInvoices+"/orders", "", 200).Get("total").Int())
}

func TestInvoicePostgresRollback(t *testing.T) {
	db := invoiceDBFixture(t)
	h := invoiceHTTP{t, invoiceRouter(t, db)}
	h.check(9, adminInvoices+"/settings", invoiceConfig, 200)
	_, err := db.Exec(`ALTER TABLE redeem_codes ADD CONSTRAINT simulate_failure CHECK (value>0)`)
	require.NoError(t, err)
	h.check(1, userInvoices, invoiceApply, 500)
	invoiceBalance(t, db, 10, 0)
	require.Zero(t, h.check(1, userInvoices, "", 200).Get("total").Int())
	_, err = db.Exec(`ALTER TABLE redeem_codes DROP CONSTRAINT simulate_failure; ALTER TABLE redeem_codes ADD CONSTRAINT simulate_failure CHECK(value<0)`)
	require.NoError(t, err)
	payload := strings.Replace(strings.Replace(invoiceApply, ":1,", ":2,", 1), `"2"`, `"3.125"`, 1)
	id := h.check(1, userInvoices, payload, 201).Get("id").String()
	path := adminInvoices + "/" + id + "/decision"
	_, err = db.Exec(`UPDATE payment_orders SET status='REFUND_REQUESTED' WHERE id=2`)
	require.NoError(t, err)
	h.check(9, path, issueInvoice, 409)
	h.check(9, path, rejectInvoice, 500)
	invoiceBalance(t, db, 6.875, 1)
	require.Equal(t, "pending", h.check(1, userInvoices, "", 200).Get("items.0.status").String())
	_, err = db.Exec(`ALTER TABLE redeem_codes DROP CONSTRAINT simulate_failure`)
	require.NoError(t, err)
	h.check(9, path, rejectInvoice, 200)
	invoiceBalance(t, db, 10, 2)
}

func TestInvoicePostgresConcurrentOrders(t *testing.T) {
	db := invoiceDBFixture(t)
	h := invoiceHTTP{t, invoiceRouter(t, db)}
	_, err := db.Exec(`UPDATE users SET balance=2 WHERE id=1`)
	require.NoError(t, err)
	h.check(9, adminInvoices+"/settings", strings.Replace(invoiceConfig, "1000", "1200", 1), 200)
	h.check(9, adminInvoices+"/settings", `{"enabled":false}`, 400)
	var wg sync.WaitGroup
	var results [2]int
	for i := range results {
		wg.Go(func() {
			payload := strings.Replace(invoiceApply, ":1,", fmt.Sprintf(":%d,", i+1), 1)
			results[i] = h.send(1, userInvoices, payload).Code
		})
	}
	wg.Wait()
	require.ElementsMatch(t, []int{201, 409}, results)
	invoiceBalance(t, db, 0, 1)
	require.Equal(t, int64(1), h.check(1, userInvoices, "", 200).Get("total").Int())
}

func TestInvoicePostgresFreePersonal(t *testing.T) {
	db := invoiceDBFixture(t)
	h := invoiceHTTP{t, invoiceRouter(t, db)}
	h.check(9, adminInvoices+"/settings", strings.Replace(invoiceConfig, `"fixed_fee":2`, `"fixed_fee":0`, 1), 200)
	body := `{"order_id":1,"title":"Test","tax_id":"ignored","kind":"personal","email":"me@example.org","expected_fee":"0"}`
	h.check(1, userInvoices, body, 201)
	item := h.check(1, userInvoices, "", 200).Get("items.0")
	require.Empty(t, item.Get("tax_id").String())
	h.check(9, adminInvoices+"/"+item.Get("id").String()+"/decision", rejectInvoice, 200)
	invoiceBalance(t, db, 10, 0)
}
