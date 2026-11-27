package middleware

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

const gatewayUsageRecordsPath = "/v1/usage/records"
const gatewayGroupHealthPath = "/v1/sub2api/group-health"

func isAuthoritativeKeyRead(c *gin.Context) bool {
	return c.Request.Method == http.MethodGet && (c.FullPath() == gatewayUsageRecordsPath || c.FullPath() == gatewayGroupHealthPath)
}
