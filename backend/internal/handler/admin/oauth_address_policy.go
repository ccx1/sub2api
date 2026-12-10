package admin

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
)

func (h *SettingHandler) GetOAuthAddressPolicy(c *gin.Context) {
	policy, err := h.settingService.GetOAuthAddressPolicy(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, policy)
}

func (h *SettingHandler) UpdateOAuthAddressPolicy(c *gin.Context) {
	var request struct {
		Key string  `json:"key"`
		URL *string `json:"url"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 8192))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil || request.Key == "" || request.URL == nil {
		response.BadRequest(c, "请提供配置项和完整地址")
		return
	}
	if decoder.Decode(new(any)) != io.EOF {
		response.BadRequest(c, "地址策略只能包含一个 JSON 对象")
		return
	}
	endpoint, err := h.settingService.UpdateOAuthAddress(c.Request.Context(), request.Key, *request.URL)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	middleware.SetAuditAction(c, "oauth.address.policy.update")
	middleware.SetAuditExtra(c, map[string]any{"key": endpoint.Key, "configured": endpoint.Configured})
	response.Success(c, endpoint)
}
