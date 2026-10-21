package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const OpenAICPSCookieStateExtraKey = "openai_cps_cookie_state"

// IsOpenAICPSCookiePrivateExtraKey identifies the persisted runtime jar. It
// must never enter admin DTOs, account backups, or account duplication.
func IsOpenAICPSCookiePrivateExtraKey(key string) bool { return key == OpenAICPSCookieStateExtraKey }

// RedactOpenAICPSCookieExtra drops the runtime jar without changing the input.
func RedactOpenAICPSCookieExtra(extra map[string]any) map[string]any {
	if len(extra) == 0 {
		return extra
	}
	redacted := make(map[string]any, len(extra))
	for key, value := range extra {
		if !IsOpenAICPSCookiePrivateExtraKey(key) {
			redacted[key] = value
		}
	}
	return redacted
}

// DropOpenAICPSCookieExtra removes a state received from an account backup;
// state is local to the source account and must never be imported blindly.
func DropOpenAICPSCookieExtra(extra map[string]any) { delete(extra, OpenAICPSCookieStateExtraKey) }

const (
	openAICPSCookieAccountsLimit = 1024
	openAICPSCookieScopesLimit   = 8
	openAICPSCookieCountLimit    = 32
	openAICPSCookieBytesLimit    = 64 * 1024
	openAICPSCookieHeaderLimit   = 16 * 1024
	openAICPSCookieStateLimit    = 600 * 1024
)

type openAICPSCookie struct {
	Name      string    `json:"name"`
	Value     string    `json:"value"`
	Domain    string    `json:"domain"`
	Path      string    `json:"path"`
	HostOnly  bool      `json:"host_only"`
	Secure    bool      `json:"secure"`
	ExpiresAt time.Time `json:"expires_at,omitempty"`
}

// Cookie 值仅参与凭据回放和持久化，格式化日志必须保持脱敏。
func (c openAICPSCookie) String() string {
	return fmt.Sprintf("CPSCookie{name=%q domain=%q path=%q value=[REDACTED]}", c.Name, c.Domain, c.Path)
}

func (c openAICPSCookie) GoString() string { return c.String() }

type openAICPSCookieScope struct {
	Egress    string            `json:"egress"`
	UpdatedAt time.Time         `json:"updated_at"`
	Cookies   []openAICPSCookie `json:"cookies"`
	recovery  openAICPSCookieRecovery
}

type openAICPSCookieState struct {
	Version   int                    `json:"version"`
	AccountID int64                  `json:"account_id"`
	Identity  string                 `json:"identity"`
	Scopes    []openAICPSCookieScope `json:"scopes"`
}

func (s openAICPSCookieState) String() string {
	return fmt.Sprintf("CPSCookieState{account=%d scopes=%d cookies=[REDACTED]}", s.AccountID, len(s.Scopes))
}

func (s openAICPSCookieState) GoString() string { return s.String() }

type openAICPSCookieAccount struct {
	mu           sync.Mutex
	state        openAICPSCookieState
	generation   uint64
	lastUsed     time.Time
	seeded       bool
	dirty        bool
	writeQueued  bool
	active       int
	activeScopes map[string]int
}

type openAICPSCookieStore struct {
	mu       sync.Mutex
	accounts map[int64]*openAICPSCookieAccount
}

var defaultOpenAICPSCookieStore = newOpenAICPSCookieStore()

func newOpenAICPSCookieStore() *openAICPSCookieStore {
	return &openAICPSCookieStore{accounts: make(map[int64]*openAICPSCookieAccount)}
}

// lease 将实际发送时的身份、出口和 URL 固定下来，响应不能写入后来切换的出口。
type openAICPSCookieLease struct {
	account    *openAICPSCookieAccount
	identity   string
	generation uint64
	egress     string
	origin     *url.URL
	headers    http.Header
	epoch      uint64
	once       sync.Once
	complete   sync.Once
	repo       openAICPSCookieRepository
}

// OpenAICPSCookieLease binds one account to one identity and final egress.
// The caller must release it after the HTTP response or WS connection ends.
type OpenAICPSCookieLease = openAICPSCookieLease

// ApplyOpenAICPSCookie applies the account cookie after final egress selection.
// borrowed=true preserves ticket-owned Cookie values.
func ApplyOpenAICPSCookie(account *Account, request *http.Request, egress string, borrowed bool) *OpenAICPSCookieLease {
	return defaultOpenAICPSCookieStore.apply(account, request, egress, borrowed)
}

// ApplyOpenAICPSCookieHeaders is the native WS equivalent.
func ApplyOpenAICPSCookieHeaders(account *Account, headers http.Header, target *url.URL, egress string, borrowed bool) *OpenAICPSCookieLease {
	if target == nil {
		return nil
	}
	return ApplyOpenAICPSCookie(account, &http.Request{Header: headers, URL: target}, egress, borrowed)
}

func (s *openAICPSCookieStore) apply(account *Account, request *http.Request, egress string, borrowed bool) *openAICPSCookieLease {
	if borrowed || account == nil || request == nil || !account.IsOpenAICPSModeEnabled() {
		return nil
	}
	if request.Header == nil {
		request.Header = make(http.Header)
	}
	request.Header.Del("Cookie")
	if s == nil || account.ID <= 0 || !openAICPSCookieOriginAllowed(request.URL) {
		return nil
	}
	identity := openAICPSCookieIdentity(account, request.Header)
	now := time.Now()
	entry := s.account(account, identity, now)
	if entry == nil {
		return nil
	}
	egress = openAICPSCookieHash(egress)
	entry.mu.Lock()
	defer entry.mu.Unlock()
	if entry.state.Identity != identity {
		return nil
	}
	scope := entry.scope(egress, now)
	if scope == nil {
		return nil
	}
	entry.active++
	entry.activeScopes[egress]++
	if !entry.seeded {
		// 旧 credentials.cookie 没有出口信息，只能绑定首次明确选出的出口。
		entry.seeded = true
		scope.Cookies = openAICPSCookieSeed(account.GetCredential("cookie"))
		entry.dirty = len(scope.Cookies) > 0
	}
	if header := openAICPSCookieHeader(scope.Cookies, request.URL, now); header != "" {
		request.Header.Set("Cookie", header)
	}
	origin := *request.URL
	headers := make(http.Header)
	for _, name := range []string{"ChatGPT-Account-Id", "User-Agent", "originator", "version"} {
		headers.Set(name, request.Header.Get(name))
	}
	return &openAICPSCookieLease{account: entry, identity: identity, generation: entry.generation, egress: egress, origin: &origin, headers: headers, epoch: scope.recovery.epoch}
}

func (s *openAICPSCookieStore) account(account *Account, identity string, now time.Time) *openAICPSCookieAccount {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry := s.accounts[account.ID]
	if entry == nil {
		if len(s.accounts) >= openAICPSCookieAccountsLimit && !s.evictIdleLocked() {
			return nil
		}
		state := decodeOpenAICPSCookieState(account, identity, now)
		entry = &openAICPSCookieAccount{state: state, seeded: len(state.Scopes) > 0, activeScopes: make(map[string]int)}
		s.accounts[account.ID] = entry
	}
	entry.mu.Lock()
	defer entry.mu.Unlock()
	if entry.state.Identity != identity {
		// 身份切换后又切回也不能接受切换前仍在途的响应。
		entry.generation++
		entry.state = decodeOpenAICPSCookieState(account, identity, now)
		entry.seeded = len(entry.state.Scopes) > 0
		entry.dirty = false
	}
	entry.lastUsed = now
	return entry
}

func (s *openAICPSCookieStore) evictIdleLocked() bool {
	var oldestTime time.Time
	var oldestID int64
	for id, entry := range s.accounts {
		entry.mu.Lock()
		if entry.active == 0 && (oldestID == 0 || entry.lastUsed.Before(oldestTime)) {
			oldestTime, oldestID = entry.lastUsed, id
		}
		entry.mu.Unlock()
	}
	if oldestID == 0 {
		return false
	}
	delete(s.accounts, oldestID)
	return true
}

func (a *openAICPSCookieAccount) scope(egress string, now time.Time) *openAICPSCookieScope {
	for index := range a.state.Scopes {
		if a.state.Scopes[index].Egress == egress {
			a.state.Scopes[index].UpdatedAt = now
			return &a.state.Scopes[index]
		}
	}
	if len(a.state.Scopes) >= openAICPSCookieScopesLimit {
		oldest := -1
		for index, scope := range a.state.Scopes {
			if a.activeScopes[scope.Egress] == 0 && (oldest < 0 || scope.UpdatedAt.Before(a.state.Scopes[oldest].UpdatedAt)) {
				oldest = index
			}
		}
		if oldest < 0 {
			return nil
		}
		a.state.Scopes[oldest] = openAICPSCookieScope{Egress: egress, UpdatedAt: now}
		a.dirty = true
		return &a.state.Scopes[oldest]
	}
	a.state.Scopes = append(a.state.Scopes, openAICPSCookieScope{Egress: egress, UpdatedAt: now})
	return &a.state.Scopes[len(a.state.Scopes)-1]
}

func openAICPSCookieIdentity(account *Account, headers http.Header) string {
	parts := []string{headers.Get("ChatGPT-Account-Id"), headers.Get("User-Agent"), headers.Get("originator"), headers.Get("version")}
	principal := []string{account.GetCredential("chatgpt_account_id"), account.GetCredential("chatgpt_user_id"), account.GetCredential("oauth_subject"), account.GetCredential("cookie")}
	if strings.Join(principal, "") == "" && parts[0] == "" {
		principal = append(principal, strconv.FormatInt(account.ID, 10))
	}
	encoded, _ := json.Marshal(append(parts, principal...))
	return openAICPSCookieHash(string(encoded))
}

func openAICPSCookieHash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func openAICPSCookieHeader(cookies []openAICPSCookie, target *url.URL, now time.Time) string {
	items := make([]openAICPSCookie, 0, len(cookies))
	total := 0
	for _, cookie := range cookies {
		if openAICPSCookieValid(cookie, now) && openAICPSCookieMayReplay(cookie, target) {
			itemBytes := len(cookie.Name) + len(cookie.Value) + 2
			if total+itemBytes > openAICPSCookieHeaderLimit {
				break
			}
			total += itemBytes
			items = append(items, cookie)
		}
	}
	sort.Slice(items, func(i, j int) bool {
		if len(items[i].Path) != len(items[j].Path) {
			return len(items[i].Path) > len(items[j].Path)
		}
		return items[i].Name < items[j].Name
	})
	values := make([]string, 0, len(items))
	for _, cookie := range items {
		values = append(values, cookie.Name+"="+cookie.Value)
	}
	return strings.Join(values, "; ")
}

type openAICPSCookieRepository interface {
	UpdateExtra(context.Context, int64, map[string]any) error
}
