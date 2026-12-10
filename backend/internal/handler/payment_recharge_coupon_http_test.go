package handler_test

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/DATA-DOG/go-sqlmock"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type couponHTTPSettings struct{ service.SettingRepository }

func (couponHTTPSettings) GetMultiple(context.Context, []string) (map[string]string, error) {
	return map[string]string{service.SettingPaymentEnabled: "true"}, nil
}

func couponHTTPFixture(t *testing.T, userID int64) (*gin.Engine, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	t.Cleanup(func() { require.NoError(t, mock.ExpectationsWereMet()); _ = db.Close() })
	config := service.NewPaymentConfigService(nil, couponHTTPSettings{}, nil)
	svc := service.NewPaymentService(client, nil, nil, nil, nil, config, nil, nil, nil)
	h := handler.NewPaymentHandler(svc, config)
	r := gin.New()
	if userID != 0 {
		r.Use(func(c *gin.Context) {
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: userID})
			c.Next()
		})
	}
	r.GET("/coupons", h.ListMyCoupons)
	r.GET("/coupons/usage", h.ListMyCouponUsage)
	r.POST("/coupons/:id/quote", h.QuoteCoupon)
	r.POST("/admin/issue", admin.NewPaymentHandler(svc, config).IssueCoupons)
	return r, mock
}

func couponHTTP(t *testing.T, r *gin.Engine, method, url, body string, status int) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, url, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	require.Equal(t, status, w.Code, w.Body.String())
	var response map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &response))
	return w, response
}

func TestRechargeCouponHTTPAuthentication(t *testing.T) {
	r, _ := couponHTTPFixture(t, 0)
	couponHTTP(t, r, "GET", "/coupons", "", 401)
	couponHTTP(t, r, "GET", "/coupons/usage", "", 401)
	couponHTTP(t, r, "POST", "/coupons/8/quote", "{}", 401)
}

func TestRechargeCouponHTTPWalletAndQuote(t *testing.T) {
	r, mock := couponHTTPFixture(t, 12)
	mock.ExpectQuery("SELECT COUNT.*c.user_id=\\$1").WithArgs(12, 0, "available", "").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(3))
	now := time.Now().UTC()
	mock.ExpectQuery("SELECT c.id.*c.user_id=\\$1.*LIMIT \\$5 OFFSET \\$6").WithArgs(12, 0, "available", "", 2, 2).
		WillReturnRows(sqlmock.NewRows(strings.Fields("id template user email snapshot source status order expires used created orderstatus discount bonus")).
			AddRow(4, 2, 12, "masked@example.test", []byte(`{"name":"Credit"}`), "admin", "available", nil, now.Add(time.Hour), nil, now, "", 0, 0))
	w, res := couponHTTP(t, r, "GET", "/coupons?page=2&page_size=2&user_id=99&status=available", "", 200)
	require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
	data := res["data"].(map[string]any)
	require.Equal(t, float64(2), data["page"])
	require.Equal(t, float64(2), data["page_size"])
	require.Equal(t, float64(3), data["total"])
	item := data["items"].([]any)[0].(map[string]any)
	require.Equal(t, float64(12), item["user_id"])
	require.NotContains(t, w.Body.String(), "masked@example.test")
	couponHTTP(t, r, "GET", "/coupons?status=unexpected", "", 400)
	couponHTTP(t, r, "POST", "/coupons/bad/quote", "{}", 400)
	couponHTTP(t, r, "POST", "/coupons/8/quote", "{", 400)
	couponHTTP(t, r, "POST", "/coupons/8/quote", `{"amount":0,"payment_type":"alipay"}`, 400)
	mock.ExpectQuery("FROM user_recharge_coupons WHERE id=\\$1 AND user_id=\\$2").WithArgs(8, 12).WillReturnRows(sqlmock.NewRows([]string{"id"}))
	_, rejected := couponHTTP(t, r, "POST", "/coupons/8/quote", `{"amount":100,"payment_type":"alipay","user_id":99}`, 400)
	require.Equal(t, "COUPON_UNAVAILABLE", rejected["reason"])
}

func TestRechargeCouponHTTPAdminIssuance(t *testing.T) {
	r, mock := couponHTTPFixture(t, 1)
	couponHTTP(t, r, "POST", "/admin/issue", "{", 400)
	couponHTTP(t, r, "POST", "/admin/issue", `{"template_id":4,"user_ids":[12],"quantity":0}`, 400)
	const reqID = "coupon-http-test-batch-01"
	const body = `{"template_id":4,"user_ids":[12],"quantity":1,"request_id":"coupon-http-test-batch-01"}`
	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO recharge_coupon_issuances").WithArgs(reqID, sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte(body)))
	mock.ExpectQuery("SELECT request_hash,coupon_ids").WithArgs(reqID).WillReturnRows(sqlmock.NewRows([]string{"hash", "ids"}).AddRow(hash, nil))
	for range 2 {
		mock.ExpectExec("SELECT id FROM users").WithArgs(12).WillReturnResult(sqlmock.NewResult(0, 1))
	}
	mock.ExpectQuery("FROM recharge_coupon_templates WHERE id=\\$1 FOR UPDATE").WithArgs(4).WillReturnRows(sqlmock.NewRows(strings.Fields("id name kind currency min value max days stackable enabled maxissues userlimit issued")).AddRow(4, "Credit", "fixed", "CNY", 10, 2, 0, 7, false, true, 0, 0, 0))
	mock.ExpectQuery("SELECT id,user_id,template_id FROM user_recharge_coupons").WithArgs("admin:" + reqID + ":12:0").WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "template_id"}))
	mock.ExpectQuery("INSERT INTO user_recharge_coupons").WithArgs(4, 12, sqlmock.AnyArg(), "admin", "admin:"+reqID+":12:0", sqlmock.AnyArg(), sqlmock.AnyArg()).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(18))
	mock.ExpectExec("UPDATE recharge_coupon_templates").WithArgs(4).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE recharge_coupon_issuances").WithArgs(reqID, "[18]").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	_, res := couponHTTP(t, r, "POST", "/admin/issue", body, 200)
	require.Equal(t, map[string]any{"ids": []any{float64(18)}, "count": float64(1)}, res["data"])
}
