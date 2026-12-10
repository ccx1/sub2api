package handler

import (
	"math"
	"net/http"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type keyBillingGroup struct {
	GroupID   int64  `json:"group_id"`
	GroupName string `json:"group_name"`
	Platform  string `json:"platform"`
	Status    string `json:"status"`
	keyBillingInfoResponse
}

// 多组不提供顶层标量，旧客户端不会误把主组倍率用于所有请求。
type multiGroupKeyBillingInfo struct {
	Object            string            `json:"object"`
	SchemaVersion     int               `json:"schema_version"`
	BillingScope      string            `json:"billing_scope"`
	BillingMode       string            `json:"billing_mode"`
	Groups            []keyBillingGroup `json:"groups"`
	MinRateMultiplier float64           `json:"min_rate_multiplier"`
	MaxRateMultiplier float64           `json:"max_rate_multiplier"`
	ObservedAt        time.Time         `json:"observed_at"`
}

func (h *GatewayHandler) multiGroupKeyBilling(c *gin.Context, key *service.APIKey) {
	groups, err := h.apiKeyService.BillingGroups(c.Request.Context(), key)
	if err != nil || len(groups) == 0 {
		h.errorResponse(c, http.StatusServiceUnavailable, "api_error", "Billing information is unavailable")
		return
	}
	now := timezone.Now()
	entries := make([]keyBillingGroup, 0, len(groups))
	minRate, maxRate := math.Inf(1), 0.0
	for _, candidate := range groups {
		rate, ok := h.resolveKeyBillingRate(c, candidate)
		if !ok {
			h.errorResponse(c, http.StatusServiceUnavailable, "api_error", "Billing information is unavailable")
			return
		}
		info := buildKeyBillingInfo(candidate, rate, now)
		entries = append(entries, keyBillingGroup{GroupID: candidate.Group.ID, GroupName: candidate.Group.Name,
			Platform: candidate.Group.Platform, Status: candidate.Group.Status, keyBillingInfoResponse: info})
		minRate, maxRate = math.Min(minRate, info.EffectiveRateMultiplier), math.Max(maxRate, info.EffectiveRateMultiplier)
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, multiGroupKeyBillingInfo{Object: "sub2api.key_billing", SchemaVersion: 2,
		BillingScope: "token", BillingMode: "multi_group", Groups: entries, MinRateMultiplier: minRate,
		MaxRateMultiplier: maxRate, ObservedAt: now.UTC()})
}
