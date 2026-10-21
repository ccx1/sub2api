package service

import (
	"context"
	"encoding/json"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

var openAICPSProcessID = uuid.NewString()

// 只保存路由、归属和续接类别，不缓存会话正文或凭据。
type openAICPSCachedContinuation struct {
	AccountID  int64     `json:"account_id"`
	Connection string    `json:"connection,omitempty"`
	Scope      string    `json:"scope"`
	Route      [32]byte  `json:"route"`
	Expires    time.Time `json:"expires"`
	Process    string    `json:"process,omitempty"`
}

type openAICPSContinuationCache interface {
	SetOpenAICPSContinuation(context.Context, string, []byte, time.Duration) error
	GetOpenAICPSContinuation(context.Context, string) ([]byte, error)
}

func (s *OpenAIGatewayService) cacheOpenAICPSContinuation(ctx context.Context, key string, b openAICPSContinuation) {
	cache, ok := s.cache.(openAICPSContinuationCache)
	if !ok {
		return
	}
	value, err := json.Marshal(openAICPSCachedContinuation{b.accountID, b.connection, b.scope, b.route, b.expires, openAICPSProcessID})
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), openAIWSStateStoreRedisTimeout)
	defer cancel()
	_ = cache.SetOpenAICPSContinuation(ctx, key, value, time.Until(b.expires))
}

func (s *OpenAIGatewayService) loadOpenAICPSContinuation(c *gin.Context, key string) (openAICPSContinuation, bool) {
	cache, ok := s.cache.(openAICPSContinuationCache)
	if !ok {
		return openAICPSContinuation{}, false
	}
	ctx := context.Background()
	if c != nil && c.Request != nil {
		ctx = c.Request.Context()
	}
	ctx, cancel := context.WithTimeout(ctx, openAIWSStateStoreRedisTimeout)
	defer cancel()
	raw, err := cache.GetOpenAICPSContinuation(ctx, key)
	if err != nil || len(raw) > 4096 {
		return openAICPSContinuation{}, false
	}
	var value openAICPSCachedContinuation
	if json.Unmarshal(raw, &value) != nil || value.AccountID <= 0 || time.Now().After(value.Expires) {
		return openAICPSContinuation{}, false
	}
	switch value.Scope {
	case "persisted", "replay_required":
	case "connection_local":
		if value.Process != openAICPSProcessID {
			value.Scope = "replay_required"
		}
	default:
		return openAICPSContinuation{}, false
	}
	return openAICPSContinuation{accountID: value.AccountID, connection: value.Connection, scope: value.Scope, route: value.Route, expires: value.Expires}, true
}
