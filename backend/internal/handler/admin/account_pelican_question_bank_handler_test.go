package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type pelicanBankHandlerStore struct {
	bank   *service.PelicanQuestionBank
	writes int
}

func (r *pelicanBankHandlerStore) BankAt(context.Context, time.Time) (*service.PelicanQuestionBank, error) {
	return r.bank, nil
}

func (r *pelicanBankHandlerStore) Publish(_ context.Context, bank *service.PelicanQuestionBank) error {
	if r.bank != nil && bank.Revision != r.bank.Revision+1 {
		return service.ErrPelicanBankConflict
	}
	r.writes++
	r.bank = bank
	return nil
}

func bankHandlerFixture() (*gin.Engine, *pelicanBankHandlerStore) {
	repo := &pelicanBankHandlerStore{}
	svc := &service.AccountTestService{}
	svc.SetPelicanQuestionBankRepository(repo)
	h := &AccountHandler{accountTestService: svc}
	r := gin.New()
	r.GET("/bank", h.GetPelicanQuestionBank)
	r.PUT("/bank", h.UpdatePelicanQuestionBank)
	r.GET("/question", h.NewPelicanQuestion)
	r.POST("/accounts/:id/pelican-test", h.PelicanTest)
	return r, repo
}

func bankRequest(r *gin.Engine, method, path, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	return w
}

func TestPelicanQuestionBankHTTPPublishesAndRejectsStaleEdit(t *testing.T) {
	r, repo := bankHandlerFixture()
	response := bankRequest(r, http.MethodGet, "/bank", "")
	require.Equal(t, http.StatusOK, response.Code)
	var original struct {
		Data service.PelicanQuestionBank `json:"data"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &original))
	require.Len(t, original.Data.Questions, 4)
	response = bankRequest(r, http.MethodPut, "/bank", `{"revision":0,"questions":[{"id":"","prompt":"draw a wheel","criteria":[]}]}`)
	require.Equal(t, http.StatusOK, response.Code)
	require.Equal(t, 1, repo.writes)
	require.EqualValues(t, 1, repo.bank.Revision)
	require.NotEmpty(t, repo.bank.Questions[0].ID)
	response = bankRequest(r, http.MethodPut, "/bank", `{"revision":0,"questions":[{"id":"","prompt":"second editor","criteria":[]}]}`)
	require.Equal(t, http.StatusConflict, response.Code)
	require.Contains(t, response.Body.String(), "PELICAN_BANK_CONFLICT")
	require.Equal(t, 1, repo.writes)
	response = bankRequest(r, http.MethodPut, "/bank", `{`)
	require.Equal(t, http.StatusBadRequest, response.Code)
	response = bankRequest(r, http.MethodPut, "/bank", `{"revision":1,"questions":[]}`)
	require.Equal(t, http.StatusBadRequest, response.Code)
}

func TestPelicanQuestionBankHTTPManualRoundAndInvalidReferenceStopsBeforeForward(t *testing.T) {
	r, repo := bankHandlerFixture()
	response := bankRequest(r, http.MethodGet, "/question", "")
	require.Equal(t, http.StatusOK, response.Code)
	var issued struct {
		Data service.PelicanTestConfig `json:"data"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &issued))
	require.Equal(t, service.PelicanPromptModeRandom, issued.Data.PromptMode)
	require.NotNil(t, issued.Data.PelicanQuestion)
	require.Contains(t, issued.Data.ActualPrompt, service.PelicanDeliveryContract)
	request := map[string]any{"model_id": "test-model", "prompt": "client override", "pelican_question": issued.Data.PelicanQuestion}
	request["pelican_question"].(*service.PelicanQuestion).ID = "forged"
	raw, err := json.Marshal(request)
	require.NoError(t, err)
	response = bankRequest(r, http.MethodPost, "/accounts/42/pelican-test", string(raw))
	require.Equal(t, http.StatusBadRequest, response.Code)
	require.Contains(t, response.Body.String(), "PELICAN_QUESTION_STALE")
	require.Zero(t, repo.writes)
	response = bankRequest(r, http.MethodPost, "/accounts/42/pelican-test", `{"model_id":"test-model","pelican_question":{"round_id":"invalid"}}`)
	require.Equal(t, http.StatusBadRequest, response.Code)
	response = bankRequest(r, http.MethodPost, "/accounts/42/pelican-test", `{"model_id":"test-model"}`)
	require.Equal(t, http.StatusBadRequest, response.Code)
}
