package service

import (
	"maps"
	"strings"
)

// 退役模式的历史配置仅留在原存储中，不再通过接口传播或写回。
func IsRetiredAccountPrivateExtraKey(key string) bool {
	return strings.HasPrefix(key, "openai_cps_")
}

func DropRetiredAccountExtra(extra map[string]any) {
	for key := range extra {
		if IsRetiredAccountPrivateExtraKey(key) {
			delete(extra, key)
		}
	}
}

func RedactRetiredAccountExtra(extra map[string]any) map[string]any {
	result := maps.Clone(extra)
	DropRetiredAccountExtra(result)
	return result
}
