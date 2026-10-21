package service

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"time"
)

const openAICPSProfileTTL = 24 * time.Hour

type OpenAICPSRelease struct {
	CodexVersion, DesktopVersion, DesktopBuild string
	VerifiedAt                                 time.Time
}

type OpenAICPSProfileStatus struct {
	CheckedAt     time.Time `json:"checkedAt"`
	VerifiedAt    time.Time `json:"verifiedAt"`
	Error         string    `json:"error,omitempty"`
	CacheError    string    `json:"cacheError,omitempty"`
	VersionSource string    `json:"versionSource"`
}

func (r *OpenAICPSProfileResolver) Status(s OpenAICPSProfileSelection) OpenAICPSProfileStatus {
	if s.Mode == "custom" || s.VersionMode == "fixed" {
		return OpenAICPSProfileStatus{VersionSource: "custom"}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	state := r.observation(openAICPSProfileKey(s))
	status := OpenAICPSProfileStatus{CheckedAt: state.checkedAt, VersionSource: "official"}
	if r.cacheError != nil {
		status.CacheError = r.cacheError.Error()
	}
	if state.lastError != nil {
		status.Error = state.lastError.Error()
	}
	if len(state.history) > 0 {
		index := 0
		if s.VersionLag != nil {
			index = min(int(*s.VersionLag), len(state.history)-1)
		}
		status.VerifiedAt = state.history[index].VerifiedAt
	}
	return status
}

type openAICPSProfileObservation struct {
	history    []OpenAICPSRelease
	checkedAt  time.Time
	refreshing bool
	lastError  error
}

// 按客户端/平台/架构保存配套元组。发布检查失败只更新状态，不混用其他渠道资料。
type OpenAICPSProfileResolver struct {
	mu           sync.Mutex
	client       *http.Client
	observations map[string]*openAICPSProfileObservation
	now          func() time.Time
	cache        OpenAICPSProfileCache
	restoreMu    sync.Mutex
	restored     bool
	restoreAt    time.Time
	storeMu      sync.Mutex
	cacheError   error
}

func NewOpenAICPSProfileResolver(client *http.Client) *OpenAICPSProfileResolver {
	if client == nil {
		client = &http.Client{Transport: &http.Transport{Proxy: nil, ForceAttemptHTTP2: true}, Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	r := &OpenAICPSProfileResolver{client: client, observations: make(map[string]*openAICPSProfileObservation), now: time.Now}
	r.seed()
	return r
}

func openAICPSProfileKey(s OpenAICPSProfileSelection) string {
	return s.Client + "/" + s.Platform + "/" + s.architecture()
}

func (r *OpenAICPSProfileResolver) Resolve(ctx context.Context, account *Account) (OpenAICPSWireProfile, error) {
	var value any
	if account != nil {
		value = account.Extra[OpenAICPSProfileExtraKey]
	}
	s, err := ParseOpenAICPSProfile(value)
	if err != nil {
		return OpenAICPSWireProfile{}, err
	}
	return r.ResolveSelection(ctx, s)
}

func (r *OpenAICPSProfileResolver) ResolveSelection(ctx context.Context, s OpenAICPSProfileSelection) (OpenAICPSWireProfile, error) {
	if err := s.Validate(); err != nil {
		return OpenAICPSWireProfile{}, err
	}
	if s.Mode == "custom" {
		return s.customWire()
	}
	if s.VersionMode == "fixed" {
		return s.wire(OpenAICPSRelease{CodexVersion: s.CodexVersion, DesktopVersion: s.DesktopVersion, DesktopBuild: s.DesktopBuild}), nil
	}
	key := openAICPSProfileKey(s)
	r.restoreProfileCache(ctx)
	r.mu.Lock()
	state := r.observation(key)
	refresh := !state.refreshing && (state.checkedAt.IsZero() || r.now().Sub(state.checkedAt) >= openAICPSProfileTTL)
	if refresh {
		state.refreshing = true
	}
	var release OpenAICPSRelease
	if len(state.history) > 0 {
		index := 0
		if s.VersionLag != nil {
			index = min(int(*s.VersionLag), len(state.history)-1)
		}
		release = state.history[index]
	}
	r.mu.Unlock()
	if refresh {
		// 发布资料有独立的有界后台检查，不占用业务请求/账号并发与首输出预算。
		go func() {
			refreshCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			_ = r.refresh(refreshCtx, s)
		}()
	}
	if release.CodexVersion == "" {
		return OpenAICPSWireProfile{}, fmt.Errorf("CPS profile has no verified release for %s; use a fixed profile", key)
	}
	return s.wire(release), nil
}

func (r *OpenAICPSProfileResolver) Refresh(ctx context.Context, s OpenAICPSProfileSelection) error {
	if err := s.Validate(); err != nil {
		return err
	}
	if s.Mode == "custom" || s.VersionMode != "latest" {
		return nil
	}
	r.restoreProfileCache(ctx)
	r.mu.Lock()
	state := r.observation(openAICPSProfileKey(s))
	if state.refreshing {
		r.mu.Unlock()
		return nil
	}
	state.refreshing = true
	r.mu.Unlock()
	bounded, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return r.refresh(bounded, s)
}

func (r *OpenAICPSProfileResolver) refresh(ctx context.Context, s OpenAICPSProfileSelection) error {
	release, err := r.fetchRelease(ctx, s)
	r.mu.Lock()
	state := r.observation(openAICPSProfileKey(s))
	state.refreshing, state.checkedAt = false, r.now()
	if err == nil && len(state.history) > 0 {
		err = openAICPSReleaseAccepts(s, state.history[0], release)
	}
	state.lastError = err
	if err != nil {
		r.mu.Unlock()
		return err
	}
	if len(state.history) > 0 && openAICPSReleaseSame(state.history[0], release) {
		state.history[0] = release
	} else {
		state.history = append([]OpenAICPSRelease{release}, state.history...)
		if len(state.history) > 11 {
			state.history = state.history[:11]
		}
	}
	r.mu.Unlock()
	return r.persistProfileCache(ctx)
}

func (r *OpenAICPSProfileResolver) observation(key string) *openAICPSProfileObservation {
	state := r.observations[key]
	if state == nil {
		state = &openAICPSProfileObservation{}
		r.observations[key] = state
	}
	return state
}

func openAICPSReleaseSame(a, b OpenAICPSRelease) bool {
	return a.CodexVersion == b.CodexVersion && a.DesktopVersion == b.DesktopVersion && a.DesktopBuild == b.DesktopBuild
}

func (r *OpenAICPSProfileResolver) seed() {
	for _, platform := range []string{"macos", "linux", "windows"} {
		for _, arch := range []string{"arm64", "x86_64"} {
			cli := OpenAICPSRelease{CodexVersion: "0.155.0", VerifiedAt: time.Date(2026, 9, 18, 0, 0, 0, 0, time.UTC)}
			r.observation("cli/" + platform + "/" + arch).history = []OpenAICPSRelease{cli}
			if platform == "macos" && arch != "arm64" {
				continue
			}
			desktop := OpenAICPSRelease{CodexVersion: "0.153.4", DesktopVersion: "26.901.51231", DesktopBuild: "8109", VerifiedAt: time.UnixMilli(1788665172084)}
			switch platform {
			case "windows":
				desktop = OpenAICPSRelease{CodexVersion: "0.154.0-alpha.6.2", DesktopVersion: "26.908.70816", DesktopBuild: "9275", VerifiedAt: cli.VerifiedAt}
			case "linux":
				desktop = OpenAICPSRelease{CodexVersion: "0.155.0-alpha.9", DesktopVersion: "26.915.31029", DesktopBuild: "9771", VerifiedAt: cli.VerifiedAt}
			}
			r.observation("desktop/" + platform + "/" + arch).history = []OpenAICPSRelease{desktop}
		}
	}
}
