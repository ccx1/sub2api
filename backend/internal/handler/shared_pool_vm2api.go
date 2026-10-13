package handler

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/gin-gonic/gin"
)

func (h *SharedPoolHandler) VM2APIConnections(c *gin.Context) {
	if _, ok := sharedUser(c); !ok {
		return
	}
	items, err := h.pool.VM2APIConnections(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, items)
}
