package admin

import (
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type OpenAIExcelOAuthHandler struct {
	grants *service.OpenAIExcelOAuthService
	oauth  *service.OpenAIOAuthService
}

func NewOpenAIExcelOAuthHandler(grants *service.OpenAIExcelOAuthService, oauth *service.OpenAIOAuthService) *OpenAIExcelOAuthHandler {
	return &OpenAIExcelOAuthHandler{grants: grants, oauth: oauth}
}

// 写入口必须置于管理员 + step-up 路由；观察员不能读取或变更授权。
func excelGrantAccountID(c *gin.Context) (int64, bool) {
	if _, observer := service.ObserverGroupIDs(c.Request.Context()); observer {
		response.ErrorFrom(c, service.ErrObserverScope)
		return 0, false
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid account ID")
		return 0, false
	}
	return id, true
}

func (h *OpenAIExcelOAuthHandler) State(c *gin.Context) {
	id, ok := excelGrantAccountID(c)
	if !ok {
		return
	}
	state, err := h.grants.State(c.Request.Context(), id)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, state)
}

func (h *OpenAIExcelOAuthHandler) Configure(c *gin.Context) {
	id, ok := excelGrantAccountID(c)
	if !ok {
		return
	}
	var request service.OpenAIExcelLoginConfig
	if err := c.ShouldBindJSON(&request); err != nil {
		response.BadRequest(c, "Invalid Excel login configuration")
		return
	}
	if err := h.grants.ConfigureLogin(c.Request.Context(), id, request); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"saved": true})
}

func (h *OpenAIExcelOAuthHandler) LoginState(c *gin.Context) {
	id, ok := excelGrantAccountID(c)
	if !ok {
		return
	}
	state, err := h.grants.LoginState(c.Request.Context(), id)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, state)
}

func (h *OpenAIExcelOAuthHandler) Task(c *gin.Context) {
	id, ok := excelGrantAccountID(c)
	if !ok {
		return
	}
	state, err := h.grants.TaskState(c.Request.Context(), id)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, state)
}

func (h *OpenAIExcelOAuthHandler) Save(c *gin.Context) {
	id, ok := excelGrantAccountID(c)
	if !ok {
		return
	}
	var request struct {
		Revision    *string        `json:"expected_revision" binding:"required"`
		Credentials map[string]any `json:"credentials" binding:"required"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		response.BadRequest(c, "Excel credentials and expected_revision are required")
		return
	}
	state, err := h.grants.SaveGrant(c.Request.Context(), id, *request.Revision, request.Credentials)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, state)
}

func (h *OpenAIExcelOAuthHandler) Exchange(c *gin.Context) {
	id, ok := excelGrantAccountID(c)
	if !ok {
		return
	}
	var request struct {
		Revision    *string `json:"expected_revision" binding:"required"`
		SessionID   string  `json:"session_id" binding:"required"`
		Code        string  `json:"code" binding:"required"`
		State       string  `json:"state" binding:"required"`
		RedirectURI string  `json:"redirect_uri"`
		ProxyID     *int64  `json:"proxy_id"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		response.BadRequest(c, "Invalid Excel OAuth exchange request")
		return
	}
	info, err := h.oauth.ExchangeCode(c.Request.Context(), &service.OpenAIExchangeCodeInput{SessionID: request.SessionID, Code: request.Code, State: request.State, RedirectURI: request.RedirectURI, ProxyID: request.ProxyID})
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	state, err := h.grants.SaveGrant(c.Request.Context(), id, *request.Revision, h.oauth.BuildAccountCredentials(info))
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, state)
}
