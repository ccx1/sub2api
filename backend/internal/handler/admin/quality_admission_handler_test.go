//go:build unit

package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type admissionHandlerRepo struct {
	saved *service.QualityAdmissionPolicy
}

func (*admissionHandlerRepo) GetPolicy(context.Context) (*service.QualityAdmissionPolicy, error) {
	p := service.DefaultQualityAdmissionPolicy()
	return &p, nil
}
func (r *admissionHandlerRepo) SavePolicy(_ context.Context, p *service.QualityAdmissionPolicy) (*service.QualityAdmissionPolicy, error) {
	r.saved = p
	return p, nil
}
func (*admissionHandlerRepo) Snapshot(_ context.Context, page, size int) (*service.QualityAdmissionSnapshot, error) {
	return &service.QualityAdmissionSnapshot{Policy: service.DefaultQualityAdmissionPolicy(), Items: []service.QualityAdmissionCandidate{}, Page: page, PageSize: size}, nil
}
func (*admissionHandlerRepo) Reconcile(context.Context) error { return nil }
func (*admissionHandlerRepo) Claim(context.Context) (*service.QualityAdmissionClaim, error) {
	return nil, nil
}
func (*admissionHandlerRepo) Complete(context.Context, *service.QualityAdmissionClaim, *service.QualityAdmissionResult) error {
	return nil
}

func admissionHandlerRouter() (*gin.Engine, *admissionHandlerRepo) {
	repo := &admissionHandlerRepo{}
	h := NewQualityAdmissionHandler(service.NewQualityAdmissionService(service.QualityAdmissionDependencies{Repository: repo}))
	r := gin.New()
	r.GET("/quality-admission", h.Get)
	r.PUT("/quality-admission", h.Update)
	return r, repo
}

func TestQualityAdmissionHandlerWrappedResponses(t *testing.T) {
	router, repo := admissionHandlerRouter()
	get := httptest.NewRecorder()
	router.ServeHTTP(get, httptest.NewRequest(http.MethodGet, "/quality-admission?page=2&page_size=10", nil))
	require.Equal(t, http.StatusOK, get.Code)
	var body struct {
		Code int                              `json:"code"`
		Data service.QualityAdmissionSnapshot `json:"data"`
	}
	require.NoError(t, json.Unmarshal(get.Body.Bytes(), &body))
	require.Equal(t, 2, body.Data.Page)
	require.Equal(t, 10, body.Data.PageSize)
	p := service.DefaultQualityAdmissionPolicy()
	p.Generation = 99
	raw, err := json.Marshal(p)
	require.NoError(t, err)
	put := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPut, "/quality-admission", strings.NewReader(string(raw)))
	request.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(put, request)
	require.Equal(t, http.StatusOK, put.Code, put.Body.String())
	require.NotNil(t, repo.saved)
	require.Zero(t, repo.saved.Generation)
	require.Contains(t, put.Body.String(), `"data"`)
}

func TestQualityAdmissionHandlerRejectsMalformedOrPartialPolicy(t *testing.T) {
	for _, body := range []string{`null`, `[]`, `{}`, `{"max_members":NaN}`, `{"max_members":10.5}`, `{"enabled":true} {}`, `{"bogus":true}`} {
		t.Run(body, func(t *testing.T) {
			router, repo := admissionHandlerRouter()
			w := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodPut, "/quality-admission", strings.NewReader(body))
			r.Header.Set("Content-Type", "application/json")
			router.ServeHTTP(w, r)
			require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
			require.Nil(t, repo.saved)
		})
	}
}

func TestQualityAdmissionHandlerRejectsInvalidPagination(t *testing.T) {
	for _, query := range []string{"page=-1", "page=no", "page_size=101", "page_size=0", "page=99999999999999999999999999"} {
		router, _ := admissionHandlerRouter()
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/quality-admission?"+query, nil))
		require.Equal(t, http.StatusBadRequest, w.Code)
	}
}
