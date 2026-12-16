package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/stretchr/testify/require"
)

func TestMaintenancePreservesAdminAndExistingStreams(t *testing.T) {
	l := NewLifecycle()
	entered, finish := make(chan struct{}), make(chan struct{})
	h := l.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/responses" {
			close(entered)
			<-finish
		}
		w.WriteHeader(http.StatusOK)
	}))
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/v1/responses", nil))
	}()
	<-entered
	l.SetMaintenance(true)
	for _, tc := range []struct {
		path string
		want int
	}{{"/api/v1/admin/system/load-balancer", 200}, {"/health", 200}, {"/readyz", 503}, {"/v1/messages", 503}} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", tc.path, nil))
		require.Equal(t, tc.want, w.Code, tc.path)
		if tc.path == "/health" {
			require.Equal(t, "1", w.Header().Get("X-Sub2API-Active-Requests"))
			require.Equal(t, "true", w.Header().Get("X-Sub2API-Maintenance"))
		}
	}
	close(finish)
	<-done
	l.SetMaintenance(false)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/readyz", nil))
	require.Equal(t, 200, w.Code)
	l.BeginDrain()
	l.SetMaintenance(false)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/readyz", nil))
	require.Equal(t, 503, w.Code)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	require.NoError(t, l.Wait(ctx))
}

func TestVideoPanelMaintenanceCountsInFlightAndRestoresAccess(t *testing.T) {
	for _, path := range []string{"/api/v1/video-tasks/task", "/api/v1/video-tasks/task/outputs/one/content", "/api/v1/video-tasks?refresh=1", "/api/v1/video-tasks?page=2&refresh=%31"} {
		t.Run(path, func(t *testing.T) {
			l := NewLifecycle()
			entered, release, complete := make(chan struct{}), make(chan struct{}), make(chan struct{})
			h := l.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Test-Block") == "1" {
					close(entered)
					<-release
				}
				w.WriteHeader(http.StatusOK)
			}))
			get := func(path string) *httptest.ResponseRecorder {
				w := httptest.NewRecorder()
				h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
				return w
			}
			go func() {
				defer close(complete)
				req := httptest.NewRequest("GET", path, nil)
				req.Header.Set("Test-Block", "1")
				h.ServeHTTP(httptest.NewRecorder(), req)
			}()
			<-entered
			l.SetMaintenance(true)
			n := get("/health").Header().Get("X-Sub2API-Active-Requests")
			status := get(path).Code
			close(release)
			<-complete
			require.Equal(t, "1", n)
			require.Equal(t, http.StatusServiceUnavailable, status)
			require.Equal(t, "0", get("/health").Header().Get("X-Sub2API-Active-Requests"))
			for _, list := range []string{"/api/v1/video-tasks", "/api/v1/video-tasks?refresh=0", "/api/v1/video-tasks/keys?refresh=1"} {
				require.Equal(t, http.StatusOK, get(list).Code, list)
			}
			l.SetMaintenance(false)
			require.Equal(t, http.StatusOK, get(path).Code)
		})
	}
}

func TestBatchQueueNodesRejectControllerDuringMaintenanceAndRecovery(t *testing.T) {
	for _, queueEnabled := range []bool{false, true} {
		cfg := &config.Config{}
		cfg.BatchImage.QueueEnabled = queueEnabled
		l := ProvideLifecycle(cfg, nil, nil, nil)
		h := l.Wrap(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
		for _, maintenance := range []bool{false, true, false} {
			l.SetMaintenance(maintenance)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest("GET", "/health", nil))
			require.Equal(t, http.StatusOK, w.Code)
			if queueEnabled {
				require.Equal(t, "0", w.Header().Get("X-Sub2API-Traffic-Control"))
				require.Equal(t, "batch_image_queue_enabled", w.Header().Get("X-Sub2API-Traffic-Control-Reason"))
			} else {
				require.Equal(t, "1", w.Header().Get("X-Sub2API-Traffic-Control"))
			}
		}
	}
}

func TestBusinessTrafficAliasesAreCovered(t *testing.T) {
	for _, path := range []string{"/v1/responses", "/v1beta/models/gemini:generateContent", "/messages", "/responses", "/images/generations", "/videos"} {
		require.True(t, isBusinessRequest(path), path)
	}
	for _, path := range []string{"/health", "/readyz", "/admin/load-balancer", "/api/v1/admin/system/load-balancer", "/assets/main.js"} {
		require.False(t, isBusinessRequest(path), path)
	}
}

func TestAcceptedBusinessTaskSurvivesMaintenanceAndReleasesDrain(t *testing.T) {
	l := NewLifecycle()
	var release func()
	h := l.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/images/generations/async" {
			// Maintenance can begin after admission but before task acceptance.
			l.SetMaintenance(true)
			release = middleware.RetainBusinessTask(r.Context())
			w.WriteHeader(http.StatusAccepted)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/v1/images/generations/async", nil))
	require.Equal(t, http.StatusAccepted, w.Code)
	health := httptest.NewRecorder()
	h.ServeHTTP(health, httptest.NewRequest(http.MethodGet, "/health", nil))
	require.Equal(t, "1", health.Header().Get("X-Sub2API-Active-Requests"))
	l.BeginDrain()
	select {
	case <-l.idle:
		t.Fatal("accepted task was excluded from drain")
	default:
	}
	release()
	release() // A defensive duplicate release must not underflow or close twice.
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	require.NoError(t, l.Wait(ctx))
	l.mu.Lock()
	defer l.mu.Unlock()
	require.Zero(t, l.businessActive)
	require.Zero(t, l.active)
}
