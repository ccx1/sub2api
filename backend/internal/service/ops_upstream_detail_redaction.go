package service

import (
	"encoding/json"
	"regexp"

	"github.com/Wei-Shaw/sub2api/internal/util/logredact"
)

var opsDetailAuthValue = regexp.MustCompile(`(?i)\b(?:bearer|basic)\s+[A-Za-z0-9._~+/=-]+`)
var opsDetailCredentialHeader = regexp.MustCompile(`(?im)\b(?:authorization|proxy-authorization|x-api-key|cookie|set-cookie)\s*[:=]\s*[^\r\n]*`)

func redactOpsDetailText(raw string) string {
	raw = opsDetailAuthValue.ReplaceAllString(raw, "[redacted]")
	raw = opsDetailCredentialHeader.ReplaceAllString(raw, "[credential header redacted]")
	return logredact.RedactText(raw, "authorization", "proxy-authorization", "x-api-key", "api_key", "apikey", "token", "secret", "key", "cookie", "set-cookie", "ticket")
}

// 上游错误字符串也可能嵌入凭据；结构化敏感字段清理不足以保护字符串正文。
func redactOpsDetailStrings(raw string) string {
	var value any
	if json.Unmarshal([]byte(raw), &value) != nil {
		return redactOpsDetailText(raw)
	}
	encoded, err := json.Marshal(redactOpsDetailValue(value, 0))
	if err != nil {
		return "[upstream error detail redacted]"
	}
	return string(encoded)
}

func redactOpsDetailValue(value any, depth int) any {
	if depth > 32 {
		return "[redacted]"
	}
	switch current := value.(type) {
	case string:
		var nested any
		if json.Unmarshal([]byte(current), &nested) == nil {
			encoded, err := json.Marshal(redactOpsDetailValue(nested, depth+1))
			if err != nil {
				return "[redacted]"
			}
			return string(encoded)
		}
		return redactOpsDetailText(current)
	case map[string]any:
		for key, item := range current {
			if isSensitiveKey(key) {
				current[key] = "[REDACTED]"
				continue
			}
			current[key] = redactOpsDetailValue(item, depth+1)
		}
	case []any:
		for i, item := range current {
			current[i] = redactOpsDetailValue(item, depth+1)
		}
	}
	return value
}
