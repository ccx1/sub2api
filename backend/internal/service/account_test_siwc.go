package service

import (
	"encoding/json"
	"github.com/gin-gonic/gin"
	"net/http/httptest"
	"strings"
)

func (s *AccountTestService) testSIWCAccountConnection(c *gin.Context, account *Account, model, prompt string) error {
	s.sendEvent(c, TestEvent{Type: "test_start", Model: model})
	body, err := buildExcelBPSAccountTestBody(model, prompt)
	if err != nil {
		return s.sendErrorAndEnd(c, "Failed to create SIWC test payload")
	}
	probe := httptest.NewRecorder()
	probeCtx, _ := gin.CreateTestContext(probe)
	probeCtx.Request = c.Request.Clone(c.Request.Context())
	result, err := s.openaiGatewayService.Forward(probeCtx.Request.Context(), probeCtx, account, body)
	recordPelicanTestSSE(c.Request.Context(), "openai", model, probe.Body.Bytes())
	if err != nil {
		return s.sendErrorAndEnd(c, err.Error())
	}
	var completed bool
	var answer strings.Builder
	for _, line := range strings.Split(probe.Body.String(), "\n") {
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		var event struct {
			Type  string `json:"type"`
			Delta string `json:"delta"`
		}
		if json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &event) != nil {
			continue
		}
		if event.Type == "response.output_text.delta" {
			answer.WriteString(event.Delta)
			s.sendEvent(c, TestEvent{Type: "content", Text: event.Delta})
		}
		if event.Type == "response.completed" {
			completed = true
		}
	}
	if result == nil || result.ClientDisconnect || !completed || strings.TrimSpace(answer.String()) == "" {
		return s.sendErrorAndEnd(c, "SIWC test response was interrupted or incomplete")
	}
	s.sendEvent(c, TestEvent{Type: "test_complete", Success: true})
	return nil
}
