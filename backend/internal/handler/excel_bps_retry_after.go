package handler

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func applyBPSFailoverRetryAfter(c *gin.Context, failure *service.UpstreamFailoverError, cfg *config.Config) bool {
	imageAdmission := failure.IsExcelBPSImageAdmissionRejection()
	if !imageAdmission && failure.Reason != service.ExcelBPSRateLimitedReason {
		return false
	}
	value := strings.TrimSpace(failure.ResponseHeaders.Get("Retry-After"))
	if !safeBPSRetryAfter(value, time.Now()) {
		return true
	}
	if imageAdmission {
		// 本地准入503/413的明确恢复提示，不属于任意上游5xx的透传规则。
		c.Header("Retry-After", value)
	} else {
		// BPS仍验证原有可信窗口；有效429提示再应用统一下游退避上限。
		service.SetUpstreamRateLimitRetryAfter(c, failure.StatusCode, failure.ResponseHeaders, nil, cfg)
	}
	return true
}

func safeBPSRetryAfter(value string, now time.Time) bool {
	if value == "" || len(value) > 128 || strings.ContainsAny(value, "\r\n") {
		return false
	}
	digitsOnly := true
	for _, char := range value {
		if char < '0' || char > '9' {
			digitsOnly = false
			break
		}
	}
	if digitsOnly {
		seconds, err := strconv.ParseUint(value, 10, 32)
		return err == nil && seconds <= uint64((7*24*time.Hour)/time.Second)
	}
	retryAt, err := http.ParseTime(value)
	return err == nil && !retryAt.After(now.Add(7*24*time.Hour))
}
