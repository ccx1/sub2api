package service

import (
	"bytes"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type openAICPSCookieRecovery struct {
	epoch        uint64
	challenges   int
	lastObserved time.Time
}

// ExpireOpenAICPSCookiesAt implements CPS challenge-cookie recovery without
// changing sub2api account health, scheduling or retry policies.
func (l *OpenAICPSCookieLease) ExpireOpenAICPSCookiesAt(deadline time.Time) bool {
	return l.recoverCookie(deadline, false)
}

// ClearOpenAICPSCookies clears the request's own egress cookie state. A borrowed
// ticket request has no ordinary cookie lease and cannot reach this state.
func (l *OpenAICPSCookieLease) ClearOpenAICPSCookies() bool {
	return l.recoverCookie(time.Time{}, true)
}

func (l *openAICPSCookieLease) recoverCookie(deadline time.Time, clear bool) bool {
	if l == nil {
		return false
	}
	l.account.mu.Lock()
	defer l.account.mu.Unlock()
	if l.account.state.Identity != l.identity || l.account.generation != l.generation {
		return false
	}
	scope := l.account.scope(l.egress, time.Now())
	if scope == nil || scope.recovery.epoch != l.epoch {
		return false
	}
	scope.recovery.epoch++
	return expireOpenAICPSCookieScope(l.account, scope, deadline, clear)
}

func expireOpenAICPSCookieScope(account *openAICPSCookieAccount, scope *openAICPSCookieScope, deadline time.Time, clear bool) bool {
	if len(scope.Cookies) == 0 {
		return false
	}
	if clear {
		scope.Cookies = nil
	} else {
		for index := range scope.Cookies {
			cookie := &scope.Cookies[index]
			if cookie.ExpiresAt.IsZero() || deadline.Before(cookie.ExpiresAt) {
				cookie.ExpiresAt = deadline
			}
		}
	}
	account.dirty = true
	return true
}

func (l *openAICPSCookieLease) observeCookieOutcome(status int, headers http.Header, body []byte, complete bool, now time.Time) {
	l.account.mu.Lock()
	defer l.account.mu.Unlock()
	if l.account.state.Identity != l.identity || l.account.generation != l.generation {
		return
	}
	scope := l.account.scope(l.egress, now)
	if scope == nil || scope.recovery.epoch != l.epoch {
		return
	}
	if status >= 200 && status < 300 || status == http.StatusSwitchingProtocols {
		scope.recovery.challenges = 0
		return
	}
	if openAICPSCookieCloudflareChallenge(status, headers, body) {
		if now.Sub(scope.recovery.lastObserved) > time.Hour {
			scope.recovery.challenges = 0
		}
		scope.recovery.challenges = min(scope.recovery.challenges+1, 4)
		scope.recovery.lastObserved = now
		floor := [...]time.Duration{10 * time.Second, 30 * time.Second, 90 * time.Second, 120 * time.Second}
		delay := floor[scope.recovery.challenges-1]
		if upstreamDelay := openAICPSCookieRetryAfter(headers.Get("Retry-After"), now); upstreamDelay > delay {
			delay = upstreamDelay
		}
		scope.recovery.epoch++
		expireOpenAICPSCookieScope(l.account, scope, now.Add(delay), false)
	} else if status == http.StatusNotFound && complete && len(bytes.TrimSpace(body)) == 0 {
		scope.recovery.epoch++
		expireOpenAICPSCookieScope(l.account, scope, time.Time{}, true)
	}
}

func openAICPSCookieRetryAfter(value string, now time.Time) time.Duration {
	value = strings.TrimSpace(value)
	if seconds, err := strconv.ParseInt(value, 10, 64); err == nil && seconds >= 0 {
		return time.Duration(min(seconds, int64((400*24*time.Hour)/time.Second))) * time.Second
	}
	if deadline, err := http.ParseTime(value); err == nil && deadline.After(now) {
		return min(deadline.Sub(now), 400*24*time.Hour)
	}
	return 0
}
