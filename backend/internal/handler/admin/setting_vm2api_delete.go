package admin

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/gin-gonic/gin"
)

func (h *SettingHandler) DeleteVM2APIConnection(c *gin.Context) {
	s := h.vm2api(c)
	if s == nil {
		return
	}
	if err := s.DeleteConnection(c.Request.Context(), c.Param("id")); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"deleted": true})
}
