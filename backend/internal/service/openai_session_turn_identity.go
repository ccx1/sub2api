package service

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

type openAISessionTurnIdentity struct {
	session string
	thread  string
}

// 仅修改出站身份字段，输入历史、工具结果、凭据与客户端原聊天均保持原样。
func rewriteOpenAISessionTurnIdentity(req *http.Request, body []byte, id openAISessionTurnIdentity) (*http.Request, error) {
	next := req.Clone(req.Context())
	oldSession, oldThread := sessionTurnHeader(req.Header, "session-id"), sessionTurnHeader(req.Header, "thread-id")
	if oldSession == "" {
		oldSession = sessionTurnHeader(req.Header, "session_id")
	}
	for _, key := range []string{"session-id", "session_id"} {
		deleteOpenAIHeaderEqualFold(next.Header, key)
		next.Header.Set(key, id.session)
	}
	for _, key := range []string{"thread-id", "thread_id", "conversation_id"} {
		if sessionTurnHeader(req.Header, key) != "" || key == "thread-id" {
			deleteOpenAIHeaderEqualFold(next.Header, key)
			next.Header.Set(key, id.thread)
		}
	}
	if value := sessionTurnHeader(req.Header, "x-client-request-id"); value != "" && (value == oldThread || value == oldSession) {
		deleteOpenAIHeaderEqualFold(next.Header, "x-client-request-id")
		next.Header.Set("x-client-request-id", id.thread)
	}
	if value := sessionTurnHeader(req.Header, "x-codex-window-id"); value != "" {
		deleteOpenAIHeaderEqualFold(next.Header, "x-codex-window-id")
		next.Header.Set("x-codex-window-id", sessionTurnWindowID(value, id.thread))
	}
	if raw := sessionTurnHeader(req.Header, "x-codex-turn-metadata"); raw != "" {
		updated, err := rewriteSessionTurnMetadata(raw, id)
		if err != nil {
			return nil, err
		}
		deleteOpenAIHeaderEqualFold(next.Header, "x-codex-turn-metadata")
		next.Header.Set("x-codex-turn-metadata", updated)
	}
	updated, err := rewriteSessionTurnBody(body, id, oldSession, oldThread)
	if err != nil {
		return nil, err
	}
	next.Body = io.NopCloser(bytes.NewReader(updated))
	next.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(updated)), nil }
	next.ContentLength = int64(len(updated))
	return next, nil
}

func rewriteSessionTurnBody(body []byte, id openAISessionTurnIdentity, oldSession, oldThread string) ([]byte, error) {
	metadata := gjson.GetBytes(body, "client_metadata")
	cacheKey := gjson.GetBytes(body, "prompt_cache_key").String()
	replacement := ""
	for _, value := range []string{oldSession, metadata.Get("session_id").String()} {
		if cacheKey != "" && cacheKey == value {
			replacement = id.session
		}
	}
	if replacement == "" && cacheKey != "" && (cacheKey == oldThread || cacheKey == metadata.Get("thread_id").String()) {
		replacement = id.thread
	}
	if replacement != "" {
		updated, err := sjson.SetBytes(body, "prompt_cache_key", replacement)
		if err != nil {
			return nil, err
		}
		body = updated
	}
	if !metadata.IsObject() {
		return body, nil
	}
	updated, err := rewriteSessionTurnMetadata(metadata.Raw, id)
	if err != nil {
		return nil, err
	}
	return sjson.SetRawBytes(body, "client_metadata", []byte(updated))
}

func rewriteSessionTurnMetadata(raw string, id openAISessionTurnIdentity) (string, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &fields); err != nil {
		return "", err
	}
	if fields == nil {
		return raw, nil
	}
	for key, value := range map[string]string{"session_id": id.session, "thread_id": id.thread} {
		fields[key], _ = json.Marshal(value)
	}
	for _, key := range []string{"window_id", "x-codex-window-id"} {
		if value := gjson.Get(raw, key).String(); value != "" {
			fields[key], _ = json.Marshal(sessionTurnWindowID(value, id.thread))
		}
	}
	if embedded := gjson.Get(raw, "x-codex-turn-metadata"); embedded.Type == gjson.String {
		updated, err := rewriteSessionTurnMetadata(embedded.String(), id)
		if err != nil {
			return "", err
		}
		fields["x-codex-turn-metadata"], _ = json.Marshal(updated)
	}
	updated, err := json.Marshal(fields)
	return string(updated), err
}

func sessionTurnWindowID(value, thread string) string {
	if _, suffix, ok := strings.Cut(value, ":"); ok {
		return thread + ":" + suffix
	}
	return thread + ":0"
}

func sessionTurnHeader(headers http.Header, name string) string {
	if value := headers.Get(name); value != "" {
		return value
	}
	for key, values := range headers {
		if strings.EqualFold(key, name) && len(values) > 0 {
			return values[0]
		}
	}
	return ""
}
