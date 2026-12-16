package service

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"time"

	"github.com/tidwall/gjson"
)

type codexContractSource interface {
	FetchCodexContract(context.Context, string, string) ([]byte, error)
}

// 与版本同步解耦。失败只报告诊断，不覆盖本地模板、版本优先级或其他账号的设置。
func (s *OpenAICodexVersionSyncService) checkCodexContract(ctx context.Context, version string) {
	src, ok := s.githubClient.(codexContractSource)
	if !ok {
		return
	}
	monitor := &codexGatewayMonitor
	monitor.mu.Lock()
	last := monitor.check
	monitor.mu.Unlock()
	if last != nil && last.Version == version && last.Status != "unavailable" {
		return
	}
	status := verifyCodexContract(ctx, src, version)
	monitor.mu.Lock()
	monitor.check = &status
	monitor.mu.Unlock()
	if status.Status != "passed" {
		slog.WarnContext(ctx, "codex_oauth_contract_check", "version", version, "status", status.Status, "reason", status.Reason)
	} else {
		slog.InfoContext(ctx, "codex_oauth_contract_check", "version", version, "status", status.Status)
	}
}

func verifyCodexContract(ctx context.Context, src codexContractSource, version string) codexCompatibilityStatus {
	status := codexCompatibilityStatus{Version: version, CheckedAt: time.Now().UTC(), Status: "passed"}
	tests := []struct {
		path, reason string
		check        func([]byte) bool
	}{
		{"codex-api/src/common.rs", "request", codexRequestContract},
		{"codex-api/src/sse/responses.rs", "response", codexResponseContract},
		{"models-manager/models.json", "templates", codexTemplateContract},
	}
	for _, tc := range tests {
		b, err := src.FetchCodexContract(ctx, version, tc.path)
		if err != nil {
			status.Status, status.Reason = "unavailable", tc.reason
			break
		}
		if !tc.check(b) {
			status.Status, status.Reason = "review", tc.reason
			break
		}
	}
	return status
}

func codexStructHas(code, name string, fields ...string) bool {
	_, body, ok := strings.Cut(code, "pub struct "+name+" {")
	if !ok {
		return false
	}
	body, _, ok = strings.Cut(body, "\n}")
	if !ok {
		return false
	}
	lines := make(map[string]bool)
	for line := range strings.SplitSeq(body, "\n") {
		lines[strings.TrimSpace(line)] = true
	}
	for _, field := range fields {
		if !lines[field] {
			return false
		}
	}
	return true
}

func codexRequestContract(raw []byte) bool {
	return codexStructHas(string(raw), "ResponsesApiRequest", "pub model: String,", "pub input: Vec<ResponseItem>,", "pub stream: bool,", "pub store: bool,", "pub stream_options: Option<StreamOptions>,", "pub tools: Option<ResponsesApiTools>,", "pub tool_choice: String,", "pub parallel_tool_calls: bool,", "pub reasoning: Option<Reasoning>,")
}

func codexResponseContract(raw []byte) bool {
	code := string(raw)
	if !codexStructHas(code, "ResponsesStreamEvent", "pub(crate) kind: String,", "response: Option<Value>,", "delta: Option<String>,") {
		return false
	}
	code, _, _ = strings.Cut(code, "#[cfg(test)]\nmod tests")
	for _, name := range []string{"response.failed", "response.completed", "response.incomplete"} {
		if !strings.Contains(code, `"`+name+`"`) {
			return false
		}
	}
	// 仅使用固定的无业务内容样例，不向上游发起推理或计费请求。
	const payload = `{"type":"response.completed","response":{"status":"completed","output":[],"usage":{"input_tokens":17,"output_tokens":3}}}`
	const sse = "event: response.completed\ndata: " + payload + "\n\n"
	typ, _, ok := extractOpenAISSETerminalEvent(sse)
	usage := (&OpenAIGatewayService{}).parseSSEUsageFromBody(sse)
	var ws OpenAIUsage
	parseOpenAIWSResponseUsageFromCompletedEvent([]byte(payload), &ws)
	nonstream, parsed := extractOpenAIUsageFromJSONBytes([]byte(gjson.Get(payload, "response").Raw))
	return ok && typ == "response.completed" && parsed && usage != nil && usage.InputTokens == 17 && usage.OutputTokens == 3 && ws.InputTokens == 17 && ws.OutputTokens == 3 && nonstream.InputTokens == 17 && nonstream.OutputTokens == 3
}

func codexTemplateContract(raw []byte) bool {
	var manifest struct {
		Models []struct {
			Slug     string `json:"slug"`
			Messages struct {
				Template string `json:"instructions_template"`
			} `json:"model_messages"`
		} `json:"models"`
	}
	if json.Unmarshal(raw, &manifest) != nil {
		return false
	}
	checked := 0
	for _, model := range manifest.Models {
		if !strings.HasPrefix(model.Slug, "gpt-") {
			continue
		}
		template := codexKnownTemplate(model.Slug)
		if template == "" {
			// 新的编号模型需要适配确认。实验别名不作为本地模板来源。
			if suffix := strings.TrimPrefix(model.Slug, "gpt-"); suffix != "" && suffix[0] >= '0' && suffix[0] <= '9' {
				return false
			}
			continue
		}
		if !sameCodexInstructionTemplate(strings.TrimSpace(model.Messages.Template), template) || !codexFixtureRoundTrip(model.Slug, model.Messages.Template) {
			return false
		}
		checked++
	}
	return checked > 0
}

func codexFixtureRoundTrip(model, template string) bool {
	request := map[string]any{
		"model": model, "stream": true, "store": false,
		"stream_options": map[string]any{"reasoning_summary_delivery": codexSummaryDelivery},
		"input": []any{map[string]any{"type": "message", "role": "developer", "content": []any{map[string]any{"type": "input_text", "text": template}}},
			map[string]any{"type": "message", "role": "user", "content": "compatibility check"}},
	}
	converted := applyCodexOAuthTransform(request, true, false)
	if converted.Error != nil || !isInstructionsEmpty(request) {
		return false
	}
	data, err := json.Marshal(request)
	if err != nil {
		return false
	}
	view := parseRawJSONView(data)
	return view.Get("model").String() == model && view.Get("stream").Type == gjson.True && view.Get("store").Type == gjson.False &&
		view.Get("input.0.content.0.text").String() == template && view.Get("input.#").Int() == 2 &&
		view.Get("stream_options.reasoning_summary_delivery").String() == codexSummaryDelivery
}
