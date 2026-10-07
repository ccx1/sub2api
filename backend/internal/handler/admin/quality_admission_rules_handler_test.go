//go:build unit

package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type admissionRuleHandlerRepo struct {
	admissionHandlerRepo
	rules                      map[int64]service.QualityAdmissionPolicy
	deletedID, deletedRevision int64
	deleteErr                  error
}

func (r *admissionRuleHandlerRepo) ListRules(context.Context) ([]service.QualityAdmissionPolicy, error) {
	return []service.QualityAdmissionPolicy{r.rules[7]}, nil
}
func (r *admissionRuleHandlerRepo) GetRule(_ context.Context, id int64) (*service.QualityAdmissionPolicy, error) {
	p, exists := r.rules[id]
	if !exists {
		return nil, infraerrors.NotFound("QUALITY_ADMISSION_NOT_FOUND", "missing")
	}
	return &p, nil
}
func (r *admissionRuleHandlerRepo) SaveRule(_ context.Context, p *service.QualityAdmissionPolicy) (*service.QualityAdmissionPolicy, error) {
	r.saved = p
	return p, nil
}
func (r *admissionRuleHandlerRepo) DeleteRule(_ context.Context, id, revision int64) error {
	r.deletedID, r.deletedRevision = id, revision
	return r.deleteErr
}
func (r *admissionRuleHandlerRepo) RuleSnapshot(ctx context.Context, id int64, page, size int) (*service.QualityAdmissionSnapshot, error) {
	p, err := r.GetRule(ctx, id)
	if err != nil {
		return nil, err
	}
	return &service.QualityAdmissionSnapshot{Policy: *p, Page: page, PageSize: size}, nil
}

func admissionRulesHandlerRouter() (*gin.Engine, *admissionRuleHandlerRepo) {
	p := service.DefaultQualityAdmissionPolicy()
	p.ID, p.Revision = 7, 3
	repo := &admissionRuleHandlerRepo{rules: map[int64]service.QualityAdmissionPolicy{7: p}}
	h := NewQualityAdmissionHandler(service.NewQualityAdmissionService(service.QualityAdmissionDependencies{Repository: repo}))
	r := gin.New()
	r.GET("/rules", h.List)
	r.POST("/rules", h.Create)
	r.GET("/rules/:id", h.GetRule)
	r.PUT("/rules/:id", h.UpdateRule)
	r.DELETE("/rules/:id", h.DeleteRule)
	return r, repo
}

func performAdmissionRequest(router *gin.Engine, method, path string, value any) *httptest.ResponseRecorder {
	body, _ := json.Marshal(value)
	request := httptest.NewRequest(method, path, strings.NewReader(string(body)))
	request.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, request)
	return w
}

func TestQualityAdmissionRulesHandlerCRUDAndWrappedContract(t *testing.T) {
	router, repo := admissionRulesHandlerRouter()
	w := performAdmissionRequest(router, http.MethodGet, "/rules", nil)
	require.Equal(t, http.StatusOK, w.Code)
	var list struct {
		Data service.QualityAdmissionRules `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &list))
	require.Len(t, list.Data.Items, 1)
	require.Equal(t, 15, list.Data.Defaults.RequiredPasses)
	p := service.DefaultQualityAdmissionPolicy()
	w = performAdmissionRequest(router, http.MethodPost, "/rules", p)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Zero(t, repo.saved.ID)
	p = repo.rules[7]
	p.Name = "updated"
	w = performAdmissionRequest(router, http.MethodPut, "/rules/7", p)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Equal(t, int64(7), repo.saved.ID)
	require.Equal(t, int64(3), repo.saved.Revision)
	w = performAdmissionRequest(router, http.MethodGet, "/rules/7?page=2&page_size=8", nil)
	require.Equal(t, http.StatusOK, w.Code)
	var snapshot struct {
		Data service.QualityAdmissionSnapshot `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &snapshot))
	require.Equal(t, 2, snapshot.Data.Page)
	require.Equal(t, int64(7), snapshot.Data.Policy.ID)
	w = performAdmissionRequest(router, http.MethodDelete, "/rules/7?revision=3", nil)
	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, int64(7), repo.deletedID)
	require.Equal(t, int64(3), repo.deletedRevision)
}

func TestQualityAdmissionRulesHandlerRejectsWrongIDOrRevision(t *testing.T) {
	for _, tc := range []struct {
		method, path string
		id, revision int64
	}{
		{http.MethodPost, "/rules", 7, 0}, {http.MethodPost, "/rules", 0, 3},
		{http.MethodPut, "/rules/7", 8, 3}, {http.MethodPut, "/rules/7", 0, 3},
		{http.MethodGet, "/rules/0", 0, 0}, {http.MethodGet, "/rules/no", 0, 0},
		{http.MethodGet, "/rules/7?page_size=0", 0, 0},
		{http.MethodDelete, "/rules/7", 0, 0}, {http.MethodDelete, "/rules/7?revision=-1", 0, 0},
	} {
		router, repo := admissionRulesHandlerRouter()
		p := service.DefaultQualityAdmissionPolicy()
		p.ID, p.Revision = tc.id, tc.revision
		w := performAdmissionRequest(router, tc.method, tc.path, p)
		require.Equal(t, http.StatusBadRequest, w.Code, tc.path+": "+w.Body.String())
		require.Nil(t, repo.saved)
		require.Zero(t, repo.deletedID)
	}
}

func TestQualityAdmissionRulesHandlerPreservesMissingAndOwnershipErrors(t *testing.T) {
	router, repo := admissionRulesHandlerRouter()
	w := performAdmissionRequest(router, http.MethodGet, "/rules/9", nil)
	require.Equal(t, http.StatusNotFound, w.Code)
	repo.deleteErr = infraerrors.Conflict("QUALITY_ADMISSION_RULE_OWNED", "owned membership")
	w = performAdmissionRequest(router, http.MethodDelete, "/rules/7?revision=3", nil)
	require.Equal(t, http.StatusConflict, w.Code)
	require.Contains(t, w.Body.String(), "QUALITY_ADMISSION_RULE_OWNED")
	require.NotContains(t, w.Body.String(), "QUALITY_ADMISSION_REVISION")
}
