package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"time"
)

const SettingKeyCyberSessionTranscriptFallbackEnabled = "cyber_session_transcript_fallback_enabled"

type CyberSessionBlock struct {
	APIKeyID          int64
	ScopeKey          string
	Keys              []string
	TranscriptLengths []int
}

type cyberTranscriptIndexStore interface {
	SetIndexedCyberSessionBlocked(context.Context, CyberSessionBlock, time.Duration) error
	CyberSessionTranscriptLengths(context.Context, int64, string) ([]int, error)
	FindCyberSessionBlocked(context.Context, []string) (string, error)
}

func CyberSessionScopeKey(apiKeyID int64, clientIP, userAgent string) string {
	raw := "cyber-scope:v1|api_key=" + strconv.FormatInt(apiKeyID, 10) + "|ip=" + strings.TrimSpace(clientIP) + "|ua=" + NormalizeSessionUserAgent(userAgent)
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func (s *OpenAIGatewayService) cyberTranscriptFallbackEnabled(ctx context.Context) bool {
	if s == nil || s.settingService == nil {
		return false
	}
	s.settingService.GetCyberSessionBlockRuntime(ctx)
	entry, _ := s.settingService.cyberSessionBlockRuntimeCache.Load().(*cachedCyberSessionBlockRuntime)
	return entry != nil && entry.enabled && !entry.strict && entry.transcriptFallback
}

func (s *OpenAIGatewayService) MarkCyberSessionTranscriptBlocked(ctx context.Context, apiKeyID int64, body []byte, clientIP, userAgent string) {
	if !s.cyberTranscriptFallbackEnabled(ctx) {
		return
	}
	store, ok := s.cache.(cyberTranscriptIndexStore)
	if !ok {
		return
	}
	block := CyberSessionBlock{APIKeyID: apiKeyID, ScopeKey: CyberSessionScopeKey(apiKeyID, clientIP, userAgent)}
	for _, prefix := range CyberSessionTranscriptBlocks(apiKeyID, body) {
		block.Keys = append(block.Keys, prefix.Key)
		block.TranscriptLengths = append(block.TranscriptLengths, prefix.Length)
	}
	_, ttl := s.CyberSessionBlockRuntime(ctx)
	_ = store.SetIndexedCyberSessionBlocked(ctx, block, ttl)
}

// 显式身份始终优先；仅对未提供身份的旧客户端执行显式启用的转录回退。
func (s *OpenAIGatewayService) FindCyberSessionTranscriptBlocked(ctx context.Context, apiKeyID int64, body []byte, clientIP, userAgent string, identity CyberSessionIdentityResolution) string {
	if identity.Metadata.Status != OpenAIClientSessionIdentityMissing || !s.cyberTranscriptFallbackEnabled(ctx) {
		return ""
	}
	store, ok := s.cache.(cyberTranscriptIndexStore)
	if !ok {
		return ""
	}
	lengths, err := store.CyberSessionTranscriptLengths(ctx, apiKeyID, CyberSessionScopeKey(apiKeyID, clientIP, userAgent))
	if err != nil {
		return ""
	}
	keys := cyberSessionTranscriptKeysAt(apiKeyID, body, lengths)
	if len(keys) == 0 {
		return ""
	}
	matched, err := store.FindCyberSessionBlocked(ctx, keys)
	if err != nil {
		return ""
	}
	return matched
}

func (s *OpenAIGatewayService) FindCyberSessionBlockWithTranscript(ctx context.Context, apiKeyID int64, body []byte, clientIP, userAgent string, identity CyberSessionIdentityResolution) string {
	if key := s.FindCyberSessionBlockedForIdentity(ctx, identity); key != "" {
		return key
	}
	return s.FindCyberSessionTranscriptBlocked(ctx, apiKeyID, body, clientIP, userAgent, identity)
}
