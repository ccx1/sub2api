package service

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"strconv"
	"time"

	coderws "github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

const openAICPSWSMaxRetries = 5

// 线程身份同时用于原生 IDE WS 与 HTTP→WS，重连不会重置连续失败预算。
func openAICPSSessionKey(c *gin.Context, a *Account, headers http.Header, body []byte) string {
	identity := extractOpenAICPSContext(headers, body)
	anchor := firstOpenAICPSString(identity.AccountThreadID, identity.AccountSessionID, identity.ConversationID, identity.PromptCacheKey, identity.WindowID)
	if identity.SubagentKind == "thread_spawn" {
		anchor = identity.SubagentKind + "/" + firstOpenAICPSString(identity.AccountThreadID, identity.TurnID, anchor)
	}
	if anchor == "" {
		return ""
	}
	var userID int64
	if c != nil {
		if raw, ok := c.Get(openAIHTTPResponseOwnerContextKey); ok {
			if owner, ok := raw.(openAIHTTPResponseOwner); ok {
				userID = owner.userID
			}
		}
	}
	return fmt.Sprintf("cps/%d/%d/%d/%x/%x", getOpenAIGroupIDFromContext(c), userID, a.ID, openAITurnRouteFingerprint(a), sha256.Sum256([]byte(anchor)))
}

type openAICPSWSRecovery int

const (
	openAICPSWSStop openAICPSWSRecovery = iota
	openAICPSWSRetry
	openAICPSWSFallback
)

func openAICPSOpeningRecovery(ctx context.Context, err error) openAICPSWSRecovery {
	if err == nil || ctx.Err() != nil || IsOpenAITurnAdmissionError(err) || errors.Is(err, ErrOpenAICodexTicketUnavailable) || errors.Is(err, errOpenAIWSPoolChanged) {
		return openAICPSWSStop
	}
	if errors.Is(err, errOpenAICPSOriginUnavailable) || errors.Is(err, errOpenAIWSConnQueueFull) || errors.Is(err, errOpenAICPSFastOpeningMiss) || errors.Is(err, errOpenAICPSOpeningCapacity) {
		return openAICPSWSFallback
	}
	var dial *openAIWSDialError
	if !errors.As(err, &dial) {
		return openAICPSWSStop
	}
	if dial.StatusCode == http.StatusUpgradeRequired {
		return openAICPSWSFallback
	}
	// 鉴权、额度、权限与参数拒绝不能当作 WS 故障改走 HTTP。
	if dial.StatusCode == 429 || dial.StatusCode == 401 || dial.StatusCode == 403 || dial.StatusCode == 402 {
		return openAICPSWSStop
	}
	if dial.StatusCode == 0 || dial.StatusCode >= 500 || dial.StatusCode == 408 || dial.StatusCode == 409 || dial.StatusCode == 425 {
		return openAICPSWSRetry
	}
	return openAICPSWSStop
}

func (s *OpenAIGatewayService) waitOpenAICPSWSRetry(ctx context.Context, attempt int, started time.Time, err error) error {
	delay := time.Duration(200*(1<<min(attempt, 5))) * time.Millisecond
	delay = time.Duration(float64(delay) * (0.9 + rand.Float64()*0.2))
	var dial *openAIWSDialError
	if errors.As(err, &dial) {
		if seconds, parseErr := strconv.Atoi(dial.ResponseHeaders.Get("Retry-After")); parseErr == nil && seconds > 0 {
			delay = time.Duration(min(seconds, 60)) * time.Second
		} else if until, parseErr := http.ParseTime(dial.ResponseHeaders.Get("Retry-After")); parseErr == nil && time.Until(until) > 0 {
			delay = min(time.Until(until), time.Minute)
		}
	}
	if s.cfg != nil && s.cfg.Gateway.OpenAIWS.RetryTotalBudgetMS > 0 && time.Since(started)+delay > time.Duration(s.cfg.Gateway.OpenAIWS.RetryTotalBudgetMS)*time.Millisecond {
		return errOpenAICPSWSRetryBudget
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

var errOpenAICPSWSRetryBudget = errors.New("CPS websocket opening retry budget exhausted")

func openAICPSPostSendTransportFailure(ctx context.Context, err error) bool {
	return err != nil && ctx.Err() == nil && coderws.CloseStatus(err) != coderws.StatusMessageTooBig
}

func openAICPSSuccessfulTerminal(payload []byte) bool {
	event := gjson.GetBytes(payload, "type").String()
	return (event == "response.completed" || event == "response.done") && gjson.GetBytes(payload, "response.status").String() != "failed" && gjson.GetBytes(payload, "status").String() != "failed"
}

func (s *OpenAIGatewayService) acquireOpenAICPSLeaseWithRecovery(ctx context.Context, pool *openAIWSConnPool, req openAIWSAcquireRequest, session string, required, fast bool) (*openAIWSConnLease, bool, error) {
	started := time.Now()
	for attempt := 0; ; attempt++ {
		lease, missed, err := s.acquireOpenAICPSLease(ctx, pool, req, !pool.hasOpenAICPSHotConnection(req), fast)
		if err == nil {
			return lease, missed, nil
		}
		action := openAICPSOpeningRecovery(ctx, err)
		if action == openAICPSWSStop {
			return nil, false, err
		}
		if action == openAICPSWSFallback {
			if required {
				return nil, false, err
			}
			if !errors.Is(err, errOpenAICPSOriginUnavailable) && !errors.Is(err, errOpenAIWSConnQueueFull) {
				s.cpsRuntime().pinSessionHTTP(session)
			}
			return nil, true, nil
		}
		exhausted := s.cpsRuntime().recordSessionWSFailure(session)
		if exhausted || attempt >= openAICPSWSMaxRetries {
			return s.openAICPSLeaseFallback(session, required, err)
		}
		if waitErr := s.waitOpenAICPSWSRetry(ctx, attempt, started, err); waitErr != nil {
			if errors.Is(waitErr, errOpenAICPSWSRetryBudget) {
				return s.openAICPSLeaseFallback(session, required, err)
			}
			return nil, false, waitErr
		}
	}
}

func (s *OpenAIGatewayService) openAICPSLeaseFallback(session string, required bool, err error) (*openAIWSConnLease, bool, error) {
	if required {
		return nil, false, err
	}
	s.cpsRuntime().pinSessionHTTP(session)
	return nil, true, nil
}
