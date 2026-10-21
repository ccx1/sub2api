package service

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tidwall/gjson"
)

// 每条连接单独维护最新事实；普通请求不会安装此状态或消费内部帧。
type openAICPSResponseState struct {
	mu      sync.Mutex
	headers http.Header
	onQuota func(http.Header)
}

func newOpenAICPSResponseState(headers http.Header, observe func(http.Header)) *openAICPSResponseState {
	state := &openAICPSResponseState{headers: headers.Clone(), onQuota: observe}
	state.observeQuota(headers, headers)
	return state
}

func (s *openAICPSResponseState) Headers() http.Header {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.headers.Clone()
}

func (s *openAICPSResponseState) Merge(headers http.Header) {
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.headers == nil {
		s.headers = make(http.Header)
	}
	for k, v := range headers {
		s.headers[k] = append([]string(nil), v...)
	}
	merged := s.headers.Clone()
	s.mu.Unlock()
	s.observeQuota(headers, merged)
}

func (s *openAICPSResponseState) observeQuota(update, merged http.Header) {
	if s.onQuota == nil || ParseCodexRateLimitHeaders(update) == nil {
		return
	}
	snapshot := update.Clone()
	// 局部更新沿用窗口映射与额度来源；不能重放旧用量或重新锚定旧重置倒计时。
	for _, key := range []string{"x-codex-primary-window-minutes", "x-codex-secondary-window-minutes", "x-codex-active-limit"} {
		if snapshot.Get(key) == "" && merged.Get(key) != "" {
			snapshot.Set(key, merged.Get(key))
		}
	}
	s.onQuota(snapshot)
}

func (s *openAICPSResponseState) Observe(payload []byte, eventType ...string) bool {
	if s == nil {
		return false
	}
	root := gjson.ParseBytes(payload)
	event := root.Get("type").String()
	if event == "" && len(eventType) > 0 {
		event = eventType[0]
	}
	if event != "response.metadata" && event != "codex.response.metadata" && event != "codex.rate_limits" {
		return false
	}
	update := make(http.Header)
	if event == "codex.rate_limits" {
		update = openAICPSQuotaEventHeaders(root)
	} else {
		for _, path := range []string{"headers", "response.headers"} {
			root.Get(path).ForEach(func(key, value gjson.Result) bool {
				if value.IsArray() {
					value = value.Get("0")
				}
				if value.Type == gjson.String && openAICPSResponseMetadataAllowed(key.String()) && validOpenAICPSProtocolHeader(value.String()) {
					update.Set(key.String(), value.String())
				}
				return true
			})
		}
	}
	s.Merge(update)
	return true
}

func openAICPSResponseMetadataAllowed(name string) bool {
	name = strings.ToLower(name)
	return name == "x-codex-turn-state" || name == "x-request-id" || name == "openai-model" || name == "x-openai-model" || name == "x-models-etag" || name == "x-reasoning-included" || name == "retry-after" || codexTicketSignalHeaderAllowed(name)
}

func openAICPSQuotaEventHeaders(root gjson.Result) http.Header {
	h := make(http.Header)
	if signals := observeCodexTicketSignals(nil, root, "codex.rate_limits"); signals != nil {
		if signals.PlanType != "" {
			h.Set("x-codex-plan-type", signals.PlanType)
		}
		if signals.ActiveLimit != "" {
			h.Set("x-codex-active-limit", signals.ActiveLimit)
		}
		for _, q := range signals.Quota {
			if q.ID != "primary" && q.ID != "secondary" {
				continue
			}
			prefix := "x-codex-" + q.ID + "-"
			if q.UsedPercent != nil {
				h.Set(prefix+"used-percent", strconv.FormatFloat(*q.UsedPercent, 'f', -1, 64))
			}
			if q.WindowMinutes != nil {
				h.Set(prefix+"window-minutes", strconv.FormatInt(*q.WindowMinutes, 10))
			}
			if q.ResetAfterSeconds != nil {
				h.Set(prefix+"reset-after-seconds", strconv.FormatInt(*q.ResetAfterSeconds, 10))
			} else if q.ResetAt != nil {
				seconds := int64(time.Until(*q.ResetAt).Seconds())
				if seconds < 0 {
					seconds = 0
				}
				h.Set(prefix+"reset-after-seconds", strconv.FormatInt(seconds, 10))
			}
		}
	}
	return h
}

func (s *OpenAIGatewayService) newOpenAICPSResponseState(ctx context.Context, a *Account, headers http.Header, model string) *openAICPSResponseState {
	return newOpenAICPSResponseState(headers, func(update http.Header) {
		if a == nil || a.IsShadow() || isCodexSparkModel(model) || update.Get("x-codex-active-limit") != "" && update.Get("x-codex-active-limit") != "codex" {
			return
		}
		s.UpdateCodexUsageSnapshotFromHeaders(context.WithoutCancel(ctx), a.ID, update)
	})
}
