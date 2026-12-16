package admin

import (
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *AccountHandler) GetPelicanQuestionBank(c *gin.Context) {
	bank, err := h.accountTestService.PelicanQuestionBank(c.Request.Context(), time.Time{})
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, bank)
}

func (h *AccountHandler) UpdatePelicanQuestionBank(c *gin.Context) {
	var input service.PelicanQuestionBank
	if err := c.ShouldBindJSON(&input); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	bank, err := h.accountTestService.UpdatePelicanQuestionBank(c.Request.Context(), input)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, bank)
}

func (h *AccountHandler) NewPelicanQuestion(c *gin.Context) {
	cfg, err := h.accountTestService.NewPelicanQuestion(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, cfg)
}
