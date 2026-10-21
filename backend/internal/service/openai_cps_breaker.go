package service

import (
	"sync"
	"time"
)

type openAICPSOriginBreaker struct {
	failures   []time.Time
	openUntil  time.Time
	probe      bool
	generation uint64
}

type openAICPSOpeningPermit struct {
	runtime    *openAICPSRuntime
	key        string
	generation uint64
	probe      bool
	mu         sync.Mutex
	finished   bool
}

func (r *openAICPSRuntime) acquireColdOpening(key string, now time.Time) *openAICPSOpeningPermit {
	r.mu.Lock()
	defer r.mu.Unlock()
	b := r.breakers[key]
	if b == nil {
		b = &openAICPSOriginBreaker{}
		r.breakers[key] = b
	}
	if !b.openUntil.IsZero() {
		if now.Before(b.openUntil) || b.probe {
			return nil
		}
		b.probe = true
		b.generation++
	}
	return &openAICPSOpeningPermit{runtime: r, key: key, generation: b.generation, probe: b.probe}
}

// 同一次 opening 只报告一次，迟到的旧握手不能撤销新熔断或半开探针。
func (p *openAICPSOpeningPermit) finish(now time.Time, success, cancelled bool) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.finished {
		return
	}
	p.finished = true
	r := p.runtime
	r.mu.Lock()
	defer r.mu.Unlock()
	b := r.breakers[p.key]
	if b == nil || b.generation != p.generation || b.probe != p.probe {
		return
	}
	if cancelled {
		if p.probe {
			b.probe = false
			b.openUntil = now
			b.generation++
		}
		return
	}
	if success {
		generation := b.generation
		if p.probe {
			generation++
		}
		*b = openAICPSOriginBreaker{generation: generation}
		return
	}
	b.probe = false
	kept := b.failures[:0]
	for _, at := range b.failures {
		if now.Sub(at) < 30*time.Second {
			kept = append(kept, at)
		}
	}
	b.failures = append(kept, now)
	if p.probe || len(b.failures) >= 3 {
		b.openUntil = now.Add(30 * time.Second)
		b.generation++
	}
}

func (r *openAICPSRuntime) sessionUsesHTTP(key string, now time.Time) bool {
	if key == "" {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	until, ok := r.sessions[key]
	if ok && now.Before(until) {
		r.sessions[key] = now.Add(8 * time.Hour)
		return true
	}
	delete(r.sessions, key)
	return false
}

type openAICPSSessionFailures struct {
	failures int
	updated  time.Time
}

// 发送后的失败只记连续预算，不重放正文；成功终态清零。
func (r *openAICPSRuntime) recordSessionWSFailure(key string) bool {
	if key == "" {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	for k, value := range r.sessionFailures {
		if now.Sub(value.updated) >= 8*time.Hour {
			delete(r.sessionFailures, k)
		}
	}
	value := r.sessionFailures[key]
	value.failures++
	value.updated = now
	if _, exists := r.sessionFailures[key]; !exists && len(r.sessionFailures) >= 16384 {
		for k := range r.sessionFailures {
			delete(r.sessionFailures, k)
			break
		}
	}
	r.sessionFailures[key] = value
	if value.failures > openAICPSWSMaxRetries {
		r.pinSessionHTTPLocked(key, now)
	}
	return value.failures > openAICPSWSMaxRetries
}

func (r *openAICPSRuntime) sessionWSSucceeded(key string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.sessionFailures, key)
	delete(r.sessions, key)
}

func (r *openAICPSRuntime) pinSessionHTTP(key string) {
	if key == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pinSessionHTTPLocked(key, time.Now())
}

func (r *openAICPSRuntime) pinSessionHTTPLocked(key string, now time.Time) {
	for k, until := range r.sessions {
		if now.After(until) {
			delete(r.sessions, k)
		}
	}
	if _, exists := r.sessions[key]; !exists && len(r.sessions) >= 8192 {
		for k := range r.sessions {
			delete(r.sessions, k)
			break
		}
	}
	r.sessions[key] = now.Add(8 * time.Hour)
}
