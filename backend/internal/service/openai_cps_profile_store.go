package service

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// 可选能力复用 gateway Redis；不增加账号字段和数据库迁移。
type OpenAICPSProfileCache interface {
	GetOpenAICPSProfileCache(context.Context) ([]byte, error)
	CompareAndSwapOpenAICPSProfileCache(context.Context, []byte, []byte, time.Duration) (bool, error)
}

func NewOpenAICPSProfileResolverWithCache(client *http.Client, cache any) *OpenAICPSProfileResolver {
	r := NewOpenAICPSProfileResolver(client)
	r.cache, _ = cache.(OpenAICPSProfileCache)
	return r
}

func (r *OpenAICPSProfileResolver) restoreProfileCache(ctx context.Context) {
	if r.cache == nil {
		return
	}
	r.restoreMu.Lock()
	defer r.restoreMu.Unlock()
	if r.restored || (!r.restoreAt.IsZero() && r.now().Sub(r.restoreAt) < time.Minute) {
		return
	}
	r.restoreAt = r.now()
	bounded, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	body, err := r.cache.GetOpenAICPSProfileCache(bounded)
	if err == nil && len(body) > 0 {
		err = r.RestoreCache(body)
	}
	r.restored = err == nil
	r.setProfileCacheError(err)
}

func (r *OpenAICPSProfileResolver) persistProfileCache(ctx context.Context) error {
	if r.cache == nil {
		return nil
	}
	r.storeMu.Lock()
	defer r.storeMu.Unlock()
	bounded, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		var previous, next []byte
		previous, err = r.cache.GetOpenAICPSProfileCache(bounded)
		if err != nil {
			break
		}
		if len(previous) > 0 {
			// 合并其他进程已核验的元组和历史，CAS 防止迟到写入回滚。
			err = r.mergePersistentProfileCache(previous)
			if err != nil {
				break
			}
		}
		next, err = r.ExportCache()
		if err != nil {
			break
		}
		var stored bool
		stored, err = r.cache.CompareAndSwapOpenAICPSProfileCache(bounded, previous, next, 30*24*time.Hour)
		if err != nil || stored {
			r.setProfileCacheError(err)
			return err
		}
		err = fmt.Errorf("CPS profile cache changed concurrently")
	}
	r.setProfileCacheError(err)
	return err
}

func (r *OpenAICPSProfileResolver) mergePersistentProfileCache(body []byte) error {
	cache, err := r.decodeProfileCache(body)
	if err != nil {
		return err
	}
	conflict := false
	r.mu.Lock()
	for key, cached := range cache.Observations {
		if r.now().Sub(cached.History[0].VerifiedAt) > 30*24*time.Hour {
			continue
		}
		s := OpenAICPSProfileSelection{Client: strings.Split(key, "/")[0]}
		state := r.observation(key)
		for i, current := range state.history {
			for _, release := range cached.History {
				if openAICPSReleaseSequence(s, current) == openAICPSReleaseSequence(s, release) && !openAICPSReleaseSame(current, release) {
					state.history[i] = release
					conflict = true
				}
			}
		}
	}
	r.mu.Unlock()
	if err = r.RestoreCache(body); err != nil {
		return err
	}
	if conflict {
		return fmt.Errorf("CPS verified cache has a conflicting same-build tuple")
	}
	return nil
}

func (r *OpenAICPSProfileResolver) setProfileCacheError(err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cacheError = err
}
