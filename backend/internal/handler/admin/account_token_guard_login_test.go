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

type guardLoginHandlerSettings struct{ service.SettingRepository }

func (guardLoginHandlerSettings) GetValue(context.Context, string) (string, error) {
	return `{"enabled":false,"auto_relogin":false,"relogin_accounts":[{"email":"user@example.com","password":"test-only","mfa_secret":"test-only"}]}`, nil
}

func tokenGuardLoginTestRouter(svc *service.AccountTokenGuardService, observer bool) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	if observer {
		router.Use(func(c *gin.Context) {
			c.Request = c.Request.WithContext(service.WithObserverScope(c.Request.Context(), []int64{1}))
		})
	}
	h := NewAccountTokenGuardHandler(svc)
	router.POST("/login", h.Login)
	router.GET("/login-jobs/:id", h.LoginJob)
	router.POST("/login-jobs/:id/cancel", h.CancelLogin)
	return router
}

func TestAccountTokenGuardLoginHandlerValidatesAndRejectsObserver(t *testing.T) {
	svc := service.NewAccountTokenGuardService(guardLoginHandlerSettings{}, nil, nil, nil, nil, nil)
	defer svc.Stop()
	for _, test := range []struct {
		body     string
		observer bool
		status   int
	}{
		{"invalid-json", false, 400}, {`{}`, false, 400},
		{`{"email":"invalid"}`, false, 400}, {`{"email":"missing@example.com"}`, false, 400},
		{`{"email":"user@example.com"}`, true, 403},
	} {
		router := tokenGuardLoginTestRouter(svc, test.observer)
		request := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(test.body))
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		require.Equal(t, test.status, response.Code, response.Body.String())
	}
}

func TestAccountTokenGuardLoginHandlerAcceptsJobAndReturnsSafeResult(t *testing.T) {
	svc := service.NewAccountTokenGuardService(guardLoginHandlerSettings{}, nil, nil, nil, nil, nil)
	defer svc.Stop()
	router := tokenGuardLoginTestRouter(svc, false)
	request := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(`{"email":"user@example.com"}`))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	require.Equal(t, http.StatusAccepted, response.Code)
	var result struct {
		Data service.AccountTokenGuardLoginJob `json:"data"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &result))
	require.NotEmpty(t, result.Data.ID)
	require.NotContains(t, response.Body.String(), "test-only")
	require.Eventually(t, func() bool {
		job, ok := svc.CredentialLoginJob(result.Data.ID)
		return ok && job.Status == service.AccountTokenGuardJobFailed
	}, time.Second, time.Millisecond)
	response = httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/login-jobs/"+result.Data.ID, nil))
	require.Equal(t, http.StatusOK, response.Code)
	require.NotContains(t, response.Body.String(), "test-only")
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		path := "/login-jobs/unknown"
		if method == http.MethodPost {
			path += "/cancel"
		}
		response = httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(method, path, nil))
		require.Equal(t, http.StatusNotFound, response.Code)
	}
}
