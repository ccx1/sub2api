package admin

import (
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/gin-gonic/gin"
)

func (h *AccountHandler) TestModelTrace(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid account ID")
		return
	}
	var request struct {
		ModelID         string `json:"model_id"`
		ReasoningEffort string `json:"reasoning_effort"`
	}
	if c.ShouldBindJSON(&request) != nil || strings.TrimSpace(request.ModelID) == "" {
		response.BadRequest(c, "model_id is required")
		return
	}
	if h.accountTestService == nil {
		response.Error(c, 503, "ModelTrace service unavailable")
		return
	}
	if err = h.accountTestService.TestModelTraceAccountConnection(c, id, request.ModelID, request.ReasoningEffort); err != nil && !c.Writer.Written() {
		response.ErrorFrom(c, err)
	}
}
