package service

import (
	"bytes"
	"encoding/json"
	"sort"
)

// 对齐 CodexTurnMetadataPayload 的 serde 声明序，未知扩展字段保留并排序。
var codexMetadataWireOrder = []string{
	"installation_id", "session_id", "thread_id", "agent_name", "turn_id",
	"window_id", "window_number", "context_window_id", "request_kind",
	"history_initialization", "forked_from_thread_id", "forked_from_ordinal_exclusive",
	"parent_thread_id", "parent_turn_id", "root_turn_id", "subagent_kind",
	"thread_source", "turn_trigger", "sandbox", "sandbox_mode", "auto_review_enabled",
	"node_repl_auto_review_required", "node_repl_disabled", "workspaces",
	"tool_namespaces_info", "turn_started_at_unix_ms", "history_ingest_requested",
	"analytics_enabled", "compaction",
}

func codexMetadataChildOrder(kind, key string) (string, []string) {
	switch kind {
	case "root":
		switch key {
		case "workspaces", "tool_namespaces_info":
			return key, nil
		case "compaction":
			return "leaf", []string{"trigger", "reason", "implementation", "phase", "strategy"}
		}
	case "workspaces":
		return "workspace", []string{"associated_remote_urls", "latest_git_commit_hash", "has_changes"}
	case "tool_namespaces_info":
		return "namespace", []string{"name", "functions"}
	case "namespace":
		if key == "functions" {
			return "functions", nil
		}
	case "functions":
		return "leaf", []string{"name", "direct", "code_mode_name", "deferred", "source"}
	}
	return "leaf", nil
}

func orderedCodexMetadataKeys(object map[string]any, order []string) []string {
	keys := make([]string, 0, len(object))
	seen := make(map[string]bool, len(order))
	for _, key := range order {
		if _, exists := object[key]; exists {
			keys = append(keys, key)
			seen[key] = true
		}
	}
	var extra []string
	for key := range object {
		if !seen[key] {
			extra = append(extra, key)
		}
	}
	sort.Strings(extra)
	return append(keys, extra...)
}

func encodeCodexMetadataValue(value any, kind string, order []string) ([]byte, error) {
	object, ok := value.(map[string]any)
	if !ok || object == nil {
		var out bytes.Buffer
		encoder := json.NewEncoder(&out)
		encoder.SetEscapeHTML(false)
		if err := encoder.Encode(value); err != nil {
			return nil, err
		}
		return bytes.TrimSuffix(out.Bytes(), []byte{'\n'}), nil
	}
	var out bytes.Buffer
	out.WriteByte('{')
	for i, key := range orderedCodexMetadataKeys(object, order) {
		if i > 0 {
			out.WriteByte(',')
		}
		name, err := encodeCodexMetadataValue(key, "leaf", nil)
		if err != nil {
			return nil, err
		}
		childKind, childOrder := codexMetadataChildOrder(kind, key)
		encoded, err := encodeCodexMetadataValue(object[key], childKind, childOrder)
		if err != nil {
			return nil, err
		}
		out.Write(name)
		out.WriteByte(':')
		out.Write(encoded)
	}
	out.WriteByte('}')
	return out.Bytes(), nil
}
