package admin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type accountDeleteProxyService struct {
	*batchDeleteAdminService
	account      *service.Account
	lookupError  error
	proxyIDs     []int64
	proxyResult  *service.ProxyBatchDeleteResult
	proxyError   error
	cleanupCalls int
}

func (s *accountDeleteProxyService) GetAccount(context.Context, int64) (*service.Account, error) {
	return s.account, s.lookupError
}

func (s *accountDeleteProxyService) BatchDeleteProxies(_ context.Context, ids []int64) (*service.ProxyBatchDeleteResult, error) {
	s.cleanupCalls++
	s.proxyIDs = append([]int64{}, ids...)
	if s.proxyResult != nil || s.proxyError != nil {
		return s.proxyResult, s.proxyError
	}
	return &service.ProxyBatchDeleteResult{DeletedIDs: ids}, nil
}

func newAccountDeleteProxyService() *accountDeleteProxyService {
	return &accountDeleteProxyService{batchDeleteAdminService: &batchDeleteAdminService{
		stubAdminService: newStubAdminService(),
	}}
}

func runAccountDeleteRequest(t *testing.T, svc *accountDeleteProxyService, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	router := gin.New()
	h := &AccountHandler{adminService: svc}
	router.DELETE("/accounts/:id", h.Delete)
	router.POST("/accounts/batch-delete", h.BatchDelete)
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestAccountDeleteProxyOptInAndCurrentEgress(t *testing.T) {
	fixedID := int64(10)
	for _, tc := range []struct {
		name  string
		query string
		extra map[string]any
		want  []int64
	}{
		{name: "old request preserves proxy"},
		{name: "explicit false preserves proxy", query: "?delete_proxy=false"},
		{name: "fixed proxy", query: "?delete_proxy=true", want: []int64{10}},
		{name: "random current egress only", query: "?delete_proxy=true", extra: map[string]any{
			"proxy_mode": "random", "random_proxy_pool_ids": []int64{11, 12, 13},
			"random_proxy_last_used": map[string]any{"proxy_id": float64(12)},
		}, want: []int64{12}},
		{name: "random direct ignores stale fixed proxy", query: "?delete_proxy=true", extra: map[string]any{
			"proxy_mode": "random", "random_proxy_last_used": map[string]any{"proxy_id": nil},
		}},
		{name: "random no usage", query: "?delete_proxy=true", extra: map[string]any{"proxy_mode": "random"}},
		{name: "random malformed usage", query: "?delete_proxy=true", extra: map[string]any{
			"proxy_mode": "random", "random_proxy_last_used": map[string]any{"proxy_id": 1.5},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := newAccountDeleteProxyService()
			svc.account = &service.Account{ID: 1, ProxyID: &fixedID, Extra: tc.extra}
			rec := runAccountDeleteRequest(t, svc, http.MethodDelete, "/accounts/1"+tc.query, "")
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			require.Equal(t, []int64{1}, svc.deletedIDs)
			require.Equal(t, tc.want, svc.proxyIDs)
		})
	}
}

func TestAccountDeleteProxyFailureBoundaries(t *testing.T) {
	proxyID := int64(10)
	for _, tc := range []struct {
		name        string
		query       string
		lookupError error
		deleteError error
		status      int
	}{
		{name: "invalid option", query: "?delete_proxy=maybe", status: http.StatusBadRequest},
		{name: "lookup failed", query: "?delete_proxy=true", lookupError: errors.New("read failed"), status: http.StatusInternalServerError},
		{name: "delete failed", query: "?delete_proxy=true", deleteError: errors.New("delete failed"), status: http.StatusInternalServerError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := newAccountDeleteProxyService()
			svc.account = &service.Account{ID: 1, ProxyID: &proxyID}
			svc.lookupError = tc.lookupError
			svc.deleteErrorsByID = map[int64]error{1: tc.deleteError}
			rec := runAccountDeleteRequest(t, svc, http.MethodDelete, "/accounts/1"+tc.query, "")
			require.Equal(t, tc.status, rec.Code)
			require.Zero(t, svc.cleanupCalls)
			if tc.deleteError == nil {
				require.Empty(t, svc.deletedIDs)
			}
		})
	}
}

func TestAccountDeleteProxyCleanupFailureKeepsAccountSuccess(t *testing.T) {
	proxyID := int64(10)
	for _, cleanupError := range []error{nil, errors.New("cleanup unavailable")} {
		svc := newAccountDeleteProxyService()
		svc.account = &service.Account{ID: 1, ProxyID: &proxyID}
		svc.proxyError = cleanupError
		svc.proxyResult = &service.ProxyBatchDeleteResult{Skipped: []service.ProxyBatchDeleteSkipped{{ID: 10, Reason: "proxy in use"}}}
		rec := runAccountDeleteRequest(t, svc, http.MethodDelete, "/accounts/1?delete_proxy=true", "")
		require.Equal(t, http.StatusOK, rec.Code)
		var payload struct {
			Data struct {
				Cleanup service.ProxyBatchDeleteResult `json:"proxy_cleanup"`
			} `json:"data"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &payload))
		require.Len(t, payload.Data.Cleanup.Skipped, 1)
		require.Equal(t, int64(10), payload.Data.Cleanup.Skipped[0].ID)
		require.Empty(t, payload.Data.Cleanup.DeletedIDs)
	}
}

func TestAccountBatchDeleteProxyOnlySuccessfulAccountsAndDeduplicates(t *testing.T) {
	sharedID, failedID := int64(10), int64(20)
	svc := newAccountDeleteProxyService()
	svc.accountsByID = map[int64]*service.Account{
		1: {ID: 1, ProxyID: &sharedID},
		2: {ID: 2, Extra: map[string]any{"proxy_mode": "random", "random_proxy_last_used": map[string]any{"proxy_id": 10}}},
		3: {ID: 3, ProxyID: &failedID},
	}
	svc.deleteErrorsByID = map[int64]error{3: errors.New("delete failed")}
	rec := runAccountDeleteRequest(t, svc, http.MethodPost, "/accounts/batch-delete", `{"account_ids":[1,2,3,99],"delete_proxy":true}`)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, []int64{10}, svc.proxyIDs)
	require.Equal(t, 1, svc.cleanupCalls)
	require.JSONEq(t, `{"code":0,"message":"success","data":{"total":4,"success":2,"failed":2,"success_ids":[1,2],"failed_ids":[3,99],"errors":[{"account_id":3,"error":"delete failed"},{"account_id":99,"error":"account not found"}],"proxy_cleanup":{"deleted_ids":[10],"skipped":null}}}`, rec.Body.String())
}
