package admin

import (
	"crypto/subtle"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/gin-gonic/gin"
)

type excelWorkerRequest struct {
	WorkerID    string         `json:"worker_id"`
	Stage       string         `json:"stage"`
	Credentials map[string]any `json:"credentials"`
}

// 单用途 Worker 密钥仅授权 Excel 任务，不接受管理 JWT 或导出任意账号凭据。
func excelWorkerAuthorized(c *gin.Context) bool {
	expected := strings.TrimSpace(os.Getenv("OPENAI_REAUTH_WORKER_TOKEN"))
	provided := c.GetHeader("X-OpenAI-Reauth-Worker-Token")
	if len(expected) < 32 || subtle.ConstantTimeCompare([]byte(expected), []byte(provided)) != 1 {
		response.Error(c, http.StatusUnauthorized, "Worker authentication failed")
		return false
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 2<<20)
	return true
}

func excelWorkerInput(c *gin.Context) (excelWorkerRequest, bool) {
	var request excelWorkerRequest
	if !excelWorkerAuthorized(c) {
		return request, false
	}
	if c.ShouldBindJSON(&request) != nil || strings.TrimSpace(request.WorkerID) == "" || len(request.WorkerID) > 128 {
		response.BadRequest(c, "Invalid worker request")
		return request, false
	}
	return request, true
}

func (h *OpenAIExcelOAuthHandler) WorkerRuntime(c *gin.Context) {
	if !excelWorkerAuthorized(c) {
		return
	}
	response.Success(c, gin.H{"worker_concurrency": nil})
}
func (h *OpenAIExcelOAuthHandler) WorkerClaim(c *gin.Context) {
	r, ok := excelWorkerInput(c)
	if !ok {
		return
	}
	claim, err := h.grants.Claim(c.Request.Context(), r.WorkerID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, claim)
}
func (h *OpenAIExcelOAuthHandler) WorkerCredentials(c *gin.Context) {
	r, ok := excelWorkerInput(c)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 || len(r.Credentials) == 0 {
		response.BadRequest(c, "Invalid authorization result")
		return
	}
	task, err := h.grants.CompleteTask(c.Request.Context(), id, r.WorkerID, r.Credentials)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, task)
}
func (h *OpenAIExcelOAuthHandler) WorkerProgress(c *gin.Context) {
	r, ok := excelWorkerInput(c)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid task ID")
		return
	}
	if err = h.grants.TaskProgress(c.Request.Context(), id, r.WorkerID, r.Stage); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"updated": true})
}
func (h *OpenAIExcelOAuthHandler) WorkerFail(c *gin.Context) {
	r, ok := excelWorkerInput(c)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid task ID")
		return
	}
	if err = h.grants.TaskFail(c.Request.Context(), id, r.WorkerID); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"updated": true})
}
