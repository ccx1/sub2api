package service

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"
)

type openAICPSCachedObservation struct {
	History   []OpenAICPSRelease `json:"history"`
	CheckedAt time.Time          `json:"checkedAt,omitempty"`
}

type openAICPSReleaseCache struct {
	SchemaVersion int                                   `json:"schemaVersion"`
	Releases      map[string]OpenAICPSRelease           `json:"releases,omitempty"`
	Observations  map[string]openAICPSCachedObservation `json:"observations,omitempty"`
}

func (r *OpenAICPSProfileResolver) ExportCache() ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	cache := openAICPSReleaseCache{SchemaVersion: 2, Observations: make(map[string]openAICPSCachedObservation)}
	for key, state := range r.observations {
		if len(state.history) > 0 {
			cache.Observations[key] = openAICPSCachedObservation{History: state.history, CheckedAt: state.checkedAt}
		}
	}
	return json.Marshal(cache)
}

func (r *OpenAICPSProfileResolver) RestoreCache(body []byte) error {
	cache, err := r.decodeProfileCache(body)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for key, cached := range cache.Observations {
		if r.now().Sub(cached.History[0].VerifiedAt) > 30*24*time.Hour {
			continue
		}
		state := r.observation(key)
		selection := OpenAICPSProfileSelection{Client: strings.Split(key, "/")[0]}
		state.history = mergeOpenAICPSProfileHistory(selection, state.history, cached.History)
		if openAICPSReleaseSame(state.history[0], cached.History[0]) && cached.CheckedAt.After(state.checkedAt) {
			state.checkedAt = cached.CheckedAt
		}
	}
	return nil
}

func (r *OpenAICPSProfileResolver) decodeProfileCache(body []byte) (openAICPSReleaseCache, error) {
	invalid := fmt.Errorf("invalid CPS release cache")
	if len(body) > 64*1024 {
		return openAICPSReleaseCache{}, invalid
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	var cache openAICPSReleaseCache
	if decoder.Decode(&cache) != nil || decoder.Decode(new(any)) != io.EOF {
		return cache, invalid
	}
	if cache.SchemaVersion == 1 && len(cache.Observations) == 0 {
		cache.Observations = make(map[string]openAICPSCachedObservation)
		for key, release := range cache.Releases {
			cache.Observations[key] = openAICPSCachedObservation{History: []OpenAICPSRelease{release}}
		}
	} else if cache.SchemaVersion != 2 || len(cache.Releases) != 0 {
		return cache, invalid
	}
	if len(cache.Observations) == 0 || len(cache.Observations) > 32 {
		return cache, invalid
	}
	for key, cached := range cache.Observations {
		if err := r.validateCachedObservation(key, cached); err != nil {
			return cache, err
		}
	}
	return cache, nil
}

func (r *OpenAICPSProfileResolver) validateCachedObservation(key string, cached openAICPSCachedObservation) error {
	parts := strings.Split(key, "/")
	invalid := fmt.Errorf("invalid CPS cached release identity")
	if len(parts) != 3 || (parts[2] != "arm64" && parts[2] != "x86_64") || len(cached.History) == 0 || len(cached.History) > 11 || cached.CheckedAt.After(r.now().Add(time.Minute)) {
		return invalid
	}
	for i, release := range cached.History {
		s := OpenAICPSProfileSelection{Client: parts[0], Platform: parts[1], Arch: parts[2], VersionMode: "fixed", CodexVersion: release.CodexVersion, DesktopVersion: release.DesktopVersion, DesktopBuild: release.DesktopBuild}
		if s.Validate() != nil || (s.Client == "cli" && !openAICPSStableCLIVersion(release.CodexVersion)) || release.VerifiedAt.IsZero() || release.VerifiedAt.After(r.now().Add(time.Minute)) {
			return invalid
		}
		if s.Client == "desktop" {
			build, err := strconv.ParseUint(release.DesktopBuild, 10, 64)
			if err != nil || build == 0 {
				return invalid
			}
		}
		if i > 0 && (openAICPSReleaseAccepts(s, release, cached.History[i-1]) != nil || openAICPSReleaseSame(release, cached.History[i-1])) {
			return invalid
		}
	}
	return nil
}

func mergeOpenAICPSProfileHistory(s OpenAICPSProfileSelection, current, incoming []OpenAICPSRelease) []OpenAICPSRelease {
	merged := append([]OpenAICPSRelease(nil), current...)
	for _, candidate := range incoming {
		found := false
		for i, existing := range merged {
			if openAICPSReleaseSame(candidate, existing) {
				if candidate.VerifiedAt.After(existing.VerifiedAt) {
					merged[i] = candidate
				}
				found = true
				break
			}
			if s.Client == "desktop" && openAICPSReleaseSequence(s, candidate) == openAICPSReleaseSequence(s, existing) {
				found = true // 同构建冲突不能替换已经核验的身份。
				break
			}
		}
		if !found {
			merged = append(merged, candidate)
		}
	}
	sort.SliceStable(merged, func(i, j int) bool {
		return openAICPSReleaseSequence(s, merged[i]) > openAICPSReleaseSequence(s, merged[j])
	})
	return merged[:min(11, len(merged))]
}

func openAICPSReleaseSequence(s OpenAICPSProfileSelection, release OpenAICPSRelease) uint64 {
	if s.Client == "desktop" {
		sequence, _ := strconv.ParseUint(release.DesktopBuild, 10, 64)
		return sequence
	}
	var sequence uint64
	for _, part := range strings.Split(release.CodexVersion, ".") {
		number, _ := strconv.ParseUint(part, 10, 64)
		sequence = sequence*1000 + number
	}
	return sequence
}
