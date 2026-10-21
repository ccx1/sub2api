package basispoints

import (
	"context"
	"errors"
	"sync"
	"testing"
)

type memoryBPSState struct {
	mu       sync.Mutex
	values   map[string][]byte
	versions map[string]uint64
	failed   bool
}

func (s *memoryBPSState) LoadBPSState(_ context.Context, scope, kind string) ([]byte, uint64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failed {
		return nil, 0, errors.New("unavailable")
	}
	key := scope + "/" + kind
	return append([]byte(nil), s.values[key]...), s.versions[key], nil
}

func (s *memoryBPSState) SaveBPSState(_ context.Context, scope, kind string, expected *uint64, raw []byte) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failed {
		return false, errors.New("unavailable")
	}
	if s.values == nil {
		s.values = map[string][]byte{}
		s.versions = map[string]uint64{}
	}
	key := scope + "/" + kind
	if expected != nil && *expected != s.versions[key] {
		return false, nil
	}
	s.versions[key]++
	s.values[key] = append([]byte(nil), raw...)
	return true, nil
}

func TestPersistentToolReplayCrossRequestIsolationAndFailure(t *testing.T) {
	store := &memoryBPSState{}
	first, _ := NewPersistentCaches(context.Background(), store)
	call := object{"type": "function_call", "call_id": "one", "name": "run", "arguments": "{}"}
	first.put("account:1/key:2/thread:a", "one", object{"type": "function_call", "call_id": "native"}, call)
	second, _ := NewPersistentCaches(context.Background(), store)
	if got := second.getForCall("account:1/key:2/thread:a", "one", call); got == nil || text(got["call_id"]) != "native" {
		t.Fatalf("persistent replay missing: %v", got)
	}
	if second.get("account:2/key:2/thread:a", "one") != nil {
		t.Fatal("replay crossed account scope")
	}
	changed := object{"type": "function_call", "call_id": "one", "name": "run", "arguments": "{\"changed\":true}"}
	if second.getForCall("account:1/key:2/thread:a", "one", changed) != nil {
		t.Fatal("replay ignored call fingerprint")
	}
	store.failed = true
	if second.get("account:1/key:2/thread:a", "one") != nil || !errors.Is(second.Err(), ErrStateUnavailable) {
		t.Fatal("unavailable storage used incomplete local state")
	}
}

func TestPersistentCatalogCASAndFailure(t *testing.T) {
	store := &memoryBPSState{}
	_, first := NewPersistentCaches(context.Background(), store)
	_, second := NewPersistentCaches(context.Background(), store)
	_, version := first.snapshot("scope")
	if !first.commit("scope", version, []byte(`[]`)) {
		t.Fatal("initial catalog was not saved")
	}
	if second.commit("scope", version, []byte(`[{}]`)) {
		t.Fatal("stale catalog overwrote concurrent declaration")
	}
	raw, newVersion := second.snapshot("scope")
	if string(raw) != "[]" || newVersion == version {
		t.Fatal("new catalog revision is missing")
	}
	store.failed = true
	if second.commit("scope", newVersion, []byte(`[]`)) || !errors.Is(second.Err(), ErrStateUnavailable) {
		t.Fatal("failed catalog write did not surface")
	}
}
