package handler

import (
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/gin-gonic/gin"
)

// ClaimBinanceOrder verifies the receipt through the provider for an owned order.
func (h *PaymentHandler) ClaimBinanceOrder(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	subject, ok := requireAuth(c)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid order ID")
		return
	}
	var request struct {
		OrderID string `json:"order_id"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		response.BadRequest(c, "Invalid Binance order ID")
		return
	}
	order, err := h.paymentService.ClaimBinanceOrder(c.Request.Context(), id, subject.UserID, strings.TrimSpace(request.OrderID))
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, sanitizePaymentOrderForResponse(order))
}
