package service

import "context"

// HTTPUpstreamProfile marks HTTP upstream requests that need provider-specific
// transport policy.
type HTTPUpstreamProfile string

type regionalEgressBypassContextKey struct{}
type astraManagedTicketContextKey struct{}
type astraTicketBorrowingDisabledKey struct{}

// WithAstraTicketBorrowingDisabled 保留账号出口，禁止传输层再替换为借票出口。
func WithAstraTicketBorrowingDisabled(ctx context.Context) context.Context {
	return context.WithValue(ctx, astraTicketBorrowingDisabledKey{}, true)
}

func AstraTicketBorrowingDisabled(ctx context.Context) bool {
	return ctx != nil && ctx.Value(astraTicketBorrowingDisabledKey{}) == true
}

// WithRegionalEgressBypass preserves an account's explicit direct-egress
// decision when the shared transport also has operator-managed regional rules.
func WithRegionalEgressBypass(ctx context.Context) context.Context {
	return context.WithValue(ctx, regionalEgressBypassContextKey{}, true)
}

func RegionalEgressBypassFromContext(ctx context.Context) bool {
	bypass, _ := ctx.Value(regionalEgressBypassContextKey{}).(bool)
	return bypass
}

func WithAstraManagedTicket(ctx context.Context) context.Context {
	return context.WithValue(ctx, astraManagedTicketContextKey{}, true)
}

func AstraManagedTicketFromContext(ctx context.Context) bool {
	value, _ := ctx.Value(astraManagedTicketContextKey{}).(bool)
	return value
}

const (
	HTTPUpstreamProfileDefault       HTTPUpstreamProfile = ""
	HTTPUpstreamProfileOpenAI        HTTPUpstreamProfile = "openai"
	HTTPUpstreamProfileOpenAIHarvest HTTPUpstreamProfile = "openai_harvest"
	HTTPUpstreamProfileExcelBPS      HTTPUpstreamProfile = "excel_bps"
	HTTPUpstreamProfileGrok          HTTPUpstreamProfile = "grok"
	HTTPUpstreamProfileLongStream    HTTPUpstreamProfile = "long_stream"
)

type httpUpstreamProfileContextKey struct{}
type httpUpstreamDisableRedirectsContextKey struct{}
type httpUpstreamPreservePayloadContextKey struct{}

func WithHTTPUpstreamPayloadPreserved(ctx context.Context) context.Context {
	return context.WithValue(ctx, httpUpstreamPreservePayloadContextKey{}, true)
}

func HTTPUpstreamPayloadPreserved(ctx context.Context) bool {
	return ctx != nil && ctx.Value(httpUpstreamPreservePayloadContextKey{}) == true
}

type httpUpstreamPublicHostsOnlyContextKey struct{}

// WithHTTPUpstreamProfile injects an upstream transport profile into ctx.
func WithHTTPUpstreamProfile(ctx context.Context, profile HTTPUpstreamProfile) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if profile == HTTPUpstreamProfileDefault {
		return ctx
	}
	return context.WithValue(ctx, httpUpstreamProfileContextKey{}, profile)
}

// HTTPUpstreamProfileFromContext resolves the upstream transport profile from ctx.
func HTTPUpstreamProfileFromContext(ctx context.Context) HTTPUpstreamProfile {
	if ctx == nil {
		return HTTPUpstreamProfileDefault
	}
	profile, ok := ctx.Value(httpUpstreamProfileContextKey{}).(HTTPUpstreamProfile)
	if !ok {
		return HTTPUpstreamProfileDefault
	}
	switch profile {
	case HTTPUpstreamProfileOpenAI, HTTPUpstreamProfileOpenAIHarvest, HTTPUpstreamProfileExcelBPS, HTTPUpstreamProfileGrok, HTTPUpstreamProfileLongStream:
		return profile
	default:
		return HTTPUpstreamProfileDefault
	}
}

// WithHTTPUpstreamRedirectsDisabled prevents credential-bearing probes from
// following redirects through the shared upstream client.
func WithHTTPUpstreamRedirectsDisabled(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, httpUpstreamDisableRedirectsContextKey{}, true)
}

func HTTPUpstreamRedirectsDisabled(ctx context.Context) bool {
	return ctx != nil && ctx.Value(httpUpstreamDisableRedirectsContextKey{}) == true
}

// WithHTTPUpstreamPublicHostsOnly marks a request whose destination, and every
// redirect hop after it, must resolve to a public address. The shared upstream
// client enforces it regardless of the security.url_allowlist configuration;
// use it for fetches whose URL comes from an untrusted upstream response.
func WithHTTPUpstreamPublicHostsOnly(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, httpUpstreamPublicHostsOnlyContextKey{}, true)
}

func HTTPUpstreamPublicHostsOnly(ctx context.Context) bool {
	return ctx != nil && ctx.Value(httpUpstreamPublicHostsOnlyContextKey{}) == true
}
