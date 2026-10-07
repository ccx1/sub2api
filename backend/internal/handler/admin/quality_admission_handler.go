package admin

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type QualityAdmissionHandler struct {
	service *service.QualityAdmissionService
}

func NewQualityAdmissionHandler(s *service.QualityAdmissionService) *QualityAdmissionHandler {
	return &QualityAdmissionHandler{service: s}
}

func (h *QualityAdmissionHandler) Get(c *gin.Context) {
	page, err := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, sizeErr := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	if err != nil || sizeErr != nil || page < 1 || size < 1 || size > 100 {
		response.BadRequest(c, "Invalid pagination")
		return
	}
	result, err := h.service.Get(c.Request.Context(), page, size)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, result)
}

func (h *QualityAdmissionHandler) Update(c *gin.Context) {
	var policy service.QualityAdmissionPolicy
	if !decodeQualityAdmission(c, &policy) {
		return
	}
	result, err := h.service.Save(c.Request.Context(), &policy)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	middleware.SetAuditAction(c, "quality_admission.settings.update")
	middleware.SetAuditExtra(c, map[string]any{"enabled": result.Enabled, "target_group_id": result.TargetGroupID, "max_members": result.MaxMembers})
	response.Success(c, result)
}

func decodeQualityAdmission(c *gin.Context, target *service.QualityAdmissionPolicy) bool {
	body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 128<<10))
	if err != nil || !bytes.HasPrefix(bytes.TrimSpace(body), []byte("{")) {
		response.BadRequest(c, "Expected one JSON object")
		return false
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		response.BadRequest(c, "Invalid quality admission request")
		return false
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		response.BadRequest(c, "Expected one JSON object")
		return false
	}
	return true
}
