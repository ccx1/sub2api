package service

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/claude"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/gin-gonic/gin"
)

func (s *AccountTestService) testVM2APIConnection(c *gin.Context, account *Account, model, prompt, mode string, opts AccountTestOptions) error {
	if normalizeAccountTestMode(mode) != AccountTestModeDefault || opts.ImageDataURL != "" || opts.AudioDataURL != "" {
		return s.sendErrorAndEnd(c, "VM 托管账号当前仅支持文本连接测试，不回落本地执行")
	}
	if s.openaiGatewayService == nil || s.openaiGatewayService.vm2api == nil {
		return s.sendErrorAndEnd(c, "VM 托管服务未配置")
	}
	if strings.TrimSpace(prompt) == "" {
		prompt = "Reply with exactly: pong"
	}
	endpoint := "/v1/responses"
	request := map[string]any{"model": model, "stream": true, "input": prompt}
	if account.Platform == PlatformAnthropic {
		endpoint = "/v1/messages"
		if model == "" {
			model = claude.DefaultTestModel
		}
		if _, pelican := pelicanTestOptionsFromContext(c.Request.Context()); pelican {
			var err error
			request, err = createClaudeTestPayload(c.Request.Context(), claude.NormalizeModelID(model))
			if err != nil {
				return s.sendErrorAndEnd(c, "VM 测试请求构建失败")
			}
		} else {
			request = map[string]any{"model": claude.NormalizeModelID(model), "stream": true, "max_tokens": 64,
				"messages": []map[string]any{{"role": "user", "content": prompt}}}
		}
	} else {
		if model == "" {
			model = openai.DefaultTestModel
		}
		request["model"] = model
		if _, pelican := pelicanTestOptionsFromContext(c.Request.Context()); pelican {
			request = createOpenAIResponsesTestPayload(c.Request.Context(), model, true)
		}
	}
	wire, err := json.Marshal(request)
	if err != nil {
		return s.sendErrorAndEnd(c, "VM 测试请求构建失败")
	}
	s.sendEvent(c, TestEvent{Type: "test_start", Model: model})
	resp, err := s.openaiGatewayService.vm2api.forwardInference(c.Request.Context(), account, endpoint, wire, http.Header{})
	if err != nil {
		return s.sendErrorAndEnd(c, err.Error())
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return s.sendErrorAndEnd(c, fmt.Sprintf("VM 测试请求失败: HTTP %d", resp.StatusCode))
	}
	if endpoint == "/v1/messages" {
		return s.processClaudeStream(c, resp.Body)
	}
	return s.processOpenAIStream(c, resp.Body)
}
