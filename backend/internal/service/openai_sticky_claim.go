package service

import (
	"context"
	"errors"
	"strings"
	"time"
)

// SessionAccountBindingSwap 保持当前/旧哈希键在同一原子操作中更新。
type SessionAccountBindingSwap struct {
	SessionHash       string
	LegacySessionHash string
	ExpectedAccountID int64
	AccountID         int64
	TTL               time.Duration
	LegacyTTL         time.Duration
	ReadLegacy        bool
	WriteLegacy       bool
}

type openAIStickyBindingSnapshotContextKey struct{}

var errOpenAIStickyBindingChanged = errors.New("another request owns the sticky session")

type openAIStickyBindingSnapshot struct {
	groupID   int64
	session   string
	accountID int64
	known     bool
}

func withOpenAIStickyBindingSnapshot(ctx context.Context, groupID *int64, sessionHash string, accountID int64, known bool) context.Context {
	return context.WithValue(ctx, openAIStickyBindingSnapshotContextKey{}, &openAIStickyBindingSnapshot{
		groupID: derefGroupID(groupID), session: strings.TrimSpace(sessionHash), accountID: accountID, known: known,
	})
}

func openAIStickyBindingSnapshotFromContext(ctx context.Context, groupID *int64, sessionHash string) *openAIStickyBindingSnapshot {
	snapshot, _ := ctx.Value(openAIStickyBindingSnapshotContextKey{}).(*openAIStickyBindingSnapshot)
	if snapshot == nil || snapshot.groupID != derefGroupID(groupID) || snapshot.session != strings.TrimSpace(sessionHash) {
		return nil
	}
	return snapshot
}

func (s *OpenAIGatewayService) setStickySessionAccountIDIfUnchanged(ctx context.Context, groupID *int64, sessionHash string, accountID int64, ttl time.Duration) error {
	snapshot := openAIStickyBindingSnapshotFromContext(ctx, groupID, sessionHash)
	if s == nil || s.cache == nil || snapshot == nil || !snapshot.known || accountID <= 0 {
		return errors.New("sticky binding observation unavailable")
	}
	cache, ok := s.cache.(interface {
		CompareAndSwapSessionAccountID(context.Context, int64, SessionAccountBindingSwap) (bool, error)
	})
	if !ok {
		return errors.New("atomic sticky binding cache unavailable")
	}
	swap := SessionAccountBindingSwap{
		SessionHash: s.openAISessionCacheKey(sessionHash), LegacySessionHash: s.openAILegacySessionCacheKey(ctx, sessionHash),
		ExpectedAccountID: snapshot.accountID, AccountID: accountID, TTL: ttl, LegacyTTL: s.openAIStickyLegacyTTL(ttl),
		ReadLegacy: s.openAISessionHashReadOldFallbackEnabled(), WriteLegacy: s.openAISessionHashDualWriteOldEnabled(),
	}
	applied, err := cache.CompareAndSwapSessionAccountID(ctx, derefGroupID(groupID), swap)
	if err != nil {
		return err
	}
	if !applied {
		return errOpenAIStickyBindingChanged
	}
	return nil
}

func (s *OpenAIGatewayService) bindObservedOpenAIStickySession(ctx context.Context, groupID *int64, sessionHash string, accountID int64, ttl time.Duration) error {
	if s == nil || s.cache == nil || accountID <= 0 || strings.TrimSpace(sessionHash) == "" {
		return nil
	}
	snapshot := openAIStickyBindingSnapshotFromContext(ctx, groupID, sessionHash)
	if snapshot == nil {
		return s.writeStickySessionAccountID(ctx, groupID, sessionHash, accountID, ttl)
	}
	if !snapshot.known {
		return nil
	}
	if _, ok := s.cache.(interface {
		CompareAndSwapSessionAccountID(context.Context, int64, SessionAccountBindingSwap) (bool, error)
	}); ok {
		err := s.setStickySessionAccountIDIfUnchanged(ctx, groupID, sessionHash, accountID, ttl)
		if errors.Is(err, errOpenAIStickyBindingChanged) {
			return nil
		}
		return err
	}
	// 旧缓存仅用于兼容；生产实现始终使用上面的Redis原子路径。
	current, err := s.getStickySessionAccountID(ctx, groupID, sessionHash)
	if err != nil && !errors.Is(err, ErrStickySessionNotFound) {
		return err
	}
	if current > 0 && current != snapshot.accountID && current != accountID {
		return nil
	}
	return s.writeStickySessionAccountID(ctx, groupID, sessionHash, accountID, ttl)
}
