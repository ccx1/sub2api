package service

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

type openAICPSContinuation struct {
	accountID         int64
	connection, scope string
	route             [32]byte
	expires           time.Time
}

func openAICPSContinuationKey(c *gin.Context, id string) string {
	var userID int64
	if c != nil {
		if raw, ok := c.Get(openAIHTTPResponseOwnerContextKey); ok {
			if owner, ok := raw.(openAIHTTPResponseOwner); ok {
				userID = owner.userID
			}
		}
	}
	return strconv.FormatInt(getOpenAIGroupIDFromContext(c), 10) + "/" + strconv.FormatInt(userID, 10) + "/" + id
}

func (s *OpenAIGatewayService) bindOpenAICPSContinuation(ctx context.Context, c *gin.Context, a *Account, body []byte, id, connection string) {
	if id == "" {
		return
	}
	scope := "replay_required"
	if gjson.GetBytes(body, "store").Bool() {
		scope = "persisted"
	} else if connection != "" {
		scope = "connection_local"
	}
	r := s.cpsRuntime()
	r.mu.Lock()
	for key, value := range r.continuations {
		if time.Now().After(value.expires) {
			delete(r.continuations, key)
		}
	}
	if len(r.continuations) >= 8192 {
		for key := range r.continuations {
			delete(r.continuations, key)
			break
		}
	}
	binding := openAICPSContinuation{accountID: a.ID, connection: connection, route: openAITurnRouteFingerprint(a), scope: scope, expires: time.Now().Add(8 * time.Hour)}
	r.continuations[openAICPSContinuationKey(c, id)] = binding
	r.mu.Unlock()
	s.cacheOpenAICPSContinuation(ctx, openAICPSContinuationKey(c, id), binding)
	s.bindHTTPResponseAccount(ctx, c, a, id)
	if connection != "" {
		s.getOpenAIWSStateStore().BindResponseConn(id, connection, s.openAIWSResponseStickyTTL())
	}
}

func (s *OpenAIGatewayService) openAICPSContinuationFor(c *gin.Context, a *Account, body []byte) (openAICPSContinuation, error) {
	id := gjson.GetBytes(body, "previous_response_id").String()
	if id == "" {
		return openAICPSContinuation{}, nil
	}
	r := s.cpsRuntime()
	r.mu.Lock()
	binding, ok := r.continuations[openAICPSContinuationKey(c, id)]
	r.mu.Unlock()
	if !ok {
		binding, ok = s.loadOpenAICPSContinuation(c, openAICPSContinuationKey(c, id))
	}
	if !ok || time.Now().After(binding.expires) {
		return binding, fmt.Errorf("CPS continuation is unavailable; resend complete context without previous_response_id")
	}
	if binding.accountID != a.ID || binding.route != openAITurnRouteFingerprint(a) {
		return binding, fmt.Errorf("CPS continuation account or route changed; resend complete context")
	}
	if binding.scope == "replay_required" {
		return binding, fmt.Errorf("CPS response was not persisted; resend complete context without previous_response_id")
	}
	return binding, nil
}

func (s *OpenAIGatewayService) expireOpenAICPSConnection(connection string) {
	r := s.cpsRuntime()
	r.mu.Lock()
	defer r.mu.Unlock()
	for key, b := range r.continuations {
		if b.connection == connection && b.scope == "connection_local" {
			b.scope = "replay_required"
			r.continuations[key] = b
		}
	}
}
