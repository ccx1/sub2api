package service

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"sort"
	"time"
)

func decodeOpenAICPSCookieState(account *Account, identity string, now time.Time) openAICPSCookieState {
	state := openAICPSCookieState{Version: 1, AccountID: account.ID, Identity: identity}
	encoded, err := json.Marshal(account.Extra[OpenAICPSCookieStateExtraKey])
	if err != nil || len(encoded) > openAICPSCookieStateLimit {
		return state
	}
	var stored openAICPSCookieState
	if json.Unmarshal(encoded, &stored) != nil || stored.Version != 1 || stored.AccountID != account.ID || stored.Identity != identity || len(stored.Scopes) > openAICPSCookieScopesLimit {
		return state
	}
	for _, scope := range stored.Scopes {
		if len(scope.Egress) != 64 || len(scope.Cookies) > openAICPSCookieCountLimit {
			continue
		}
		scope.Cookies = openAICPSCookieFilter(scope.Cookies, now)
		state.Scopes = append(state.Scopes, scope)
	}
	return state
}

func openAICPSCookieFilter(cookies []openAICPSCookie, now time.Time) []openAICPSCookie {
	filtered := make([]openAICPSCookie, 0, min(len(cookies), openAICPSCookieCountLimit))
	seen, size := make(map[string]bool), 0
	for _, cookie := range cookies {
		key := openAICPSCookieKey(cookie)
		if !openAICPSCookieValid(cookie, now) || seen[key] || len(filtered) >= openAICPSCookieCountLimit {
			continue
		}
		size += len(cookie.Value) + len(cookie.Name) + len(cookie.Domain) + len(cookie.Path)
		if size > openAICPSCookieBytesLimit {
			break
		}
		filtered = append(filtered, cookie)
		seen[key] = true
	}
	return filtered
}

// Observe 只能用于正常 OAuth 响应，apply 的 borrowed 分支不会产生 lease。
func (l *openAICPSCookieLease) observe(headers http.Header) (bool, int) {
	if l == nil || headers == nil {
		return false, 0
	}
	values := headers.Values("Set-Cookie")
	if len(values) > openAICPSCookieCountLimit {
		return false, len(values)
	}
	size := 0
	for _, value := range values {
		size += len(value)
		if len(value) > openAICPSCookieHeaderLimit || size > openAICPSCookieBytesLimit {
			return false, len(values)
		}
	}
	l.account.mu.Lock()
	defer l.account.mu.Unlock()
	if l.account.state.Identity != l.identity || l.account.generation != l.generation {
		return false, len(values)
	}
	scope := l.account.scope(l.egress, time.Now())
	if scope == nil || scope.recovery.epoch != l.epoch {
		return false, len(values)
	}
	changed, rejected := updateOpenAICPSCookies(scope, l.origin, values, time.Now())
	l.account.dirty = l.account.dirty || changed
	return changed, rejected
}

// ObserveOpenAICPSCookieResponse captures a non-borrowed HTTP response.
func (l *OpenAICPSCookieLease) ObserveOpenAICPSCookieResponse(response *http.Response) (bool, int) {
	if response == nil {
		return false, 0
	}
	return l.observe(response.Header)
}

// ObserveOpenAICPSCookieHeaders captures native WS response headers.
func (l *OpenAICPSCookieLease) ObserveOpenAICPSCookieHeaders(headers http.Header) (bool, int) {
	return l.observe(headers)
}

func updateOpenAICPSCookies(scope *openAICPSCookieScope, origin *url.URL, values []string, now time.Time) (bool, int) {
	before, _ := json.Marshal(scope.Cookies)
	items := make(map[string]openAICPSCookie, len(scope.Cookies))
	for _, cookie := range openAICPSCookieFilter(scope.Cookies, now) {
		items[openAICPSCookieKey(cookie)] = cookie
	}
	rejected := 0
	for _, value := range values {
		cookie, valid, remove := openAICPSCookieParse(origin, value, now)
		if !valid {
			rejected++
			continue
		}
		key := openAICPSCookieKey(cookie)
		if remove {
			delete(items, key)
		} else if _, exists := items[key]; exists || len(items) < openAICPSCookieCountLimit {
			items[key] = cookie
		} else {
			rejected++
		}
	}
	keys := make([]string, 0, len(items))
	for key := range items {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	result := make([]openAICPSCookie, 0, len(keys))
	for _, key := range keys {
		result = append(result, items[key])
	}
	scope.Cookies = openAICPSCookieFilter(result, now)
	after, _ := json.Marshal(scope.Cookies)
	return !bytes.Equal(before, after), rejected
}

// Persist 串行写单个 Extra 键，失败保持 dirty，下次响应可重试。
func (l *openAICPSCookieLease) persist(ctx context.Context, repo openAICPSCookieRepository) error {
	if l == nil || repo == nil {
		return nil
	}
	l.account.mu.Lock()
	defer func() {
		l.account.writeQueued = false
		l.account.mu.Unlock()
	}()
	if l.account.state.Identity != l.identity || l.account.generation != l.generation || !l.account.dirty {
		return nil
	}
	for index := range l.account.state.Scopes {
		l.account.state.Scopes[index].Cookies = openAICPSCookieFilter(l.account.state.Scopes[index].Cookies, time.Now())
	}
	encoded, err := json.Marshal(l.account.state)
	if err != nil {
		return err
	}
	var state map[string]any
	if err = json.Unmarshal(encoded, &state); err != nil {
		return err
	}
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	if reader, ok := repo.(interface {
		GetByID(context.Context, int64) (*Account, error)
	}); ok {
		current, readErr := reader.GetByID(writeCtx, l.account.state.AccountID)
		if readErr != nil {
			return readErr
		}
		if current == nil || !current.IsOpenAICPSModeEnabled() || openAICPSCookieIdentity(current, l.headers) != l.identity {
			return nil
		}
	}
	if err = repo.UpdateExtra(writeCtx, l.account.state.AccountID, map[string]any{OpenAICPSCookieStateExtraKey: state}); err == nil {
		l.account.dirty = false
	}
	return err
}

// PersistOpenAICPSCookies writes one bounded Extra patch. Failed writes remain
// dirty and can be retried by a later response.
func (l *OpenAICPSCookieLease) PersistOpenAICPSCookies(ctx context.Context, repo interface {
	UpdateExtra(context.Context, int64, map[string]any) error
}) error {
	if repo == nil && l != nil {
		repo = l.repo
	}
	return l.persist(ctx, repo)
}

func (l *openAICPSCookieLease) release() {
	if l == nil {
		return
	}
	l.once.Do(func() {
		l.account.mu.Lock()
		defer l.account.mu.Unlock()
		l.account.active--
		l.account.activeScopes[l.egress]--
		if l.account.activeScopes[l.egress] <= 0 {
			delete(l.account.activeScopes, l.egress)
		}
	})
}

func (l *OpenAICPSCookieLease) ReleaseOpenAICPSCookie() { l.release() }
