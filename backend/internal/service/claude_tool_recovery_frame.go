package service

import (
	"errors"
	"strings"
)

var errClaudeRecoveryFrameTooLarge = errors.New("Claude recovery SSE frame exceeds limit")

// 这里只组装有界 SSE 帧，不改动现有各协议的普通流读取器。
type claudeRecoveryFrameAssembler struct {
	name  string
	data  []string
	bytes int
}

func (a *claudeRecoveryFrameAssembler) line(line string, limit int) (name, payload string, ready bool, err error) {
	if line == "" {
		name, payload, ready = a.name, strings.Join(a.data, "\n"), len(a.data) > 0
		*a = claudeRecoveryFrameAssembler{}
		return
	}
	if len(line)+1 > limit-a.bytes {
		return "", "", false, errClaudeRecoveryFrameTooLarge
	}
	a.bytes += len(line) + 1
	field, value, _ := strings.Cut(line, ":")
	value = strings.TrimPrefix(value, " ")
	switch field {
	case "event":
		a.name = value
	case "data":
		a.data = append(a.data, value)
	}
	return
}
