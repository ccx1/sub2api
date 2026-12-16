package admin

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func GetInvoiceSettings(s *service.SettingService) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "private, no-store")
		cfg, err := s.InvoiceSettings(c.Request.Context())
		if !response.ErrorFrom(c, err) {
			response.Success(c, cfg)
		}
	}
}

func SaveInvoiceSettings(s *service.SettingService) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req struct {
			Enabled      *bool    `json:"enabled" binding:"required"`
			Instructions *string  `json:"instructions" binding:"required"`
			Threshold    *float64 `json:"threshold" binding:"required"`
			FixedFee     *float64 `json:"fixed_fee" binding:"required"`
			Percent      *float64 `json:"percent" binding:"required"`
		}
		if c.ShouldBindJSON(&req) != nil {
			response.BadRequest(c, "Invalid invoice settings")
			return
		}
		cfg, err := s.SaveInvoiceSettings(c.Request.Context(), service.InvoiceSettings{
			Enabled: *req.Enabled, Instructions: *req.Instructions, Threshold: *req.Threshold, FixedFee: *req.FixedFee, Percent: *req.Percent,
		})
		if !response.ErrorFrom(c, err) {
			response.Success(c, cfg)
		}
	}
}

func (h *PaymentHandler) ListInvoices(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	page, size := response.ParsePagination(c)
	q := service.InvoiceFilter{Page: page, Size: size, Keyword: c.Query("keyword"), Status: c.Query("status")}
	items, total, err := h.paymentService.AdminInvoices(c.Request.Context(), q)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Paginated(c, items, total, page, size)
}

func (h *PaymentHandler) DecideInvoice(c *gin.Context) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok || subject.UserID <= 0 {
		response.Unauthorized(c, "Admin required")
		return
	}
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	var req service.InvoiceDecision
	if c.ShouldBindJSON(&req) != nil {
		response.BadRequest(c, "Invalid decision")
		return
	}
	err := h.paymentService.DecideInvoice(c.Request.Context(), id, subject.UserID, req)
	if !response.ErrorFrom(c, err) {
		response.Success(c, gin.H{"id": id})
	}
}
