package handler

import (
	"bytes"
	"context"

	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

// 普通工具声明与有call_id的业务结果保持零分配快路径。
func mayContainCodexAgentContext(body []byte) bool {
	if !service.JSONMayEscapePlainASCII(body) &&
		(!bytes.Contains(body, []byte("function_call_output")) || !bytes.Contains(body, []byte("agent"))) {
		return false
	}
	return service.ResponsesInputHasAgentFunctionCallOutput(body)
}

// 兼容直接normalizer调用；生产HTTP仅在compact与非原生出口应用来源快照。
func normalizeCodexUntrustedContext(body []byte) ([]byte, bool) {
	if !mayContainCodexAgentContext(body) {
		return body, false
	}
	ctx := apicompat.WithCodexLegacyContextSource(context.Background(), body)
	return apicompat.ApplyCodexLegacyContext(ctx, body)
}

func normalizeCodexCompactContext(ctx context.Context, body []byte, compact bool) ([]byte, bool) {
	if !compact {
		return body, false
	}
	return apicompat.ApplyCodexLegacyContext(ctx, body)
}
