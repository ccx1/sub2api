package repository

import (
	"context"
	"database/sql"
	"net/http"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/poolguard"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/redis/go-redis/v9"
)

func nativePoolGuardUpstream(upstream service.HTTPUpstream) *httpUpstreamService {
	switch up := upstream.(type) {
	case *httpUpstreamService:
		return up
	case *astraRoutingUpstream:
		return nativePoolGuardUpstream(up.delegate)
	default:
		return nil
	}
}

func ProvideHTTPUpstreamWithPoolGuard(cfg *config.Config, db *sql.DB, rdb *redis.Client, accounts service.AccountRepository) service.HTTPUpstream {
	upstream := NewHTTPUpstream(cfg)
	if up := nativePoolGuardUpstream(upstream); up != nil && db != nil && rdb != nil {
		database := ""
		if cfg != nil {
			database = cfg.Database.DBName
		}
		up.poolGuard = newAccountPoolErrorGuard(db, rdb, database, accounts)
	}
	return upstream
}

func RunPoolErrorGuards(ctx context.Context, upstream service.HTTPUpstream) {
	up := nativePoolGuardUpstream(upstream)
	if up == nil || up.poolGuard == nil {
		return
	}
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		up.poolGuard.evaluate(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func StartPoolErrorGuards(upstream service.HTTPUpstream) func() {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); RunPoolErrorGuards(ctx, upstream) }()
	return func() { cancel(); <-done }
}

type poolGuardTransport struct {
	base      http.RoundTripper
	guard     *accountPoolErrorGuard
	caller    context.Context
	accountID int64
}

func (s *httpUpstreamService) poolGuardClient(client *http.Client, req *http.Request, id int64) *http.Client {
	if s.poolGuard == nil || req == nil || req.Method != http.MethodPost || poolGuardProtocol(req) == "" {
		return client
	}
	copyClient := *client
	base := client.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	copyClient.Transport = &poolGuardTransport{base: base, guard: s.poolGuard, caller: req.Context(), accountID: id}
	return &copyClient
}

func (t *poolGuardTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	done := t.guard.begin(t.caller, t.accountID, req)
	resp, err := t.base.RoundTrip(req)
	observePoolGuard(req, resp, err, t.caller, done)
	return resp, err
}

func observePoolGuard(req *http.Request, resp *http.Response, err error, caller context.Context, done func(poolguard.Outcome)) {
	if done == nil {
		return
	}
	if err != nil {
		done(poolguard.Outcome{Known: caller.Err() == nil, Failed: true})
		return
	}
	if resp == nil || resp.Body == nil {
		done(poolguard.Outcome{Incomplete: true})
		return
	}
	if encoding := resp.Header.Get("Content-Encoding"); encoding != "" && encoding != "identity" {
		done(poolguard.Outcome{Incomplete: true})
		return
	}
	stream := strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "text/event-stream")
	resp.Body = poolguard.ObserveBody(resp.Body, caller, resp.StatusCode, stream, poolGuardProtocol(req), service.IsUpstreamContextRejection, done)
}

func poolGuardProtocol(req *http.Request) string {
	if req == nil || req.URL == nil {
		return ""
	}
	path := strings.TrimRight(req.URL.Path, "/")
	switch {
	case strings.HasSuffix(path, "/messages"):
		return "messages"
	case strings.HasSuffix(path, "/responses"):
		return "responses"
	case strings.HasSuffix(path, "/chat/completions"), strings.HasSuffix(path, "/completions"):
		return "chat"
	case strings.Contains(path, ":generateContent"), strings.Contains(path, ":streamGenerateContent"):
		return "gemini"
	default:
		return ""
	}
}
