package repository

import (
	"context"
	"crypto/md5"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/poolguard"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

const poolGuardEligibleSQL = `deleted_at IS NULL AND status='active' AND schedulable AND type='apikey' AND parent_account_id IS NULL AND LOWER(BTRIM(COALESCE(extra->>'execution_mode','local'))) <> 'vm2api' AND credentials->'pool_mode'='true'::jsonb`
const poolGuardIdentitySQL = `md5(credentials::text || ':' || COALESCE(proxy_id::text,'') || ':' || platform)`

type poolGuardAccount struct {
	policy                        poolguard.Policy
	raw, state, identity, version string
	apiKeyHash, origin            string
}

type accountPoolErrorGuard struct {
	db       *sql.DB
	store    *poolguard.Store
	accounts service.AccountRepository
	mu       sync.Mutex
	gaps     map[int64]bool
	cache    map[int64]poolGuardCacheEntry
	slots    chan struct{}
	cursor   int64
}

type poolGuardCacheEntry struct {
	account poolGuardAccount
	expires time.Time
}

func newAccountPoolErrorGuard(db *sql.DB, rdb *redis.Client, database string, accounts service.AccountRepository) *accountPoolErrorGuard {
	return &accountPoolErrorGuard{db: db, store: poolguard.NewStore(rdb, database), accounts: accounts, gaps: map[int64]bool{}, cache: map[int64]poolGuardCacheEntry{}, slots: make(chan struct{}, 32)}
}

func (g *accountPoolErrorGuard) loadForRequest(ctx context.Context, id int64) (poolGuardAccount, error) {
	g.mu.Lock()
	entry, ok := g.cache[id]
	g.mu.Unlock()
	if ok && time.Now().Before(entry.expires) {
		return entry.account, nil
	}
	a, err := g.load(ctx, id)
	if err != nil {
		return a, err
	}
	ttl := 10 * time.Second
	if a.policy.Enabled {
		ttl = time.Second
	}
	g.mu.Lock()
	if len(g.cache) >= 4096 {
		g.cache = map[int64]poolGuardCacheEntry{}
	}
	g.cache[id] = poolGuardCacheEntry{a, time.Now().Add(ttl)}
	g.mu.Unlock()
	return a, nil
}

func (g *accountPoolErrorGuard) load(ctx context.Context, id int64) (poolGuardAccount, error) {
	var a poolGuardAccount
	var raw, state []byte
	err := g.db.QueryRowContext(ctx, `SELECT COALESCE(credentials->'pool_error_guard','{}'), COALESCE(extra->'pool_error_guard_state','{}'), `+poolGuardIdentitySQL+`, md5(COALESCE(credentials->>'api_key','')), COALESCE(credentials->>'base_url','') FROM accounts WHERE id=$1 AND `+poolGuardEligibleSQL, id).Scan(&raw, &state, &a.identity, &a.apiKeyHash, &a.origin)
	if err == sql.ErrNoRows {
		return a, nil
	}
	if err != nil {
		return a, err
	}
	var value any
	if err = json.Unmarshal(raw, &value); err != nil {
		return a, err
	}
	if a.policy, err = poolguard.Parse(value); err != nil {
		return a, err
	}
	a.raw, a.state = string(raw), string(state)
	a.version = a.policy.Fingerprint(a.state + ":" + a.identity)
	return a, nil
}

func (g *accountPoolErrorGuard) begin(ctx context.Context, id int64, requests ...*http.Request) func(poolguard.Outcome) {
	if g == nil || g.db == nil || id <= 0 {
		return nil
	}
	select {
	case g.slots <- struct{}{}:
	default:
		g.gap(id)
		return nil
	}
	loadCtx, cancel := context.WithTimeout(ctx, 150*time.Millisecond)
	a, err := g.loadForRequest(loadCtx, id)
	cancel()
	<-g.slots
	if err != nil {
		g.gap(id)
		return nil
	}
	if !a.policy.Enabled {
		return nil
	}
	if len(requests) > 0 && !a.matchesRequest(requests[0]) {
		g.gap(id)
		return nil
	}
	event := uuid.NewString()
	var once sync.Once
	return func(out poolguard.Outcome) { once.Do(func() { g.record(id, a, event, out) }) }
}

func (a poolGuardAccount) matchesRequest(req *http.Request) bool {
	if req == nil || req.URL == nil {
		return false
	}
	key := strings.TrimSpace(strings.TrimPrefix(req.Header.Get("Authorization"), "Bearer "))
	for _, header := range []string{"X-Api-Key", "X-Goog-Api-Key"} {
		if key == "" {
			key = req.Header.Get(header)
		}
	}
	if key == "" {
		key = req.URL.Query().Get("key")
	}
	if key == "" {
		return false
	}
	digest := md5.Sum([]byte(key))
	if hex.EncodeToString(digest[:]) != a.apiKeyHash {
		return false
	}
	if a.origin == "" {
		return true
	}
	origin, err := url.Parse(a.origin)
	return err == nil && strings.EqualFold(origin.Scheme, req.URL.Scheme) && strings.EqualFold(origin.Host, req.URL.Host)
}

func (g *accountPoolErrorGuard) record(id int64, a poolGuardAccount, event string, out poolguard.Outcome) {
	if !out.Known {
		if out.Incomplete {
			g.gap(id)
		}
		return
	}
	select {
	case g.slots <- struct{}{}:
	default:
		g.gap(id)
		return
	}
	defer func() { <-g.slots }()
	ctx, stop := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer stop()
	g.mu.Lock()
	gap := g.gaps[id]
	delete(g.gaps, id)
	g.mu.Unlock()
	if err := g.store.Record(ctx, id, a.version, event, out.Failed, gap, a.policy.WindowMinutes); err != nil {
		g.gap(id)
		return
	}
	e, err := g.store.Snapshot(ctx, id, a.version, a.policy.WindowMinutes)
	if err != nil {
		g.gap(id)
		return
	}
	if a.policy.Breached(e) {
		if err = g.pause(ctx, id, a, e); err != nil {
			slog.Warn("pool error-rate pause failed", "account_id", id)
		}
	}
}

func (g *accountPoolErrorGuard) gap(id int64) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.gaps) < 4096 {
		g.gaps[id] = true
	}
}

func (g *accountPoolErrorGuard) pause(ctx context.Context, id int64, a poolGuardAccount, e poolguard.Evidence) error {
	if !a.policy.Breached(e) {
		return nil
	}
	state, _ := json.Marshal(map[string]any{"generation": uuid.NewString(), "triggered_at": time.Now().UTC(), "policy": a.policy, "evidence": e})
	message := fmt.Sprintf("Pool error-rate threshold reached: %.2f%% (%d/%d), %d minutes; clear error to observe a new window", 100*float64(e.Failures)/float64(e.Total), e.Failures, e.Total, a.policy.WindowMinutes)
	tx, err := g.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `UPDATE accounts SET status='error',error_message=$2,extra=jsonb_set(COALESCE(extra,'{}'),'{pool_error_guard_state}',$3::jsonb),updated_at=NOW() WHERE id=$1 AND `+poolGuardEligibleSQL+` AND credentials->'pool_error_guard'=$4::jsonb AND COALESCE(extra->'pool_error_guard_state','{}')=$5::jsonb AND `+poolGuardIdentitySQL+`=$6`, id, message, string(state), a.raw, a.state, a.identity)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil || n == 0 {
		return err
	}
	if err = enqueueSchedulerOutbox(ctx, tx, service.SchedulerOutboxEventAccountChanged, &id, nil, nil); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	g.mu.Lock()
	delete(g.cache, id)
	g.mu.Unlock()
	if r, ok := g.accounts.(*accountRepository); ok {
		r.syncSchedulerAccountSnapshotDetached(ctx, id)
	}
	slog.Warn("pool error-rate account paused", "account_id", id, "samples", e.Total, "failures", e.Failures)
	return nil
}

func (g *accountPoolErrorGuard) evaluate(parent context.Context) {
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	rows, err := g.db.QueryContext(ctx, `SELECT id FROM accounts WHERE id>$1 AND `+poolGuardEligibleSQL+` AND credentials->'pool_error_guard'->'enabled'='true'::jsonb ORDER BY id LIMIT 200`, g.cursor)
	if err != nil {
		return
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			break
		}
		ids = append(ids, id)
	}
	if err == nil {
		err = rows.Err()
	}
	_ = rows.Close()
	if err != nil {
		return
	}
	for _, id := range ids {
		if ctx.Err() != nil {
			return
		}
		g.cursor = id
		a, loadErr := g.load(ctx, id)
		if loadErr != nil || !a.policy.Enabled {
			continue
		}
		g.mu.Lock()
		gap := g.gaps[id]
		delete(g.gaps, id)
		g.mu.Unlock()
		if gap {
			if err := g.store.Record(ctx, id, a.version, "", false, true, a.policy.WindowMinutes); err != nil {
				g.gap(id)
				continue
			}
		}
		e, snapshotErr := g.store.Snapshot(ctx, id, a.version, a.policy.WindowMinutes)
		if snapshotErr == nil && a.policy.Breached(e) {
			_ = g.pause(ctx, id, a, e)
		}
	}
	if len(ids) < 200 {
		g.cursor = 0
	}
}
