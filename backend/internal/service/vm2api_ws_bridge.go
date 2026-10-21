package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	coderws "github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

var errVM2APIWSTurnCancelled = errors.New("VM websocket turn cancelled by client")

func normalizeVM2APIWSPayload(body []byte) ([]byte, bool, error) {
	normalized, changed, err := normalizeOpenAIResponsesLegacyIngress(body)
	if err != nil {
		return body, false, err
	}
	clean, cleaned, err := sanitizeOpenAIResponsesInputItemIDs(normalized)
	if err != nil {
		return body, false, err
	}
	return clean, changed || cleaned, nil
}

type vm2apiWSBridgeTurnOptions struct {
	Model string
	Write func([]byte) error
	Run   func(context.Context, func([]byte) error) (*OpenAIForwardResult, error)
}

type vm2apiWSBridgeTurnControl struct {
	mu           sync.Mutex
	responseID   string
	terminalSeen bool
	reader       *openAIWSIngressReader
	cancel       context.CancelCauseFunc
}

func (control *vm2apiWSBridgeTurnControl) observe(message []byte) {
	control.mu.Lock()
	defer control.mu.Unlock()
	if id := gjson.GetBytes(message, "response.id").String(); id != "" {
		control.responseID = id
	}
	control.terminalSeen = control.terminalSeen || isOpenAIWSTerminalEvent(gjson.GetBytes(message, "type").String())
}

func (control *vm2apiWSBridgeTurnControl) frame(frame openAIWSClientRead) bool {
	if gjson.ValidBytes(frame.payload) && gjson.GetBytes(frame.payload, "type").String() == "response.cancel" {
		id := strings.TrimSpace(gjson.GetBytes(frame.payload, "response_id").String())
		control.mu.Lock()
		matches := !control.terminalSeen && (id == "" || id == control.responseID)
		control.mu.Unlock()
		if matches {
			control.cancel(errVM2APIWSTurnCancelled)
		}
		return matches
	}
	if control.reader.preserveWaitFrame(frame) {
		return false
	}
	control.cancel(NewOpenAIWSClientCloseError(coderws.StatusPolicyViolation, "too many pending websocket requests", nil))
	return true
}

func (control *vm2apiWSBridgeTurnControl) watch(ctx context.Context, stop, done chan struct{}) {
	defer close(done)
	for {
		select {
		case <-stop:
			return
		case <-ctx.Done():
			return
		case <-control.reader.done:
			return
		case frame := <-control.reader.frames:
			if control.frame(frame) {
				return
			}
		}
	}
}

func runVM2APIWSBridgeTurn(ctx context.Context, c *gin.Context, options vm2apiWSBridgeTurnOptions) (*OpenAIForwardResult, error) {
	reader := openAIWSIngressReaderFromContext(c)
	if reader == nil {
		return options.Run(ctx, options.Write)
	}
	turnCtx, cancel := context.WithCancelCause(ctx)
	defer cancel(context.Canceled)
	stop, done := make(chan struct{}), make(chan struct{})
	control := &vm2apiWSBridgeTurnControl{reader: reader, cancel: cancel}
	write := func(message []byte) error {
		control.observe(message)
		return options.Write(message)
	}
	go control.watch(turnCtx, stop, done)
	started := time.Now()
	result, err := options.Run(turnCtx, write)
	close(stop)
	<-done
	if result != nil && result.UpstreamTerminalEvent != "" {
		return result, err
	}
	if !errors.Is(context.Cause(turnCtx), errVM2APIWSTurnCancelled) {
		return result, err
	}
	if result == nil {
		result = &OpenAIForwardResult{Model: options.Model, Stream: true, OpenAIWSMode: true, UsageUnavailable: true, Duration: time.Since(started)}
	}
	result.UpstreamTerminalEvent = "response.cancelled"
	response := map[string]any{"id": result.ResponseID, "model": options.Model, "status": "cancelled"}
	if !result.UsageUnavailable {
		response["usage"] = result.Usage
	}
	payload, _ := json.Marshal(map[string]any{"type": "response.cancelled", "response": response})
	if err := options.Write(payload); err != nil {
		return result, err
	}
	return result, nil
}

func (s *OpenAIGatewayService) forwardVM2APIWSHTTP(ctx context.Context, c *gin.Context, account *Account, body []byte) (*http.Response, error) {
	if cacheKey := strings.TrimSpace(gjson.GetBytes(body, "prompt_cache_key").String()); cacheKey != "" {
		var err error
		body, err = sjson.SetBytes(body, "prompt_cache_key", isolateOpenAIUpstreamSessionID(getAPIKeyIDFromContext(c), account, cacheKey))
		if err != nil {
			return nil, err
		}
	}
	resp, err := s.vm2api.forwardInference(ctx, account, "/v1/responses", body, vm2apiClientHeaders(c))
	if err != nil && ctx.Err() == nil {
		s.coolDownVM2APIUnreachable(ctx, account, err)
	}
	return resp, err
}

func inheritVM2APIWSSessionFields(c *gin.Context, body []byte) ([]byte, error) {
	if c == nil {
		return body, nil
	}
	var current map[string]json.RawMessage
	if err := json.Unmarshal(body, &current); err != nil {
		return nil, err
	}
	state := make(map[string]json.RawMessage)
	if value, exists := c.Get("vm2api_ws_session_fields"); exists {
		if previous, ok := value.(map[string]json.RawMessage); ok {
			for key, value := range previous {
				state[key] = value
			}
		}
	}
	// HTTP 重放没有原生 WS 会话状态，续轮省略的声明需要保留；显式空值仍可清除。
	for _, key := range []string{"instructions", "tools", "tool_choice", "parallel_tool_calls", "reasoning", "text", "prompt_cache_key", "client_metadata"} {
		if value, present := current[key]; present {
			state[key] = append(json.RawMessage(nil), value...)
		} else if previous, present := state[key]; present {
			current[key] = previous
		}
	}
	c.Set("vm2api_ws_session_fields", state)
	return json.Marshal(current)
}
