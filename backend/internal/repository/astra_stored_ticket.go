package repository

import (
	"net/http"
	"slices"

	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

func (s *astraRoutingUpstream) doStoredAstraTicket(req *http.Request, proxy string, accountID int64, concurrency int, profile *tlsfingerprint.Profile) (*http.Response, error) {
	settings := s.cfg.AstraRouting(req.Context())
	if !slices.Contains(settings.CookiePool.TargetAccountIDs, accountID) || !codexGatewayPinAstra(req) {
		return s.delegate.DoWithTLS(req, proxy, accountID, concurrency, profile)
	}
	borrowed := req.Clone(req.Context())
	effectiveProxy, release, err := s.tickets.ApplyStoredAstraTarget(req.Context(), borrowed.Header, accountID, "sse")
	if err != nil {
		release()
		if req.Context().Err() != nil {
			return nil, req.Context().Err()
		}
		if s.cfg.Gateway.OpenAICodexTicket.FailClosed || service.AstraBorrowingRequiredFromContext(req.Context()) {
			return nil, err
		}
		return s.delegate.DoWithTLS(req, proxy, accountID, concurrency, profile)
	}
	borrowed = astraFreshRequest(borrowed.Clone(service.WithHTTPUpstreamRedirectsDisabled(borrowed.Context())))
	response, err := s.delegate.DoWithTLS(borrowed, effectiveProxy, accountID, concurrency, profile)
	if response != nil {
		response.Request = borrowed
	}
	return attachAstraLease(response, err, release)
}
