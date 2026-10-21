package service

import (
	"net/http"
	"strings"
)

// 仅用于 Codex OAuth 出站，入站旧客户端和其它平台的兼容字段保持不变。
func projectCodexOutboundHeaders(h http.Header, websocket bool) {
	if h == nil || !codexIdentityEnforcement.Load() {
		return
	}
	// 先迁移已完成账号隔离/票据绑定的旧值，再删别名，避免丢失续写身份。
	if h.Get("session-id") == "" && h.Get("session_id") != "" {
		h.Set("session-id", h.Get("session_id"))
	}
	for key := range h {
		switch strings.ToLower(key) {
		case "session_id", "conversation_id", "x-codex-installation-id", "accept-language":
			delete(h, key)
		case "openai-beta":
			if !websocket {
				delete(h, key)
			}
		}
	}
	if session := h.Get("session-id"); session != "" && h.Get("thread-id") == "" {
		h.Set("thread-id", session)
	}
}
