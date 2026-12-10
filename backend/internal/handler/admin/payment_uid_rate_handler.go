package admin

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *PaymentHandler) GetUIDRates(c *gin.Context) {
	policies, err := h.configService.UIDRatePolicies(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"policies": policies})
}

func (h *PaymentHandler) SaveUIDRate(c *gin.Context) {
	var policy service.UIDRatePolicy
	if err := c.ShouldBindJSON(&policy); err != nil {
		response.BadRequest(c, "invalid exchange rate policy")
		return
	}
	if err := h.configService.SaveUIDRatePolicy(c.Request.Context(), policy); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"saved": true})
}

func (h *PaymentHandler) SyncUIDRates(c *gin.Context) {
	var request struct {
		Currency string `json:"currency"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		response.BadRequest(c, "invalid exchange rate synchronization request")
		return
	}
	policies, err := h.configService.SyncUIDRate(c.Request.Context(), request.Currency)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"policies": policies})
}
