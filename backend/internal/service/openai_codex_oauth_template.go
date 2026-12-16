package service

import (
	"context"
	"fmt"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// 按实际出站账号分流。网关入站的 API Key 与上游凭据类型无关。
func usesCodexOAuthCompat(a *Account) bool {
	return a != nil && a.Type == AccountTypeOAuth && (a.Platform == "" || a.IsOpenAI()) && a.UsesOpenAICodexProtocol()
}

type codexInstructionMapping struct {
	source, target string
	preserve       bool
}

func codexHTTPInstructions(ctx context.Context, account *Account, models codexInstructionMapping) codexInstructionMapping {
	if !usesCodexOAuthCompat(account) {
		return codexInstructionMapping{}
	}
	models.source = codexOriginalModel(ctx, models.source)
	r := openAIAgentRecoveryFromContext(ctx)
	models.preserve = account.RequestIntegrityMode() == "enforce" || r.preservesHistory() || (r != nil && r.nativeReplayPrepared)
	return models
}

// 渠道映射可以先于账号映射执行，优先用本轮入口记录的原始模型。
func codexOriginalModel(ctx context.Context, fallback string) string {
	original, _ := ctx.Value(ctxkey.Model).(string)
	return firstNonEmpty(original, fallback)
}

// 对齐 Codex 的 personality=none，只去掉指定一级标题到下一个一级标题之间的内容。
func codexWithoutPersonality(template string) (string, bool) {
	start := -1
	offset := 0
	for line := range strings.SplitAfterSeq(template, "\n") {
		title := strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
		if start >= 0 && (title == "#" || strings.HasPrefix(title, "# ") || strings.HasPrefix(title, "#\t")) {
			return template[:start] + template[offset:], true
		}
		if title == "# Personality" && start < 0 {
			start = offset
		}
		offset += len(line)
	}
	if start < 0 {
		return "", false
	}
	return strings.TrimSpace(template[:start]), true
}

func codexTemplateMatch(text, template string) (match, withoutPersonality bool) {
	if text == "" || template == "" {
		return false, false
	}
	if sameCodexInstructionTemplate(text, template) {
		return true, false
	}
	if strings.Contains(text, "# Personality") || !strings.Contains(template, "# Personality") {
		return false, false
	}
	stripped, ok := codexWithoutPersonality(template)
	return ok && sameCodexInstructionTemplate(text, stripped), true
}

// 只认可有独立模板来源的模型，不能将未知模型的通用兜底提示当成替换依据。
func codexKnownTemplate(model string) string {
	canonical := openai.CanonicalizeOpenAIModelAliasSpelling(model)
	switch canonical {
	case "gpt-6", "gpt-6-astra", "gpt-5.6", "gpt-5.6-sol", "gpt-5.6-terra", "gpt-5.6-luna",
		"gpt-5.5", "gpt-5.3-codex-spark", "gpt-5.2", "gpt-5.1", "codex-auto-review":
	default:
		if openai.GPT63ModelID(canonical) == "" && openai.GPT62ModelID(canonical) == "" &&
			!openai.IsGPT61SolModelSpelling(canonical) && !openai.IsGPT61TerraModelSpelling(canonical) &&
			!openai.IsGPT6SolOrLunaModelSpelling(canonical) {
			return ""
		}
	}
	return strings.TrimSpace(openai.CodexBaseInstructionsForModel(canonical))
}

// 如果目标模板已就位或输入带自定义内容，原样保留，重复执行不能叠加。
func (m codexInstructionMapping) match(item map[string]any) (replacement string, supplied bool) {
	text, marked := codexBaseInstructionText(item)
	if text == "" {
		return "", false
	}
	if matched, _ := codexTemplateMatch(text, strings.TrimSpace(openai.CodexBaseInstructionsForModel(m.target))); matched {
		return "", true
	}
	if m.source == "" || m.source == m.target {
		return "", marked
	}
	matched, stripped := codexTemplateMatch(text, codexKnownTemplate(m.source))
	if !matched {
		return "", marked
	}
	if m.preserve {
		return "", true
	}
	target := codexKnownTemplate(m.target)
	if stripped {
		if reduced, ok := codexWithoutPersonality(target); ok {
			target = reduced
		}
	}
	return target, true
}

func (m codexInstructionMapping) apply(body map[string]any) (supplied, changed bool) {
	if !isInstructionsEmpty(body) {
		return false, false
	}
	input, _ := body["input"].([]any)
	for _, v := range input {
		item, _ := v.(map[string]any)
		if item["role"] == "user" {
			break
		}
		next, ok := m.match(item)
		if !ok {
			continue
		}
		if next == "" {
			return true, false
		}
		if content, ok := item["content"].([]any); ok {
			content[0].(map[string]any)["text"] = next
		} else {
			item["content"] = next
		}
		return true, true
	}
	return false, false
}

// 透传和 WS 只补丁式替换一个文本节点，保留其他消息及工具定义。
func (m codexInstructionMapping) applyRaw(body []byte) ([]byte, bool, error) {
	if m.target == "" || strings.TrimSpace(gjson.GetBytes(body, "instructions").String()) != "" {
		return body, false, nil
	}
	input := parseRawJSONView(body).Get("input")
	if !input.IsArray() {
		return body, false, nil
	}
	var path, next string
	var supplied bool
	input.ForEach(func(index, item gjson.Result) bool {
		if item.Get("role").String() == "user" {
			return false
		}
		if item.Get("role").String() != "developer" {
			return true
		}
		if typ := item.Get("type").String(); typ != "" && typ != "message" {
			return true
		}
		msg, _ := item.Value().(map[string]any)
		next, supplied = m.match(msg)
		if next != "" {
			path = fmt.Sprintf("input.%d.content", index.Int())
			if item.Get("content").IsArray() {
				path += ".0.text"
			}
		}
		return !supplied
	})
	if next == "" {
		return body, supplied, nil
	}
	out, err := sjson.SetBytes(body, path, next)
	if err != nil {
		return body, false, fmt.Errorf("map Codex base instructions: %w", err)
	}
	return out, true, nil
}

func (m codexInstructionMapping) applyWS(account *Account, body []byte) ([]byte, error) {
	if !usesCodexOAuthCompat(account) || m.source == "" || m.source == m.target || account.RequestIntegrityMode() == "enforce" {
		return body, nil
	}
	next, _, err := m.applyRaw(body)
	return next, err
}
