package admin

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *PaymentHandler) GetChainRates(c *gin.Context) {
	policies, err := h.configService.ChainRatePolicies(c.Request.Context(), c.Query("crypto"))
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"policies": policies})
}

func (h *PaymentHandler) SaveChainRate(c *gin.Context) {
	var policy service.UIDRatePolicy
	if err := c.ShouldBindJSON(&policy); err != nil {
		response.BadRequest(c, "invalid chain exchange rate policy")
		return
	}
	if err := h.configService.SaveChainRatePolicy(c.Request.Context(), policy); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"saved": true})
}

func (h *PaymentHandler) SyncChainRates(c *gin.Context) {
	var request struct {
		Crypto   string `json:"crypto"`
		Currency string `json:"currency"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		response.BadRequest(c, "invalid chain rate synchronization request")
		return
	}
	policies, err := h.configService.SyncChainRate(c.Request.Context(), request.Crypto, request.Currency)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"policies": policies})
}
