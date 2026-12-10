package handler

import (
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// 容量降载只保留可信短提示；长窗口省略，不能截成客户端冷却。
func copyCapacityRetryAfter(c *gin.Context, headers http.Header, maxSeconds int) {
	value := strings.TrimSpace(headers.Get("Retry-After"))
	if !safeBPSRetryAfter(value, time.Now()) || maxSeconds <= 0 {
		return
	}
	if seconds, err := strconv.ParseUint(value, 10, 32); err == nil {
		if seconds <= uint64(maxSeconds) {
			c.Header("Retry-After", value)
		}
		return
	}
	until, err := http.ParseTime(value)
	if err == nil && math.Ceil(time.Until(until).Seconds()) <= float64(maxSeconds) {
		c.Header("Retry-After", value)
	}
}
