package repository

import (
	"context"
	"strconv"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/redis/go-redis/v9"
)

const cyberTranscriptLengthsPrefix = "cyber_session_transcript_lengths:"

func (c *gatewayCache) SetIndexedCyberSessionBlocked(ctx context.Context, block service.CyberSessionBlock, ttl time.Duration) error {
	if len(block.Keys) == 0 {
		return nil
	}
	if err := c.SetCyberSessionBlocked(ctx, "", block.Keys, ttl); err != nil {
		return err
	}
	pipe := c.rdb.TxPipeline()
	if len(block.TranscriptLengths) > 0 {
		key := cyberTranscriptLengthsPrefix + strconv.FormatInt(block.APIKeyID, 10)
		members := make([]any, len(block.TranscriptLengths))
		for i, length := range block.TranscriptLengths {
			members[i] = length
		}
		pipe.SAdd(ctx, key, members...)
		pipe.Expire(ctx, key, ttl)
	}
	pipe.Set(ctx, cyberSessionScopePrefix+block.ScopeKey, "1", ttl)
	_, err := pipe.Exec(ctx)
	return err
}

var indexedCyberLengthsScript = redis.NewScript(`
if redis.call('EXISTS', KEYS[1]) == 0 then return {} end
return redis.call('SMEMBERS', KEYS[2])`)

func (c *gatewayCache) CyberSessionTranscriptLengths(ctx context.Context, apiKeyID int64, scopeKey string) ([]int, error) {
	if scopeKey == "" {
		return nil, nil
	}
	values, err := indexedCyberLengthsScript.Run(ctx, c.rdb, []string{cyberSessionScopePrefix + scopeKey, cyberTranscriptLengthsPrefix + strconv.FormatInt(apiKeyID, 10)}).StringSlice()
	if err != nil {
		return nil, err
	}
	lengths := make([]int, 0, len(values))
	for _, value := range values {
		length, err := strconv.Atoi(value)
		if err != nil {
			return nil, err
		}
		lengths = append(lengths, length)
	}
	return lengths, nil
}
