package admin

import (
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/handler/dto"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// AdminAPIKeyHandler handles admin API key management
type AdminAPIKeyHandler struct {
	adminService service.AdminService
}

// NewAdminAPIKeyHandler creates a new admin API key handler
func NewAdminAPIKeyHandler(adminService service.AdminService) *AdminAPIKeyHandler {
	return &AdminAPIKeyHandler{
		adminService: adminService,
	}
}

// AdminUpdateAPIKeyGroupRequest represents the request to update an API key.
type AdminUpdateAPIKeyGroupRequest struct {
	AllowedAccountIDs   *[]int64           `json:"allowed_account_ids"`
	ModelMapping        *map[string]string `json:"model_mapping"`
	ReasoningEffort     *string            `json:"reasoning_effort"`
	AllowLongContext    *bool              `json:"allow_long_context"`
	ContextTokenLimit   *int               `json:"context_token_limit"`
	GroupID             *int64             `json:"group_id"`               // nil=不修改, 0=解绑, >0=绑定到目标分组
	ResetRateLimitUsage *bool              `json:"reset_rate_limit_usage"` // true=重置 5h/1d/7d 限速用量
}

// UpdateGroup handles updating an API key's admin-managed fields.
// PUT /api/v1/admin/api-keys/:id
func (h *AdminAPIKeyHandler) UpdateGroup(c *gin.Context) {
	keyID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "Invalid API key ID")
		return
	}

	var req AdminUpdateAPIKeyGroupRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}

	result, err := h.adminService.AdminUpdateAPIKeySettings(c.Request.Context(), keyID, service.AdminUpdateAPIKeySettingsInput{
		GroupID: req.GroupID, ModelMapping: req.ModelMapping, ReasoningEffort: req.ReasoningEffort,
		AllowedAccountIDs: req.AllowedAccountIDs,
		AllowLongContext:  req.AllowLongContext, ContextTokenLimit: req.ContextTokenLimit,
		ResetRateLimitUsage: req.ResetRateLimitUsage != nil && *req.ResetRateLimitUsage,
	})
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	resp := struct {
		APIKey                 *dto.AdminAPIKey `json:"api_key"`
		AutoGrantedGroupAccess bool             `json:"auto_granted_group_access"`
		GrantedGroupID         *int64           `json:"granted_group_id,omitempty"`
		GrantedGroupName       string           `json:"granted_group_name,omitempty"`
	}{
		APIKey:                 dto.APIKeyFromServiceAdmin(result.APIKey),
		AutoGrantedGroupAccess: result.AutoGrantedGroupAccess,
		GrantedGroupID:         result.GrantedGroupID,
		GrantedGroupName:       result.GrantedGroupName,
	}
	response.Success(c, resp)
}
