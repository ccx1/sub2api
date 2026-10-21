package repository

import (
	"context"
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func applyCPSCookieForExplicitEgress(req *http.Request, proxy string) *service.OpenAICPSCookieLease {
	return service.ApplyOpenAICPSCookieFromContext(req, proxy)
}

func completeCPSCookieForExplicitEgress(ctx context.Context, lease *service.OpenAICPSCookieLease, response *http.Response) {
	if lease == nil {
		return
	}
	if response == nil {
		lease.ReleaseOpenAICPSCookie()
		return
	}
	service.CompleteOpenAICPSCookieResponse(ctx, lease, response)
}
