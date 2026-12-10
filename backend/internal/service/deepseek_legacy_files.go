package service

import "encoding/json"

// DeepSeek 旧客户端把 file_id 放在外层，通用 Chat 契约则使用 file.file_id。
func normalizeDeepseekLegacyFiles(body []byte) ([]byte, error) {
	var request map[string]json.RawMessage
	if err := json.Unmarshal(body, &request); err != nil {
		return nil, err
	}
	if _, exists := request["messages"]; !exists {
		return body, nil
	}
	var messages []map[string]json.RawMessage
	if err := json.Unmarshal(request["messages"], &messages); err != nil {
		return nil, err
	}
	changed := false
	for _, message := range messages {
		var parts []map[string]json.RawMessage
		if json.Unmarshal(message["content"], &parts) != nil {
			continue
		}
		for _, part := range parts {
			var kind string
			if json.Unmarshal(part["type"], &kind) != nil || kind != "file" || len(part["file_id"]) == 0 {
				continue
			}
			file := map[string]json.RawMessage{}
			if len(part["file"]) > 0 && string(part["file"]) != "null" {
				if err := json.Unmarshal(part["file"], &file); err != nil {
					return nil, err
				}
			}
			if len(file["file_id"]) == 0 {
				file["file_id"] = part["file_id"]
			}
			encoded, err := json.Marshal(file)
			if err != nil {
				return nil, err
			}
			part["file"] = encoded
			changed = true
		}
		message["content"], _ = json.Marshal(parts)
	}
	if !changed {
		return body, nil
	}
	request["messages"], _ = json.Marshal(messages)
	return json.Marshal(request)
}
