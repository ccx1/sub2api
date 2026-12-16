package service

import (
	"bytes"
	"reflect"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// 重试复用上一版请求。只有本轮由网关生成的顶层模板允许跟随备用模型变更。
func (m codexInstructionMapping) compactRetry(c *gin.Context, a *Account, body []byte) ([]byte, error) {
	d := codexTurn(c, a)
	info := d.snapshot()
	action := ""
	next := body
	var err error
	if c != nil && c.Request != nil {
		r := openAIAgentRecoveryFromContext(c.Request.Context())
		m.preserve = r.preservesHistory() || (r != nil && r.nativeReplayPrepared)
	}
	if !m.preserve {
		switch {
		case info.action == "generated" && gjson.GetBytes(body, "instructions").String() == defaultCodexSynthInstructions(m.source):
			if target := codexKnownTemplate(m.target); target != "" {
				next, err = sjson.SetBytes(body, "instructions", defaultCodexSynthInstructions(m.target))
				action = "regenerated"
			}
		case a.RequestIntegrityMode() != "enforce":
			next, _, err = m.applyRaw(body)
			if !bytes.Equal(next, body) {
				action = "converted"
			}
		}
	}
	if err != nil {
		d.validation(err, "enforce")
		return body, err
	}
	d.template(m.target, action)
	d.selectedModel(m.target)
	d.retry("compact_model_fallback")
	return next, nil
}

// 只在验证副本上重建可证实的映射。保留原始角色、用户文本、顺序、工具和所有未知字段。
func compareCodexOAuthInstructions(a *Account, before, after map[string]any, turn codexTurnInfo) {
	src, _ := before["model"].(string)
	dst, _ := after["model"].(string)
	if dst != "" && dst == turn.selectedTarget && src != "" {
		before["model"] = dst
	}
	input, _ := before["input"].([]any)
	out, _ := after["input"].([]any)
	if len(input) != len(out) {
		return
	}
	for i, v := range input {
		item, _ := v.(map[string]any)
		candidate, _ := out[i].(map[string]any)
		const field = "internal_chat_message_metadata_passthrough"
		if _, exists := candidate[field]; !exists {
			delete(item, field)
		}
	}
	source := firstNonEmpty(turn.requested, src)
	if source == dst || dst == "" || a.RequestIntegrityMode() == "enforce" || !isInstructionsEmpty(before) {
		return
	}
	approved := dst == normalizeOpenAIModelForUpstream(a, a.GetMappedModel(src)) || dst == turn.selectedTarget
	if !approved {
		return
	}
	if codexKnownTemplate(source) == "" || codexKnownTemplate(dst) == "" || reflect.DeepEqual(input, out) {
		return
	}
	// 必须由原文推导出目标文本，不能按角色或标记一概跳过内容比较。
	_, _ = (codexInstructionMapping{source: source, target: dst}).apply(before)
}
