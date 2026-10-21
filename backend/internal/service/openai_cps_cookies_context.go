package service

import (
	"context"
	"net/http"
	"net/url"
)

type openAICPSCookieContextKey struct{}

type openAICPSCookieBinding struct {
	account  *Account
	borrowed bool
	repo     openAICPSCookieRepository
}

// WithOpenAICPSCookieContext carries request ownership to the final egress
// transport. The context marker belongs only on active CPS requests.
func WithOpenAICPSCookieContext(ctx context.Context, account *Account, borrowed bool) context.Context {
	if account == nil || !account.IsOpenAICPSModeEnabled() {
		return ctx
	}
	return context.WithValue(ctx, openAICPSCookieContextKey{}, openAICPSCookieBinding{account: account, borrowed: borrowed})
}

// WithOpenAICPSCookieBorrowed marks a late Astra/ticket pin so a downstream
// region transport preserves the pinned Cookie and source egress binding.
func WithOpenAICPSCookieBorrowed(ctx context.Context) context.Context {
	binding, ok := ctx.Value(openAICPSCookieContextKey{}).(openAICPSCookieBinding)
	if !ok {
		return ctx
	}
	binding.borrowed = true
	return context.WithValue(ctx, openAICPSCookieContextKey{}, binding)
}

// WithOpenAICPSCookieRepository supplies the account repository to final
// transport persistence. It is optional; nil means the caller persists later.
func WithOpenAICPSCookieRepository(ctx context.Context, repo interface {
	UpdateExtra(context.Context, int64, map[string]any) error
}) context.Context {
	binding, ok := ctx.Value(openAICPSCookieContextKey{}).(openAICPSCookieBinding)
	if !ok {
		return ctx
	}
	binding.repo = repo
	return context.WithValue(ctx, openAICPSCookieContextKey{}, binding)
}

// ApplyOpenAICPSCookieFromContext is useful after a region transport resolves
// its final proxy. Empty egress means the resolved direct route.
func ApplyOpenAICPSCookieFromContext(request *http.Request, egress string) *OpenAICPSCookieLease {
	if request == nil {
		return nil
	}
	binding, ok := request.Context().Value(openAICPSCookieContextKey{}).(openAICPSCookieBinding)
	if !ok {
		return nil
	}
	// Astra can pin a source routing cookie after the initial builder. The
	// final transport must preserve that late pin even without a new marker.
	for _, cookie := range request.Cookies() {
		if cookie.Name == "__oailb" {
			return nil
		}
	}
	lease := ApplyOpenAICPSCookie(binding.account, request, egress, binding.borrowed)
	if lease != nil {
		lease.repo = binding.repo
	}
	return lease
}

// ApplyOpenAICPSCookieHeadersFromContext shares the final-egress context contract
// with native WebSocket handshakes.
func ApplyOpenAICPSCookieHeadersFromContext(ctx context.Context, headers http.Header, target *url.URL, egress string) *OpenAICPSCookieLease {
	return ApplyOpenAICPSCookieFromContext((&http.Request{Header: headers, URL: target}).WithContext(ctx), egress)
}
