package admin

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func decodeOAuthPolicy(c *gin.Context, target any) error {
	d := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 256<<10))
	d.DisallowUnknownFields()
	if err := d.Decode(target); err != nil {
		return err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return io.ErrUnexpectedEOF
	}
	return nil
}
func (h *AccountOpsHandler) GetOAuthPoolPolicy(c *gin.Context) {
	cfg, state, err := h.svc.GetOAuthPoolPolicy(c.Request.Context())
	if err != nil {
		response.Error(c, http.StatusServiceUnavailable, "OAuth pool policy unavailable")
		return
	}
	c.Header("Cache-Control", "no-store")
	response.Success(c, gin.H{"config": cfg, "state": state})
}
func (h *AccountOpsHandler) SaveOAuthPoolPolicy(c *gin.Context) {
	cfg := service.DefaultOAuthPoolPolicyConfig()
	if decodeOAuthPolicy(c, &cfg) != nil {
		response.BadRequest(c, "Invalid OAuth pool policy")
		return
	}
	if err := cfg.Validate(); err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	saved, err := h.svc.SaveOAuthPoolPolicy(c.Request.Context(), cfg)
	if err != nil {
		response.Error(c, http.StatusConflict, err.Error())
		return
	}
	response.Success(c, gin.H{"config": saved})
}
func (h *AccountOpsHandler) GetOAuthStaticProxyPolicy(c *gin.Context) {
	cfg, pool, err := h.svc.GetOAuthInitialProxyPolicy(c.Request.Context())
	if err != nil {
		response.Error(c, http.StatusServiceUnavailable, "OAuth static proxy policy unavailable")
		return
	}
	c.Header("Cache-Control", "no-store")
	response.Success(c, gin.H{"config": cfg, "pool": pool})
}
func (h *AccountOpsHandler) SaveOAuthStaticProxyPolicy(c *gin.Context) {
	cfg := service.DefaultOAuthInitialProxyPolicy()
	if decodeOAuthPolicy(c, &cfg) != nil {
		response.BadRequest(c, "Invalid OAuth static proxy policy")
		return
	}
	if err := cfg.Validate(); err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	saved, err := h.svc.SaveOAuthInitialProxyPolicy(c.Request.Context(), cfg)
	if err != nil {
		response.Error(c, http.StatusConflict, err.Error())
		return
	}
	response.Success(c, gin.H{"config": saved})
}
