package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	dbproxy "github.com/Wei-Shaw/sub2api/ent/proxy"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/lib/pq"
)

func loadOAuthInitialProxyPolicy(ctx context.Context, client *dbent.Client) (service.OAuthInitialProxyPolicy, error) {
	c := service.DefaultOAuthInitialProxyPolicy()
	rows, err := client.QueryContext(ctx, "SELECT value FROM settings WHERE key=$1", service.OAuthInitialProxyPolicySettingKey)
	if err != nil {
		return c, err
	}
	defer rows.Close()
	if rows.Next() {
		var raw string
		if err = rows.Scan(&raw); err != nil {
			return c, err
		}
		err = json.Unmarshal([]byte(raw), &c)
		if err == nil {
			err = c.Validate()
		}
	}
	if err == nil {
		err = rows.Err()
	}
	return c, err
}
func (r *accountRepository) oauthInitialProxyNeedsTransaction(ctx context.Context, a *service.Account) (bool, error) {
	if a == nil || a.Type != service.AccountTypeOAuth || a.IsShadow() {
		return false, nil
	}
	c, err := loadOAuthInitialProxyPolicy(ctx, r.client)
	return c.MatchesNew(a), err
}

// prepareOAuthInitialProxyCreate must run inside the account creation transaction.
func prepareOAuthInitialProxyCreate(ctx context.Context, client *dbent.Client, a *service.Account) error {
	if a == nil || a.Type != service.AccountTypeOAuth || a.IsShadow() {
		return nil
	}
	c, err := loadOAuthInitialProxyPolicy(ctx, client)
	if err != nil {
		return err
	}
	if !c.MatchesNew(a) {
		return nil
	}
	if !service.OAuthInitialProxyRoutingCompatible(a) {
		return errors.New("static proxy policy conflicts with random/managed/private account routing")
	}
	if a.ProxyID != nil {
		return errors.New("new OAuth account already has an explicit proxy; choose a matching policy scope instead of overwriting it")
	}
	if _, err = client.ExecContext(ctx, "SELECT pg_advisory_xact_lock(2026120908)"); err != nil {
		return err
	}
	if _, err = client.ExecContext(ctx, "SELECT id FROM proxies WHERE id=ANY($1::bigint[]) ORDER BY id FOR UPDATE", pq.Array(c.ProxyIDs)); err != nil {
		return err
	}
	proxies, err := client.Proxy.Query().Where(dbproxy.IDIn(c.ProxyIDs...), dbproxy.DeletedAtIsNil()).All(ctx)
	if err != nil {
		return err
	}
	var ids []int64
	var ips []string
	for _, p := range proxies {
		candidate := proxyEntityToService(p)
		if !service.IsInitialStaticProxy(candidate, time.Now()) {
			continue
		}
		ip, _ := netip.ParseAddr(strings.TrimSpace(candidate.Host))
		ids = append(ids, p.ID)
		ips = append(ips, ip.Unmap().String())
	}
	if len(ids) == 0 {
		return service.ErrOAuthInitialProxyPoolExhausted
	}
	rows, err := client.QueryContext(ctx, `WITH candidates AS (SELECT DISTINCT ON(ip) id,ip FROM unnest($1::bigint[],$2::inet[]) c(id,ip) ORDER BY ip,id),
 day AS MATERIALIZED (SELECT (clock_timestamp() AT TIME ZONE $3)::date today), chosen AS MATERIALIZED (
 SELECT c.id,c.ip,day.today FROM candidates c CROSS JOIN day LEFT JOIN oauth_initial_proxy_daily_usage u ON u.ip=c.ip AND u.usage_date=day.today
 WHERE COALESCE(u.usage_count,0)<$4 ORDER BY COALESCE(u.usage_count,0),c.id LIMIT 1), recorded AS (
 INSERT INTO oauth_initial_proxy_daily_usage(ip,usage_date,usage_count) SELECT ip,today,1 FROM chosen
 ON CONFLICT(ip,usage_date) DO UPDATE SET usage_count=oauth_initial_proxy_daily_usage.usage_count+1
 WHERE oauth_initial_proxy_daily_usage.usage_count<$4 RETURNING ip)
 SELECT chosen.id FROM chosen JOIN recorded USING(ip)`, pq.Array(ids), pq.Array(ips), c.Timezone, c.DailyLimit)
	if err != nil {
		return err
	}
	defer rows.Close()
	if !rows.Next() {
		return service.ErrOAuthInitialProxyPoolExhausted
	}
	var id int64
	if err = rows.Scan(&id); err != nil {
		return err
	}
	if err = rows.Err(); err != nil {
		return err
	}
	a.ProxyID = &id
	if a.Extra == nil {
		a.Extra = map[string]any{}
	}
	a.Extra[service.OAuthInitialProxyRequiredExtraKey] = true
	return nil
}

func (r *accountRepository) GetOAuthInitialProxyPolicy(ctx context.Context) (service.OAuthInitialProxyPolicy, []service.OAuthInitialProxyPoolEntry, error) {
	c, err := loadOAuthInitialProxyPolicy(ctx, r.client)
	if err != nil {
		return c, nil, err
	}
	pool := []service.OAuthInitialProxyPoolEntry{}
	proxies, err := r.client.Proxy.Query().Where(dbproxy.IDIn(c.ProxyIDs...), dbproxy.DeletedAtIsNil()).All(ctx)
	if err != nil {
		return c, nil, err
	}
	for _, p := range proxies {
		entry := service.OAuthInitialProxyPoolEntry{ID: p.ID, Host: p.Host, Eligible: service.IsInitialStaticProxy(proxyEntityToService(p), time.Now())}
		if !entry.Eligible {
			pool = append(pool, entry)
			continue
		}
		rows, err := r.sql.QueryContext(ctx, "SELECT usage_count FROM oauth_initial_proxy_daily_usage WHERE ip=$1::inet AND usage_date=(clock_timestamp() AT TIME ZONE $2)::date", p.Host, c.Timezone)
		if err != nil {
			return c, nil, err
		}
		if rows.Next() {
			err = rows.Scan(&entry.UsedToday)
		}
		rows.Close()
		if err != nil {
			return c, nil, err
		}
		pool = append(pool, entry)
	}
	return c, pool, nil
}

func (r *accountRepository) SaveOAuthInitialProxyPolicy(ctx context.Context, c service.OAuthInitialProxyPolicy) (service.OAuthInitialProxyPolicy, error) {
	if err := c.Validate(); err != nil {
		return c, err
	}
	proxies, err := r.client.Proxy.Query().Where(dbproxy.IDIn(c.ProxyIDs...), dbproxy.DeletedAtIsNil()).All(ctx)
	if err != nil {
		return c, err
	}
	if len(proxies) != len(c.ProxyIDs) {
		return c, errors.New("one or more selected proxies are unavailable")
	}
	for _, p := range proxies {
		if !service.IsInitialStaticProxy(proxyEntityToService(p), time.Now()) {
			return c, service.ErrOAuthInitialProxyUnavailable
		}
	}
	accounts, err := r.GetByIDs(ctx, c.AccountIDs)
	if err != nil {
		return c, err
	}
	if len(accounts) != len(c.AccountIDs) {
		return c, service.ErrAccountNotFound
	}
	for _, a := range accounts {
		if a.Type != service.AccountTypeOAuth || !slices.Contains(c.Platforms, a.Platform) || !service.OAuthInitialProxyRoutingCompatible(a) || a.IsShadow() || a.ProxyID == nil || !slices.Contains(c.ProxyIDs, *a.ProxyID) {
			return c, errors.New("selected OAuth accounts must already use an eligible pool proxy and cannot use random/managed/private routing")
		}
	}
	db, ok := r.sql.(*sql.DB)
	if !ok {
		return c, errors.New("static proxy policy requires database transaction")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return c, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "INSERT INTO settings(key,value) VALUES($1,'{}') ON CONFLICT(key) DO NOTHING", service.OAuthInitialProxyPolicySettingKey); err != nil {
		return c, err
	}
	var old string
	if err = tx.QueryRowContext(ctx, "SELECT value FROM settings WHERE key=$1 FOR UPDATE", service.OAuthInitialProxyPolicySettingKey).Scan(&old); err != nil {
		return c, err
	}
	var previous service.OAuthInitialProxyPolicy
	if err = json.Unmarshal([]byte(old), &previous); err != nil {
		return c, err
	}
	if previous.Revision != c.Revision {
		return c, errors.New("static proxy policy changed; reload before saving")
	}
	c.Revision = uuid.NewString()
	raw, err := json.Marshal(c)
	if err != nil {
		return c, err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE settings SET value=$2 WHERE key=$1", service.OAuthInitialProxyPolicySettingKey, string(raw)); err != nil {
		return c, err
	}
	if c.Enabled {
		for _, a := range accounts {
			result, err := tx.ExecContext(ctx, `UPDATE accounts SET extra=jsonb_set(COALESCE(extra,'{}'::jsonb),'{oauth_initial_proxy_required}','true'::jsonb),updated_at=clock_timestamp() WHERE id=$1 AND updated_at=$2 AND proxy_id=$3`, a.ID, a.UpdatedAt, *a.ProxyID)
			if err != nil {
				return c, err
			}
			n, err := result.RowsAffected()
			if err != nil || n != 1 {
				return c, errors.New("selected account changed; reload before saving")
			}
			if err = enqueueSchedulerOutbox(ctx, tx, service.SchedulerOutboxEventAccountChanged, &a.ID, nil, nil); err != nil {
				return c, err
			}
		}
	}
	if err = tx.Commit(); err != nil {
		return c, err
	}
	for _, a := range accounts {
		r.syncSchedulerAccountSnapshotDetached(ctx, a.ID)
	}
	return c, nil
}

func (r *accountRepository) ResolveOAuthMaintenanceProxy(ctx context.Context, a *service.Account) (string, bool, error) {
	if a == nil || a.ID <= 0 {
		return "", false, nil
	}
	latest, err := r.GetByID(ctx, a.ID)
	if err != nil {
		return "", a.RequireInitialProxy(), err
	}
	if !latest.RequireInitialProxy() {
		return "", false, nil
	}
	if err = latest.ValidateInitialProxy(); err != nil {
		return "", true, err
	}
	return latest.Proxy.URL(), true, nil
}
