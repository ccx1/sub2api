package repository

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"time"
)

func openAICPSContinuationCacheKey(key string) string {
	digest := sha256.Sum256([]byte(key))
	return "openai:cps:continuation:" + hex.EncodeToString(digest[:])
}

func (c *gatewayCache) SetOpenAICPSContinuation(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	return c.rdb.Set(ctx, openAICPSContinuationCacheKey(key), value, ttl).Err()
}

func (c *gatewayCache) GetOpenAICPSContinuation(ctx context.Context, key string) ([]byte, error) {
	return c.rdb.Get(ctx, openAICPSContinuationCacheKey(key)).Bytes()
}
