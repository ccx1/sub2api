package service

import (
	"context"
	"strings"
)

// 预热可能在后台 context 中运行，仍以创建握手时的借票约束复核，失败不清理主会话。
func (s *OpenAIGatewayService) validateAstraWSHandshakeRoute(ctx context.Context, accountID int64, anchor *codexWSAnchorTurn, required bool) error {
	if !required || anchor == nil || anchor.cookie == "" {
		return nil
	}
	validator, ok := s.httpUpstream.(AstraPinnedRouteValidator)
	if !ok {
		return ErrAstraProxyUnavailable
	}
	return validator.ValidateAstraGatewayPinnedRoute(WithAstraBorrowingRequired(ctx), AstraPinnedRoute{AccountID: accountID, Cookie: anchor.cookie, ProxyURL: anchor.proxyURL})
}

func (s *OpenAIGatewayService) validateAstraPinnedWSRoute(ctx context.Context, accountID int64, anchor *codexWSAnchorTurn) error {
	if anchor == nil || anchor.connID == "" || anchor.cookie == "" || !s.cfg.AstraRouting(ctx).CookiePool.RotateNodes {
		return nil
	}
	validator, ok := s.httpUpstream.(AstraPinnedRouteValidator)
	err := ErrAstraProxyUnavailable
	if ok {
		err = validator.ValidateAstraGatewayPinnedRoute(ctx, AstraPinnedRoute{AccountID: accountID, Cookie: anchor.cookie, ProxyURL: anchor.proxyURL})
	}
	if err != nil {
		// 旧 response 必须沿原连接续接，失效后只能终止，不能重新选出口。
		store := &s.codexWSAnchors
		store.mu.Lock()
		for key, entry := range store.entries {
			if key.account == accountID && entry.connID == anchor.connID {
				delete(store.entries, key)
			}
		}
		store.mu.Unlock()
		s.getOpenAIWSConnPool().evictConn(accountID, anchor.connID)
	}
	return err
}

func (s *OpenAIGatewayService) applyAstraWSBorrowedEgress(ctx context.Context, anchor *codexWSAnchorTurn, request *openAIWSAcquireRequest) {
	if anchor == nil || anchor.cookie == "" || request == nil {
		return
	}
	pool := s.cfg.AstraRouting(ctx).CookiePool
	if !pool.Enabled || !pool.RotateNodes || !pool.IPAffinity {
		return
	}
	request.ProxyURL = anchor.proxyURL
	request.ExplicitDirectEgress = strings.TrimSpace(anchor.proxyURL) == ""
}
