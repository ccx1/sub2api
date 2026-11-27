package service

import (
	"context"
	"errors"

	coderws "github.com/coder/websocket"
	"github.com/gin-gonic/gin"
)

func (s *OpenAIGatewayService) configureOpenAISmartProtocol(ctx context.Context, c *gin.Context, account *Account, body []byte, hooks *OpenAIWSIngressHooks, nativeWS, legacyBridge bool) (context.Context, *OpenAIWSIngressHooks, bool, error) {
	if s.cfg == nil || !s.cfg.Gateway.OpenAIWS.SmartProtocol.Enabled || !smartProtocolHTTPSupported(account) || s.openAIRecoveryUsesPlugin(account) {
		return ctx, hooks, false, nil
	}
	identity := smartProtocolKey(account, body, "ws").ConnectionID
	value, _ := c.Get(smartProtocolSessionKey)
	session, _ := value.(*openAISmartProtocolSession)
	if session != nil && session.Decision.Mode != "shadow" && (session.AccountID != account.ID || session.ConnectionID != identity) {
		return ctx, hooks, false, NewOpenAIWSClientCloseError(coderws.StatusPolicyViolation, "session authorization changed", nil)
	}
	if session == nil {
		decision := s.decideOpenAIWSUpstreamProtocol(account, body)
		if !nativeWS && !legacyBridge {
			decision.Protocol, decision.Candidate, decision.Reason = "ws", "ws", "ws_ingress_unavailable"
		}
		if legacyBridge {
			decision.Protocol, decision.Candidate, decision.Reason = "http", "http", "legacy_bridge"
		}
		session = &openAISmartProtocolSession{Decision: decision, AccountID: account.ID, ConnectionID: identity}
		c.Set(smartProtocolSessionKey, session)
	}
	strict := session.Decision.Mode != "shadow"
	http := strict && session.Decision.Protocol == "http"
	ctx = context.WithValue(ctx, smartProtocolContextKey{}, strict)
	ctx = context.WithValue(ctx, smartProtocolStatefulContextKey{}, http && account.IsOpenAIApiKey())
	return ctx, s.wrapSmartProtocolHooks(ctx, account, session, hooks), http, nil
}

func smartProtocolReturnError(ctx context.Context, err error) error {
	if err == nil || !smartProtocolStrict(ctx) {
		return err
	}
	if _, _, _, unsent := OpenAIWSUnsentTurnPayload(err); unsent {
		return err
	}
	var closeError *OpenAIWSClientCloseError
	if errors.As(err, &closeError) {
		return err
	}
	return NewOpenAIWSClientCloseError(coderws.StatusInternalError, "upstream session ended; request was not replayed", err)
}
