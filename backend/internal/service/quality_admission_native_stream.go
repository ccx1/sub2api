package service

import (
	"bufio"
	"io"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// 入组检测必须等完整终态后再交答案给判题器，不能把中断流或声明了其他模型的
// 响应当成有效样本；收到终态立即结束，不等待上游关闭长连接。
func (s *AccountTestService) processNativeQualityStream(c *gin.Context, body io.Reader, model string) error {
	scanner := bufio.NewScanner(io.LimitReader(body, codexModelQualityResponseLimit+1))
	scanner.Buffer(make([]byte, 4096), codexModelQualityResponseLimit)
	parser := codexQualityOutputParser{expected: model, identity: "unknown"}
	var data []string
	event := ""
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "event:") {
			event = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		} else if strings.HasPrefix(line, "data:") {
			data = append(data, strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
		} else if line == "" && len(data) > 0 {
			payload := strings.Join(data, "\n")
			data = nil
			if !gjson.Valid(payload) {
				return s.sendErrorAndEnd(c, "native_quality_invalid_response")
			}
			parser.inspect(payload, event, false)
			event = ""
			if parser.failed {
				return s.sendErrorAndEnd(c, "native_quality_response_incomplete")
			}
			if parser.completed {
				return s.finishNativeQualityStream(c, &parser)
			}
		}
	}
	return s.sendErrorAndEnd(c, "native_quality_response_incomplete")
}

func (s *AccountTestService) finishNativeQualityStream(c *gin.Context, parser *codexQualityOutputParser) error {
	if parser.identity == "mismatch" {
		return s.sendErrorAndEnd(c, "native_quality_model_mismatch")
	}
	answer := parser.finalText
	if answer == "" {
		answer = parser.delta.String()
	}
	if strings.TrimSpace(answer) == "" {
		return s.sendErrorAndEnd(c, "native_quality_empty_output")
	}
	s.sendEvent(c, TestEvent{Type: "content", Text: answer})
	s.sendEvent(c, TestEvent{Type: "test_complete", Success: true})
	return nil
}
