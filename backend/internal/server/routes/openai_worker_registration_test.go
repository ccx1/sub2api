package routes

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestOpenAIWorkerRoutesChooseOneProtocolOwner(t *testing.T) {
	for _, test := range []struct {
		name         string
		unified      bool
		excel        bool
		count        int
		runtimeOwner string
	}{
		{"both", true, true, 14, ".RuntimeSettings-fm"},
		{"unified", true, false, 14, ".RuntimeSettings-fm"},
		{"legacy Excel", false, true, 5, ".WorkerRuntime-fm"},
		{"disabled", false, false, 0, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			h := &handler.Handlers{Admin: &handler.AdminHandlers{}}
			if test.unified {
				h.Admin.OpenAIOAuthReauth = &admin.OpenAIOAuthReauthHandler{}
			}
			if test.excel {
				h.Admin.OpenAIExcelOAuth = &admin.OpenAIExcelOAuthHandler{}
			}
			router := gin.New()
			v1 := router.Group("/api/v1")
			require.NotPanics(t, func() {
				registerOpenAIOAuthReauthWorkerRoutes(v1, h)
				RegisterExcelOAuthWorkerRoutes(v1, h)
			})
			require.Len(t, router.Routes(), test.count)
			for _, route := range router.Routes() {
				if strings.HasSuffix(route.Path, "/runtime-settings") {
					require.True(t, strings.HasSuffix(route.Handler, test.runtimeOwner), route.Handler)
				}
			}
		})
	}
}

func TestOpenAIWorkerRouteAuthenticationSurvivesCoexistence(t *testing.T) {
	t.Setenv("OPENAI_REAUTH_WORKER_TOKEN", strings.Repeat("w", 32))
	h := &handler.Handlers{Admin: &handler.AdminHandlers{
		OpenAIOAuthReauth: &admin.OpenAIOAuthReauthHandler{},
		OpenAIExcelOAuth:  &admin.OpenAIExcelOAuthHandler{},
	}}
	router := gin.New()
	v1 := router.Group("/api/v1")
	registerOpenAIOAuthReauthWorkerRoutes(v1, h)
	RegisterExcelOAuthWorkerRoutes(v1, h)
	for _, suffix := range []string{"runtime-settings", "claim", "1/progress", "1/credentials", "1/fail"} {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "/api/v1/internal/openai-reauth/"+suffix, strings.NewReader("{}"))
		router.ServeHTTP(recorder, request)
		require.Equal(t, http.StatusUnauthorized, recorder.Code, suffix)
	}
}
