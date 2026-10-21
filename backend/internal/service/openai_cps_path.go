package service

import (
	"context"
	"strings"

	"github.com/gin-gonic/gin"
)

const openAICPSOriginalPathKey = "openai_cps_original_path"

type openAICPSRawResponsesKey struct{}

func captureOpenAICPSRequestPath(c *gin.Context, body []byte) {
	if c.Request == nil || c.Request.URL == nil {
		return
	}
	if _, captured := c.Get(openAICPSOriginalPathKey); !captured {
		c.Set(openAICPSOriginalPathKey, c.Request.URL.Path)
	}
	if openAIResponsesRequestPathSuffix(c) == "" && HasCompactionTriggerInInput(body) {
		c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), openAICPSRawResponsesKey{}, true))
	}
}

// 账号选中之前普通压缩兼容仍可运行；CPS 发送时使用不可变的客户端路径。
func restoreOpenAICPSRequestPath(c *gin.Context) func() {
	if c == nil || c.Request == nil || c.Request.URL == nil {
		return func() {}
	}
	path := c.GetString(openAICPSOriginalPathKey)
	if path == "" || path == c.Request.URL.Path {
		return func() {}
	}
	original := c.Request
	request, target := *original, *original.URL
	target.Path, target.RawPath = path, ""
	request.URL = &target
	c.Request = &request
	return func() { c.Request = original }
}

func openAICPSUsesRawResponses(ctx context.Context, account *Account) bool {
	if account == nil || !account.IsOpenAICPSModeEnabled() {
		return false
	}
	if account.openaiCPSRawResponses {
		return true
	}
	if ctx == nil {
		return false
	}
	return ctx.Value(openAICPSRawResponsesKey{}) == true
}

func openAICPSOriginalRequestPathSuffix(c *gin.Context) string {
	if c == nil {
		return ""
	}
	path := c.GetString(openAICPSOriginalPathKey)
	if path == "" {
		return openAIResponsesRequestPathSuffix(c)
	}
	index := strings.LastIndex(strings.TrimRight(path, "/"), "/responses")
	if index < 0 {
		return ""
	}
	suffix, _ := sanitizedUpstreamPathSuffix(strings.TrimRight(path, "/")[index+len("/responses"):])
	return suffix
}
