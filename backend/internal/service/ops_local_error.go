package service

import (
	"strings"

	"github.com/gin-gonic/gin"
)

const opsLocalErrorTypeKey = "ops_local_error_type"
const opsLocalErrorCodeKey = "ops_local_error_code"
const opsRequestScopedErrorKey = "ops_request_scoped_error"

// Google 错误体没有 type 字段，分类元信息通过当前请求传递给日志中间件。
func SetOpsLocalErrorType(c *gin.Context, errType, code string) {
	if c == nil {
		return
	}
	c.Set(opsLocalErrorTypeKey, strings.TrimSpace(errType))
	c.Set(opsLocalErrorCodeKey, strings.TrimSpace(code))
	c.Set(opsRequestScopedErrorKey, false)
}

// 请求内容导致的失败保留上游错误明细，但不归因给供应商。
func MarkOpsRequestScopedError(c *gin.Context, errType string) {
	if c == nil {
		return
	}
	SetOpsLocalErrorType(c, errType, "")
	c.Set(opsRequestScopedErrorKey, true)
}

func IsOpsRequestScopedError(c *gin.Context) bool {
	return c != nil && c.GetBool(opsRequestScopedErrorKey)
}

func OpsLocalErrorType(c *gin.Context) (string, string) {
	if c == nil {
		return "", ""
	}
	return c.GetString(opsLocalErrorTypeKey), c.GetString(opsLocalErrorCodeKey)
}
