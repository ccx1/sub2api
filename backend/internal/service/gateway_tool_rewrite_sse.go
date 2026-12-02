package service

import (
	"bytes"
	"strings"
)

// 保留原 SSE event 行，仅在跨 delta 假名确实需要改写时重建载荷。
func restoreToolNameSSEBlock(restorer *toolNameStreamRestorer, block string, write func(string) error) error {
	dataAt := strings.Index(block, "data:")
	if restorer == nil || dataAt < 0 {
		return write(block)
	}
	start := dataAt + len("data:")
	if start < len(block) && block[start] == ' ' {
		start++
	}
	end := len(block) - len("\n\n")
	if end < start {
		end = len(block)
	}
	payload := streamEventBytes(block[start:end])
	var restored [2][]byte
	n := restorer.restoreInto(payload, &restored)
	for i, event := range restored[:n] {
		if i == n-1 && bytes.Equal(event, payload) {
			if err := write(block); err != nil {
				return err
			}
			continue
		}
		prefix := block[:start]
		if i == 0 && n == 2 {
			prefix = "event: content_block_delta\ndata: "
		}
		if err := write(prefix + string(event) + "\n\n"); err != nil {
			return err
		}
	}
	return nil
}
