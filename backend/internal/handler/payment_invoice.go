package handler

import (
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

const invoiceSettingsKey = "invoice_settings"

func RequireInvoiceSettings(s *service.SettingService) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "private, no-store")
		cfg, err := s.InvoiceSettings(c.Request.Context())
		if err != nil || !cfg.Enabled {
			response.ErrorFrom(c, service.ErrInvoiceDisabled)
			c.Abort()
			return
		}
		c.Set(invoiceSettingsKey, cfg)
		c.Next()
	}
}

func UserInvoiceSettings(c *gin.Context) {
	response.Success(c, c.MustGet(invoiceSettingsKey))
}

func (h *PaymentHandler) InvoiceOrders(c *gin.Context) {
	subject, ok := requireAuth(c)
	if !ok {
		return
	}
	page, size := response.ParsePagination(c)
	oid, err := strconv.ParseInt(c.DefaultQuery("order_id", "0"), 10, 64)
	if err != nil || oid < 0 {
		response.BadRequest(c, "Invalid order ID")
		return
	}
	q := service.InvoiceFilter{OrderID: oid, Page: page, Size: size, Keyword: c.Query("keyword")}
	cfg := c.MustGet(invoiceSettingsKey).(service.InvoiceSettings)
	items, total, err := h.paymentService.InvoiceOrders(c.Request.Context(), subject.UserID, q, cfg)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Paginated(c, items, total, page, size)
}

func (h *PaymentHandler) UserInvoices(c *gin.Context) {
	subject, ok := requireAuth(c)
	if !ok {
		return
	}
	page, size := response.ParsePagination(c)
	q := service.InvoiceFilter{Page: page, Size: size, Keyword: c.Query("keyword"), Status: c.Query("status")}
	items, total, err := h.paymentService.UserInvoices(c.Request.Context(), subject.UserID, q)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Paginated(c, items, total, page, size)
}

func (h *PaymentHandler) ApplyInvoice(c *gin.Context) {
	subject, ok := requireAuth(c)
	if !ok {
		return
	}
	var req service.InvoiceApplication
	if c.ShouldBindJSON(&req) != nil {
		response.BadRequest(c, "Invalid application")
		return
	}
	id, err := h.paymentService.ApplyInvoice(c.Request.Context(), subject.UserID, req)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Created(c, gin.H{"id": id})
}
