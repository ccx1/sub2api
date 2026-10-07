package service

import (
	"context"
	"errors"
	"time"
)

var (
	ErrAstraProxyExhausted         = errors.New("astra_rotation_exhausted")
	ErrAstraProxyUnavailable       = errors.New("astra_rotation_proxy_unavailable")
	ErrAstraProxySourceUnsupported = errors.New("astra_rotation_source_not_random")
	ErrAstraProxyLeaseChanged      = errors.New("astra_rotation_node_unavailable")
)

type AstraSourceProxyRequest struct {
	SourceAccountID       int64
	ExcludeProxyIDs       []int64
	ExcludeExitIdentities []string
	ExcludeIdentities     []string
}

// 仅在进程内传递，代理凭据不得进入管理接口或日志。
type AstraSourceProxyLease struct {
	ID              string    `json:"-"`
	Identity        string    `json:"-"`
	ExitIdentity    string    `json:"-"`
	Name            string    `json:"-"`
	Country         string    `json:"-"`
	SourceAccountID int64     `json:"-"`
	Proxy           *Proxy    `json:"-"`
	PolicyIdentity  string    `json:"-"`
	ExpiresAt       time.Time `json:"-"`
}

func (lease AstraSourceProxyLease) URL() string {
	if lease.Proxy == nil {
		return ""
	}
	return lease.Proxy.URL()
}

type AstraSourceProxyResolver interface {
	SelectAstraSourceProxy(context.Context, AstraSourceProxyRequest) (*AstraSourceProxyLease, error)
	// borrowerAccountID=0 只检查；非零时同时为实际使用账号预留原池容量。
	ValidateAstraSourceProxy(context.Context, *AstraSourceProxyLease, int64) error
}

type AstraSourceProxyRuntime interface {
	SetAstraSourceProxyResolver(AstraSourceProxyResolver)
}

type AstraPinnedRoute struct {
	AccountID int64  `json:"-"`
	Cookie    string `json:"-"`
	ProxyURL  string `json:"-"`
}

type AstraPinnedRouteValidator interface {
	ValidateAstraGatewayPinnedRoute(context.Context, AstraPinnedRoute) error
}

type astraSourceProxyKey struct{}

func WithAstraSourceProxy(ctx context.Context, lease AstraSourceProxyLease) context.Context {
	return context.WithValue(ctx, astraSourceProxyKey{}, lease)
}

func AstraSourceProxyFromContext(ctx context.Context) (AstraSourceProxyLease, bool) {
	lease, ok := ctx.Value(astraSourceProxyKey{}).(AstraSourceProxyLease)
	return lease, ok
}
