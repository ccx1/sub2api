package admin

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/gin-gonic/gin"
)

func (h *SettingHandler) GetVM2APIFeatureSettings(c *gin.Context) {
	runtime := h.vm2api(c)
	if runtime == nil {
		return
	}
	enabled, err := runtime.FeatureEnabled(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"enabled": enabled})
}

func (h *SettingHandler) UpdateVM2APIFeatureSettings(c *gin.Context) {
	runtime := h.vm2api(c)
	if runtime == nil {
		return
	}
	var input struct {
		Enabled *bool `json:"enabled"`
	}
	if err := c.ShouldBindJSON(&input); err != nil || input.Enabled == nil {
		response.BadRequest(c, "必须指定 VM 托管是否启用")
		return
	}
	if err := runtime.SetFeatureEnabled(c.Request.Context(), *input.Enabled); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"enabled": *input.Enabled})
}
