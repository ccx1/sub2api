package service

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/sjson"
)

// 新版 Codex 将基础指令放在 developer 消息中。普通开发者提示不能代替基础指令。
func codexBaseInstructionText(item map[string]any) (string, bool) {
	if item["role"] != "developer" || (item["type"] != nil && item["type"] != "message") {
		return "", false
	}
	text, _ := item["content"].(string)
	if parts, ok := item["content"].([]any); ok && len(parts) == 1 {
		part, _ := parts[0].(map[string]any)
		if part["type"] != "input_text" {
			return "", false
		}
		text, _ = part["text"].(string)
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return "", false
	}
	meta, _ := item["internal_chat_message_metadata_passthrough"].(map[string]any)
	kinds, _ := meta["content_item_kinds"].([]any)
	return text, len(kinds) == 1 && kinds[0] == "model.base_instructions"
}

// 仅比较时忽略换行格式和行尾空白。保留行内空格、缩进和空行，不改写客户端原文。
func sameCodexInstructionTemplate(text, template string) bool {
	if text == template {
		return true
	}
	for text != "" && template != "" {
		line, rest := cutCodexInstructionLine(text)
		want, remaining := cutCodexInstructionLine(template)
		if line != want {
			return false
		}
		text, template = rest, remaining
	}
	return text == template
}

func cutCodexInstructionLine(text string) (string, string) {
	i := strings.IndexAny(text, "\r\n")
	if i < 0 {
		return strings.TrimRight(text, " \t"), ""
	}
	rest := text[i+1:]
	if text[i] == '\r' {
		rest = strings.TrimPrefix(rest, "\n")
	}
	return strings.TrimRight(text[:i], " \t"), rest
}

func codexInputHasBaseInstructions(body map[string]any) bool {
	model, _ := body["model"].(string)
	found, _ := (codexInstructionMapping{target: model}).apply(body)
	return found
}

const codexSummaryDelivery = "sequential_cutoff"

// 仅为 OAuth 续写比较创建临时副本。失败时保留原帧，沿用严格比较。
func codexWSComparisonPayload(account *Account, body []byte) []byte {
	if !usesCodexOAuthCompat(account) || !parseRawJSONView(body).Get("request_country").Exists() {
		return body
	}
	if next, err := sjson.DeleteBytes(body, "request_country"); err == nil {
		return next
	}
	return body
}

func normalizeCodexStreamOptions(body map[string]any, compact bool) bool {
	raw, exists := body["stream_options"]
	if !exists {
		return false
	}
	options, _ := raw.(map[string]any)
	if compact || options["reasoning_summary_delivery"] != codexSummaryDelivery {
		delete(body, "stream_options")
		return true
	}
	if len(options) == 1 {
		return false
	}
	body["stream_options"] = map[string]any{"reasoning_summary_delivery": codexSummaryDelivery}
	return true
}

func normalizeCodexStreamOptionsBody(body []byte, compact bool) ([]byte, bool, error) {
	options := parseRawJSONView(body).Get("stream_options")
	if !options.Exists() {
		return body, false, nil
	}
	fields := map[string]any{"stream_options": options.Value()}
	if !normalizeCodexStreamOptions(fields, compact) {
		return body, false, nil
	}
	var next []byte
	var err error
	if kept, ok := fields["stream_options"]; ok {
		next, err = sjson.SetBytes(body, "stream_options", kept)
	} else {
		next, err = sjson.DeleteBytes(body, "stream_options")
	}
	if err != nil {
		return body, false, fmt.Errorf("normalize Codex stream_options: %w", err)
	}
	return next, true, nil
}

// 只有 Codex OAuth 使用这两个出站头。沿用账号和 API Key 隔离，不能将原始值直接加入 HTTP 白名单。
// 有显式线程时不要用会话或缓存键覆盖它。调用方随后仍按原策略应用账号级设置。
func setCodexHTTPConversationHeaders(h http.Header, c *gin.Context, account *Account) {
	if !usesCodexOAuthCompat(account) || c == nil || c.Request == nil {
		return
	}
	client := c.Request.Header
	session := strings.TrimSpace(client.Get("session-id"))
	thread := strings.TrimSpace(client.Get("thread-id"))
	if session == "" && thread == "" {
		return
	}
	source := codexAccountIdentitySource(c, account)
	apiKeyID := getAPIKeyIDFromContext(c)
	hasNamespace := codexAccountIdentityNamespace(source) != ""
	isolate := func(kind, raw string) string {
		if !hasNamespace {
			return isolateOpenAISessionID(apiKeyID, raw)
		}
		return scopeCodexAccountIdentityValue(source, apiKeyID, kind, raw)
	}
	if session != "" {
		// 旧版头可能已从缓存键生成，不能与显式 session-id 同时携带不同的值。
		h.Del("session_id")
		h.Set("session-id", isolate("session", session))
	}
	if thread != "" {
		h.Set("thread-id", isolate("thread", thread))
	}
}
