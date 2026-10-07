package admin

import (
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *QualityAdmissionHandler) List(c *gin.Context) {
	result, err := h.service.ListRules(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, result)
}

func (h *QualityAdmissionHandler) Create(c *gin.Context) {
	var policy service.QualityAdmissionPolicy
	if !decodeQualityAdmission(c, &policy) {
		return
	}
	if policy.ID != 0 || policy.Revision != 0 {
		response.BadRequest(c, "New rules require id=0 and revision=0")
		return
	}
	h.saveRule(c, &policy)
}

func (h *QualityAdmissionHandler) GetRule(c *gin.Context) {
	id, valid := qualityAdmissionRuleID(c)
	if !valid {
		return
	}
	page, err := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, sizeErr := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	if err != nil || sizeErr != nil {
		response.BadRequest(c, "Invalid pagination")
		return
	}
	result, err := h.service.GetRule(c.Request.Context(), id, page, size)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, result)
}

func (h *QualityAdmissionHandler) UpdateRule(c *gin.Context) {
	id, valid := qualityAdmissionRuleID(c)
	if !valid {
		return
	}
	var policy service.QualityAdmissionPolicy
	if !decodeQualityAdmission(c, &policy) {
		return
	}
	if policy.ID != id {
		response.BadRequest(c, "Rule ID must match the request path")
		return
	}
	h.saveRule(c, &policy)
}

func (h *QualityAdmissionHandler) DeleteRule(c *gin.Context) {
	id, valid := qualityAdmissionRuleID(c)
	if !valid {
		return
	}
	revision, err := strconv.ParseInt(c.Query("revision"), 10, 64)
	if err != nil || revision < 0 {
		response.BadRequest(c, "A valid revision is required")
		return
	}
	if err := h.service.DeleteRule(c.Request.Context(), id, revision); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	middleware.SetAuditAction(c, "quality_admission.rule.delete")
	middleware.SetAuditExtra(c, map[string]any{"rule_id": id, "revision": revision})
	response.Success(c, gin.H{"deleted": true})
}

func (h *QualityAdmissionHandler) saveRule(c *gin.Context, policy *service.QualityAdmissionPolicy) {
	result, err := h.service.SaveRule(c.Request.Context(), policy)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	middleware.SetAuditAction(c, "quality_admission.rule.save")
	middleware.SetAuditExtra(c, map[string]any{"rule_id": result.ID, "enabled": result.Enabled, "source_group_id": result.SourceGroupID, "target_group_id": result.TargetGroupID})
	response.Success(c, result)
}

func qualityAdmissionRuleID(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid rule ID")
		return 0, false
	}
	return id, true
}
