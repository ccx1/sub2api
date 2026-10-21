package admin

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestExcelWorkerAuthenticationFailClosed(t *testing.T) {
	for _, configured := range []string{"", "too-short", strings.Repeat("x", 32)} {
		t.Setenv("OPENAI_REAUTH_WORKER_TOKEN", configured)
		for _, provided := range []string{"", strings.Repeat("y", 32), strings.Repeat("x", 32)} {
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodPost, "/claim", strings.NewReader(`{}`))
			c.Request.Header.Set("X-OpenAI-Reauth-Worker-Token", provided)
			allowed := excelWorkerAuthorized(c)
			require.Equal(t, len(configured) >= 32 && configured == provided, allowed)
			if !allowed {
				require.Equal(t, http.StatusUnauthorized, rec.Code)
				require.NotContains(t, rec.Body.String(), provided+"private")
			}
		}
	}
}
