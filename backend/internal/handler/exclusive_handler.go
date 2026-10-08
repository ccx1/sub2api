package handler

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/gin-gonic/gin"
)

func (h *SharedPoolHandler) exclusiveReady(c *gin.Context) bool {
	if h.exclusive == nil {
		response.NotFound(c, "独享托管暂不可用")
		return false
	}
	return true
}

func (h *SharedPoolHandler) ExclusivePreview(c *gin.Context) {
	user, ok := sharedUser(c)
	if !ok || !h.exclusiveReady(c) {
		return
	}
	data, err := h.exclusive.Preview(c.Request.Context(), user, c.Param("code"))
	sharedReply(c, data, err)
}

func (h *SharedPoolHandler) ExclusiveActivate(c *gin.Context) {
	user, ok := sharedUser(c)
	if !ok || !h.exclusiveReady(c) {
		return
	}
	id, ok := sharedID(c)
	if !ok {
		return
	}
	var in struct {
		Code string `json:"code"`
	}
	if !sharedBind(c, &in) {
		return
	}
	data, err := h.exclusive.Activate(c.Request.Context(), user, id, in.Code, c.GetHeader("Idempotency-Key"))
	sharedReply(c, data, err)
}

func (h *SharedPoolHandler) ExclusiveMode(c *gin.Context) {
	user, ok := sharedUser(c)
	if !ok || !h.exclusiveReady(c) {
		return
	}
	id, ok := sharedID(c)
	if !ok {
		return
	}
	var in struct {
		Enabled bool `json:"enabled"`
	}
	if !sharedBind(c, &in) {
		return
	}
	if err := h.exclusive.SetMode(c.Request.Context(), user, id, in.Enabled); err != nil {
		sharedReply(c, nil, err)
		return
	}
	data, err := h.pool.Get(c.Request.Context(), user, id)
	sharedReply(c, data, err)
}

func (h *SharedPoolHandler) ExclusiveGroups(c *gin.Context) {
	user, ok := sharedUser(c)
	if !ok || !h.exclusiveReady(c) {
		return
	}
	data, err := h.exclusive.Groups(c.Request.Context(), user)
	sharedReply(c, data, err)
}
