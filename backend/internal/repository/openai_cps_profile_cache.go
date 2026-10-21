package repository

import (
	"context"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/redis/go-redis/v9"
)

const openAICPSProfileCacheKey = "openai:cps:profiles:v2"

func (c *gatewayCache) GetOpenAICPSProfileCache(ctx context.Context) ([]byte, error) {
	body, err := c.rdb.Get(ctx, openAICPSProfileCacheKey).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, nil
	}
	return body, err
}

func (c *gatewayCache) CompareAndSwapOpenAICPSProfileCache(ctx context.Context, previous, next []byte, ttl time.Duration) (bool, error) {
	const script = `
local current = redis.call('GET', KEYS[1])
if (current or '') ~= ARGV[1] then return 0 end
redis.call('SET', KEYS[1], ARGV[2], 'PX', ARGV[3])
return 1`
	result, err := c.rdb.Eval(ctx, script, []string{openAICPSProfileCacheKey}, string(previous), string(next), ttl.Milliseconds()).Int64()
	return result == 1, err
}

var _ service.OpenAICPSProfileCache = (*gatewayCache)(nil)
