package service

import (
	"encoding/json"

	"github.com/tidwall/gjson"
)

// 协议身份只查顶层与 metadata，避免每个字段再次扫描大图片/附件正文。
func openAICPSContextBody(body []byte) []byte {
	if len(body) < 64*1024 {
		return body
	}
	fields := make(map[string]json.RawMessage)
	gjson.ParseBytes(body).ForEach(func(key, value gjson.Result) bool {
		name := key.String()
		switch name {
		case "client_metadata", "context", "session_id", "thread_id", "conversation_id", "prompt_cache_key", "turn_id", "turnMetadata", "turn_metadata", "turnState", "turn_state", "x-codex-turn-metadata", "x-codex-turn-state", "betaFeatures", "includeTimingMetrics", "codexWindowId", "parentThreadId", "version", "x-client-request-id":
			fields[name] = json.RawMessage(value.Raw)
		}
		return true
	})
	encoded, err := json.Marshal(fields)
	if err != nil {
		return body
	}
	return encoded
}
