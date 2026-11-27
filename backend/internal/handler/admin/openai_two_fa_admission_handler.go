package admin

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *SettingHandler) GetOpenAITwoFAAdmission(c *gin.Context) {
	p, err := h.settingService.GetOpenAITwoFAAdmission(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, p)
}

func (h *SettingHandler) SaveOpenAITwoFAAdmission(c *gin.Context) {
	var p service.OpenAITwoFAAdmissionConfig
	if err := c.ShouldBindJSON(&p); err != nil {
		response.BadRequest(c, "Invalid 2FA admission policy")
		return
	}
	if err := h.settingService.SaveOpenAITwoFAAdmission(c.Request.Context(), p); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, p)
}
