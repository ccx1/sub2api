package service

import (
	"bytes"
	"context"
	"errors"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

const codexDiagnosticKey = "openai_oauth_responses_diagnostic"

type codexTurnInfo struct {
	requested, upstream, action, transport string
	integrity, retryReason                 string
	selectedTarget                         string
	retries                                int
	streaming, transformFailed             bool
	missingTerminal, clientDisconnected    bool
	firstTokenMS                           *int
}

type codexGatewayTurn struct {
	mu       sync.Mutex
	info     codexTurnInfo
	id       int64
	finished bool
}

func startCodexTurn(c *gin.Context, a *Account, info codexTurnInfo) *codexGatewayTurn {
	if c == nil || !usesCodexOAuthCompat(a) {
		return nil
	}
	info.action = "preserved"
	info.integrity = "not_checked"
	if a.RequestIntegrityMode() == "off" {
		info.integrity = "off"
	}
	d := &codexGatewayTurn{id: a.ID, info: info}
	c.Set(codexDiagnosticKey, d)
	return d
}

func codexTurn(c *gin.Context, a *Account) *codexGatewayTurn {
	if c == nil || !usesCodexOAuthCompat(a) {
		return nil
	}
	v, _ := c.Get(codexDiagnosticKey)
	d, _ := v.(*codexGatewayTurn)
	if d == nil || d.id != a.ID {
		return nil
	}
	return d
}

func (d *codexGatewayTurn) update(f func(*codexTurnInfo)) {
	if d == nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.finished {
		f(&d.info)
	}
}

func (d *codexGatewayTurn) snapshot() codexTurnInfo {
	if d == nil {
		return codexTurnInfo{}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.info
}

func (d *codexGatewayTurn) template(model, action string) {
	d.update(func(info *codexTurnInfo) {
		info.upstream = model
		if action != "" {
			info.action = action
		}
	})
}

// 仅记录服务器按压缩策略或 WS 渠道选出的目标，不能从待校验的出站请求反推。
func (d *codexGatewayTurn) selectedModel(target string) {
	d.update(func(info *codexTurnInfo) { info.selectedTarget = target })
}

func (d *codexGatewayTurn) retry(reason string) {
	d.update(func(info *codexTurnInfo) {
		info.retries++
		info.retryReason = reason
		info.missingTerminal, info.firstTokenMS = false, nil
	})
}

func (d *codexGatewayTurn) streamOutcome(terminal, disconnected bool, first *int) {
	d.update(func(info *codexTurnInfo) {
		info.missingTerminal, info.clientDisconnected = !terminal, disconnected
		info.firstTokenMS = first
	})
}

func (d *codexGatewayTurn) validation(err error, mode string) {
	d.update(func(info *codexTurnInfo) {
		if err != nil {
			info.transformFailed = true
			info.integrity = "difference"
			if mode == "enforce" {
				info.integrity = "blocked"
			}
		} else if !info.transformFailed {
			info.integrity = "passed"
		}
	})
}

func (info codexTurnInfo) sample(result *OpenAIForwardResult, err error) codexGatewaySample {
	// 正常的失败终帧和客户端主动离开均不属于上游断流。
	disconnected := info.clientDisconnected || errors.Is(err, context.Canceled) || (result != nil && result.ClientDisconnect)
	s := codexGatewaySample{stream: info.streaming && !disconnected, retried: info.retries > 0, failed: info.transformFailed, ttft: info.firstTokenMS}
	if result != nil && result.FirstTokenMs != nil {
		s.ttft = result.FirstTokenMs
	}
	if !s.stream || err == nil || (result != nil && result.UpstreamTerminalEvent != "") {
		return s
	}
	s.interrupted = info.missingTerminal || errors.Is(err, ErrOpenAIUpstreamStreamTruncated) ||
		errors.Is(err, errOpenAIStreamIdleWithUsage) || errors.Is(err, errOpenAISSEIdle) ||
		(info.transport == "websocket" && (s.ttft != nil || errors.Is(err, errOpenAIWSConnClosed)))
	return s
}

func (d *codexGatewayTurn) finish(ctx context.Context, result *OpenAIForwardResult, err error) {
	if d == nil {
		return
	}
	d.mu.Lock()
	if d.finished {
		d.mu.Unlock()
		return
	}
	d.finished = true
	info := d.info
	d.mu.Unlock()
	event := info.sample(result, err)
	if result != nil {
		info.upstream = firstNonEmpty(result.UpstreamModel, info.upstream, result.Model)
	}
	codexGatewayMonitor.record(time.Now(), event)
	fields := []zap.Field{
		zap.String("component", "gateway.codex_oauth"), zap.Int64("account_id", d.id),
		zap.String("requested_model", safeCodexModelLabel(info.requested)), zap.String("upstream_model", safeCodexModelLabel(info.upstream)),
		zap.String("transport", info.transport), zap.String("template_action", info.action), zap.String("integrity", info.integrity),
		zap.Int("retry_count", info.retries), zap.String("retry_reason", info.retryReason),
		zap.Bool("interrupted", event.interrupted), zap.Bool("failed", err != nil),
	}
	if event.ttft != nil {
		fields = append(fields, zap.Int("ttft_ms", *event.ttft))
	}
	logger.FromContext(ctx).Info("codex_oauth_gateway", fields...)
}

var codexModelLabelPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:/-]{0,95}$`)

func safeCodexModelLabel(s string) string {
	if !codexModelLabelPattern.MatchString(s) || strings.HasPrefix(strings.ToLower(s), "sk-") {
		return "unknown"
	}
	return s
}

func startCodexHTTPDiagnostic(ctx context.Context, c *gin.Context, a *Account, body []byte) *codexGatewayTurn {
	if !usesCodexOAuthCompat(a) {
		return nil
	}
	view := parseRawJSONView(body)
	return startCodexTurn(c, a, codexTurnInfo{requested: codexOriginalModel(ctx, view.Get("model").String()), transport: "http", streaming: view.Get("stream").Bool()})
}

func (m codexInstructionMapping) mapWSFrame(c *gin.Context, a *Account, body []byte) ([]byte, error) {
	if !usesCodexOAuthCompat(a) {
		return body, nil
	}
	d := startCodexTurn(c, a, codexTurnInfo{requested: m.source, upstream: m.target, selectedTarget: m.target, streaming: true, transport: "websocket"})
	out, err := m.applyWS(a, body)
	if err != nil {
		d.validation(err, "enforce")
		return body, err
	}
	if !bytes.Equal(body, out) {
		d.template(m.target, "converted")
	}
	return out, nil
}

func codexWSMonitorHooks(ctx context.Context, c *gin.Context, a *Account, hooks *OpenAIWSIngressHooks) *OpenAIWSIngressHooks {
	if !usesCodexOAuthCompat(a) {
		return hooks
	}
	if hooks == nil {
		hooks = &OpenAIWSIngressHooks{}
	}
	wrapped := *hooks
	wrapped.AfterTurn = func(turn int, r *OpenAIForwardResult, err error) {
		codexTurn(c, a).finish(ctx, r, err)
		if hooks.AfterTurn != nil {
			hooks.AfterTurn(turn, r, err)
		}
	}
	return &wrapped
}
