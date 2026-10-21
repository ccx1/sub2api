package admin

import (
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/gin-gonic/gin"
)

// GetCodexTicketCoverage 仅查询本实例采样结果，不触发采集或模型请求。
func (h *AccountHandler) GetCodexTicketCoverage(c *gin.Context) {
	if h.codexTicketRetry == nil {
		response.Error(c, http.StatusServiceUnavailable, "Codex ticket coverage is unavailable")
		return
	}
	response.Success(c, h.codexTicketRetry.CodexTicketCoverageSnapshot())
}
