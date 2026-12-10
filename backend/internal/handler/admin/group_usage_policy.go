package admin

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *GroupHandler) SetGroupUsagePolicyService(policy *service.GroupUsagePolicyService) {
	h.usagePolicy = policy
}

func usagePolicyID(c *gin.Context, value, label string) (int64, bool) {
	id, err := strconv.ParseInt(value, 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, label+" ID 无效")
		return 0, false
	}
	return id, true
}

func (h *GroupHandler) usagePolicyGroup(c *gin.Context) (*service.Group, bool) {
	if h.rejectUnsupportedSimpleModeOperation(c, "usage_policy") {
		return nil, false
	}
	id, ok := usagePolicyID(c, c.Param("id"), "分组")
	if !ok {
		return nil, false
	}
	if h.usagePolicy == nil || h.adminService == nil {
		response.Error(c, http.StatusServiceUnavailable, "分组用量规则服务暂时不可用")
		return nil, false
	}
	group, err := h.adminService.GetGroup(c.Request.Context(), id)
	if err != nil {
		response.ErrorFrom(c, err)
		return nil, false
	}
	if group == nil {
		response.ErrorFrom(c, service.ErrGroupNotFound)
		return nil, false
	}
	return group, true
}

func (h *GroupHandler) GetUsagePolicy(c *gin.Context) {
	group, ok := h.usagePolicyGroup(c)
	if !ok {
		return
	}
	cfg, err := h.usagePolicy.GetConfig(c.Request.Context(), group.ID)
	if !response.ErrorFrom(c, err) {
		response.Success(c, cfg)
	}
}

func (h *GroupHandler) SaveUsagePolicy(c *gin.Context) {
	group, ok := h.usagePolicyGroup(c)
	if !ok {
		return
	}
	// 显式 false、0 与缺字段不同，避免不完整请求关闭规则或重置配置。
	var input struct {
		Enabled        *bool    `json:"enabled"`
		WindowDays     *int     `json:"window_days"`
		ThresholdM     *float64 `json:"threshold_m"`
		QualifiedRate  *float64 `json:"qualified_rate"`
		IdleDays       *int     `json:"idle_days"`
		AssessmentDays *int     `json:"assessment_days"`
	}
	if err := c.ShouldBindJSON(&input); err != nil || input.Enabled == nil || input.WindowDays == nil ||
		input.ThresholdM == nil || input.QualifiedRate == nil || input.IdleDays == nil || input.AssessmentDays == nil {
		response.BadRequest(c, "请完整提供 enabled、window_days、threshold_m、qualified_rate、idle_days 和 assessment_days")
		return
	}
	cfg := service.GroupUsagePolicyConfig{Enabled: *input.Enabled, WindowDays: *input.WindowDays,
		ThresholdM: *input.ThresholdM, QualifiedRate: *input.QualifiedRate, IdleDays: *input.IdleDays,
		AssessmentDays: *input.AssessmentDays}
	saved, err := h.usagePolicy.SaveConfig(c.Request.Context(), group.ID, cfg)
	if !response.ErrorFrom(c, err) {
		response.Success(c, saved)
	}
}

func (h *GroupHandler) usagePolicyUser(c *gin.Context, userID int64) (*service.User, bool) {
	user, err := h.adminService.GetUser(c.Request.Context(), userID)
	if err != nil {
		response.ErrorFrom(c, err)
		return nil, false
	}
	if user == nil || user.DeletedAt != nil {
		response.ErrorFrom(c, service.ErrUserNotFound)
		return nil, false
	}
	return user, true
}

func (h *GroupHandler) GetUsagePolicyUser(c *gin.Context) {
	group, ok := h.usagePolicyGroup(c)
	if !ok {
		return
	}
	userID, ok := usagePolicyID(c, c.Param("user_id"), "用户")
	if !ok {
		return
	}
	_, ok = h.usagePolicyUser(c, userID)
	if !ok {
		return
	}
	state, err := h.usagePolicy.AdminState(c.Request.Context(), userID, group.ID)
	if !response.ErrorFrom(c, err) {
		response.Success(c, state)
	}
}

func (h *GroupHandler) RestoreUsagePolicyUser(c *gin.Context) {
	group, ok := h.usagePolicyGroup(c)
	if !ok {
		return
	}
	var input struct {
		UserID int64 `json:"user_id"`
	}
	if err := c.ShouldBindJSON(&input); err != nil || input.UserID <= 0 {
		response.BadRequest(c, "请提供有效的 user_id")
		return
	}
	if _, ok := h.usagePolicyUser(c, input.UserID); !ok {
		return
	}
	if err := h.usagePolicy.Restore(c.Request.Context(), input.UserID, group.ID); !response.ErrorFrom(c, err) {
		response.Success(c, gin.H{"restored": true})
	}
}

func (h *GroupHandler) SetUsagePolicyUserAssessment(c *gin.Context) {
	group, ok := h.usagePolicyGroup(c)
	if !ok {
		return
	}
	userID, ok := usagePolicyID(c, c.Param("user_id"), "用户")
	if !ok {
		return
	}
	var input struct {
		AssessmentDays json.RawMessage `json:"assessment_days"`
	}
	if err := c.ShouldBindJSON(&input); err != nil || len(input.AssessmentDays) == 0 {
		response.BadRequest(c, "请提供 assessment_days，null 表示沿用分组配置")
		return
	}
	var days *int
	if err := json.Unmarshal(input.AssessmentDays, &days); err != nil || (days != nil && (*days < 0 || *days > 3650)) {
		response.BadRequest(c, "assessment_days 必须为 0–3650 的整数或 null")
		return
	}
	if _, ok := h.usagePolicyUser(c, userID); !ok {
		return
	}
	if err := h.usagePolicy.SetAssessmentDays(c.Request.Context(), userID, group.ID, days); response.ErrorFrom(c, err) {
		return
	}
	state, err := h.usagePolicy.AdminState(c.Request.Context(), userID, group.ID)
	if !response.ErrorFrom(c, err) {
		response.Success(c, state)
	}
}
