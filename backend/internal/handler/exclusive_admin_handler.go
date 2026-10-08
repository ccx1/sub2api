package handler

import (
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *SharedPoolHandler) ExclusiveSettings(c *gin.Context) {
	if !h.exclusiveReady(c) {
		return
	}
	data, err := h.exclusive.Settings(c.Request.Context())
	sharedReply(c, data, err)
}

func (h *SharedPoolHandler) ExclusiveSaveSettings(c *gin.Context) {
	if !h.exclusiveReady(c) {
		return
	}
	var in service.ExclusiveHostingSettings
	if !sharedBind(c, &in) {
		return
	}
	sharedReply(c, in, h.exclusive.SaveSettings(c.Request.Context(), in))
}

func (h *SharedPoolHandler) ExclusiveCodes(c *gin.Context) {
	if !h.exclusiveReady(c) {
		return
	}
	page, size := response.ParsePagination(c)
	remaining, err := strconv.ParseBool(c.DefaultQuery("remaining_only", "false"))
	if err != nil {
		response.BadRequest(c, "剩余次数筛选值无效")
		return
	}
	data, err := h.exclusive.ListCodes(c.Request.Context(), service.ExclusiveCodeFilter{
		Page: page, PageSize: size, Search: c.Query("search"), Status: c.Query("status"),
		Platform: c.Query("platform"), RemainingOnly: remaining,
	})
	sharedReply(c, data, err)
}

func (h *SharedPoolHandler) ExclusiveGenerate(c *gin.Context) {
	actor, ok := sharedUser(c)
	if !ok || !h.exclusiveReady(c) {
		return
	}
	var in service.ExclusiveGenerateInput
	if !sharedBind(c, &in) {
		return
	}
	data, err := h.exclusive.Generate(c.Request.Context(), actor, in)
	sharedReply(c, data, err)
}

func (h *SharedPoolHandler) ExclusiveAdjust(c *gin.Context) {
	actor, ok := sharedUser(c)
	if !ok || !h.exclusiveReady(c) {
		return
	}
	id, ok := sharedID(c)
	if !ok {
		return
	}
	var in service.ExclusiveCodeAdjustment
	if !sharedBind(c, &in) {
		return
	}
	data, err := h.exclusive.Adjust(c.Request.Context(), actor, id, in)
	sharedReply(c, data, err)
}

func (h *SharedPoolHandler) ExclusiveBatch(c *gin.Context) {
	actor, ok := sharedUser(c)
	if !ok || !h.exclusiveReady(c) {
		return
	}
	var in struct {
		IDs []int64 `json:"ids"`
		service.ExclusiveCodeAdjustment
	}
	if !sharedBind(c, &in) {
		return
	}
	if len(in.IDs) == 0 || len(in.IDs) > 1000 {
		response.BadRequest(c, "请选择1至1000个兑换码")
		return
	}
	items := make([]map[string]any, 0, len(in.IDs))
	seen := map[int64]bool{}
	for _, id := range in.IDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		item := map[string]any{"id": id}
		_, err := h.exclusive.Adjust(c.Request.Context(), actor, id, in.ExclusiveCodeAdjustment)
		if err != nil {
			item["error"] = err.Error()
		}
		items = append(items, item)
	}
	response.Success(c, map[string]any{"items": items})
}

func (h *SharedPoolHandler) ExclusiveActivations(c *gin.Context) {
	if !h.exclusiveReady(c) {
		return
	}
	id, ok := sharedID(c)
	if !ok {
		return
	}
	page, size := response.ParsePagination(c)
	data, err := h.exclusive.ListActivations(c.Request.Context(), id, page, size)
	sharedReply(c, data, err)
}

func (h *SharedPoolHandler) ExclusiveRevoke(c *gin.Context) {
	actor, ok := sharedUser(c)
	if !ok || !h.exclusiveReady(c) {
		return
	}
	id, ok := sharedID(c)
	if !ok {
		return
	}
	var in struct {
		Reason string `json:"reason"`
	}
	if !sharedBind(c, &in) {
		return
	}
	sharedReply(c, map[string]bool{"success": true}, h.exclusive.Revoke(c.Request.Context(), actor, id, in.Reason))
}

func (h *SharedPoolHandler) ExclusiveIdentity(c *gin.Context) {
	actor, ok := sharedUser(c)
	if !ok || !h.exclusiveReady(c) {
		return
	}
	id, ok := sharedID(c)
	if !ok {
		return
	}
	var in service.ExclusiveIdentityInput
	if !sharedBind(c, &in) {
		return
	}
	sharedReply(c, map[string]bool{"success": true}, h.exclusive.SetIdentity(c.Request.Context(), actor, id, in))
}
