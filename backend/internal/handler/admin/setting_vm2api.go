package admin

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *SettingHandler) vm2api(c *gin.Context) *service.VM2APIService {
	if h.settingService != nil && h.settingService.VM2APIService() != nil {
		return h.settingService.VM2APIService()
	}
	response.Error(c, http.StatusServiceUnavailable, "VM 托管服务不可用")
	return nil
}

func (h *SettingHandler) ListVM2APIConnections(c *gin.Context) {
	s := h.vm2api(c)
	if s == nil {
		return
	}
	items, err := s.ListConnections(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, items)
}

func (h *SettingHandler) SaveVM2APIConnection(c *gin.Context) {
	s := h.vm2api(c)
	if s == nil {
		return
	}
	var input service.VM2APIConnection
	if err := c.ShouldBindJSON(&input); err != nil {
		response.BadRequest(c, "连接配置格式无效")
		return
	}
	if err := s.SaveConnection(c.Request.Context(), &input); err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	input.ManagementKey = ""
	input.ManagementKeySet = input.ManagementKeyCiphertext != ""
	response.Success(c, input)
}

func (h *SettingHandler) TestVM2APIConnection(c *gin.Context) {
	s := h.vm2api(c)
	if s == nil {
		return
	}
	if err := s.TestConnection(c.Request.Context(), c.Param("id")); err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, gin.H{"ok": true})
}

func (h *SettingHandler) ListVM2APIBindings(c *gin.Context) {
	s := h.vm2api(c)
	if s == nil {
		return
	}
	var ids []int64
	for _, raw := range strings.Split(c.Query("account_ids"), ",") {
		if raw == "" {
			continue
		}
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 || len(ids) >= 100 {
			response.BadRequest(c, "账号列表无效，最多查询 100 个")
			return
		}
		ids = append(ids, id)
	}
	items, err := s.ListAccountBindings(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	if len(ids) > 0 {
		allowed := make(map[int64]bool, len(ids))
		for _, id := range ids {
			allowed[id] = true
		}
		filtered := items[:0]
		for _, item := range items {
			if allowed[item.AccountID] {
				filtered = append(filtered, item)
			}
		}
		items = filtered
	}
	response.Success(c, items)
}

func (h *SettingHandler) RetryVM2APIAccount(c *gin.Context) {
	s := h.vm2api(c)
	if s == nil {
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "账号 ID 无效")
		return
	}
	if err = s.ReconcileAccount(c.Request.Context(), id); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"queued": true})
}

func (h *SettingHandler) GetVM2APIAccountBinding(c *gin.Context) {
	s := h.vm2api(c)
	if s == nil {
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "账号 ID 无效")
		return
	}
	items, err := s.ListAccountBindings(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	for _, item := range items {
		if item.AccountID == id {
			response.Success(c, item)
			return
		}
	}
	response.Success(c, nil)
}
