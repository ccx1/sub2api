package service

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
)

// 每次账号尝试只允许可验证的 Codex 原生转换推进历史摘要。
type codexHTTPHistory struct {
	nativeInputDigest  [32]byte
	nativeInstructions string
}

var errCodexHistoryInputChanged = errors.New("protected input changed before Codex conversion")

func openAIAgentRecoveryInputValueDigest(value any) [32]byte {
	canonical, err := json.Marshal(value)
	if err != nil {
		return [32]byte{}
	}
	return sha256.Sum256(canonical)
}

func (r *openAIAgentRecoveryRequest) configureCodexHistory(opts *codexOAuthTransformOptions, httpTransport bool) {
	opts.PreserveReadableReplay = r.preservesHistory()
	if httpTransport && r != nil && r.nativeReplayPrepared && !r.omittedHistory && !r.omitted400History && !r.disallowLearning {
		opts.protectedHistory = &r.codexHTTPHistory
	}
}
