//go:build unit

package handler

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/cyberevidence"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/service"
	coderws "github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type evidenceFixtureStore struct {
	cyberevidence.Store
	config cyberevidence.Config
	mu     sync.Mutex
	saved  map[int64]cyberevidence.Prepared
}

func (s *evidenceFixtureStore) LoadConfig(context.Context) (cyberevidence.Config, error) {
	return s.config, nil
}
func (s *evidenceFixtureStore) Save(_ context.Context, id int64, p cyberevidence.Prepared, _ int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.saved[id] = p
	return nil
}
func (s *evidenceFixtureStore) Get(_ context.Context, id int64) (cyberevidence.Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.saved[id]
	if !ok {
		return cyberevidence.Record{}, cyberevidence.ErrNotFound
	}
	return cyberevidence.Record{LogID: id, Status: "saved", Ciphertext: p.Ciphertext}, nil
}

type evidenceFixtureLogRepo struct {
	contentModerationHandlerTestRepo
	reject   bool
	attempts atomic.Int32
}

func (r *evidenceFixtureLogRepo) CreateLog(ctx context.Context, l *service.ContentModerationLog) error {
	l.ID = int64(r.attempts.Add(1))
	if r.reject {
		return errors.New("fixture parent insert failure")
	}
	return r.contentModerationHandlerTestRepo.CreateLog(ctx, l)
}

type auditEvidenceFixture struct {
	service    *cyberevidence.Service
	logs       *evidenceFixtureLogRepo
	moderation *service.ContentModerationService
}

func newAuditEvidenceFixture(t *testing.T, enabled, ready, reject bool) *auditEvidenceFixture {
	t.Helper()
	cfg := &config.Config{}
	cfg.Totp.EncryptionKey = strings.Repeat("ab", 32)
	cipher, err := repository.NewAESEncryptor(cfg)
	require.NoError(t, err)
	store := &evidenceFixtureStore{config: cyberevidence.Config{Enabled: enabled, RetentionDays: 7}, saved: map[int64]cyberevidence.Prepared{}}
	e := cyberevidence.New(store, cipher, ready)
	logs := &evidenceFixtureLogRepo{reject: reject}
	settings := &contentModerationHandlerSettingRepo{values: map[string]string{service.SettingKeyRiskControlEnabled: "true"}}
	mod := service.NewContentModerationService(settings, logs, nil, nil, nil, nil, nil, nil).WithCyberEvidence(e)
	t.Cleanup(mod.Stop)
	return &auditEvidenceFixture{e, logs, mod}
}
func (f *auditEvidenceFixture) assertSaved(t *testing.T, visible string) {
	t.Helper()
	require.Eventually(t, func() bool { return f.service.Stats().Saved == 1 }, 3*time.Second, 10*time.Millisecond)
	rows := f.logs.logSnapshot()
	require.Len(t, rows, 1)
	require.False(t, rows[0].AutoBanned)
	require.Equal(t, service.ContentModerationActionCyberPolicy, rows[0].Action)
	require.Equal(t, "pending", rows[0].EvidenceStatus)
	r, err := f.service.Get(context.Background(), rows[0].ID)
	require.NoError(t, err)
	require.NotNil(t, r.Payload)
	require.Contains(t, r.Payload.Input, visible)
	require.NotContains(t, r.Payload.Input, "confidential-fixture")
	require.Contains(t, r.Payload.Reason, "synthetic rejection")
	require.Empty(t, r.Ciphertext)
}

func TestCyberEvidenceHTTPGateway(t *testing.T) {
	for _, tc := range []struct {
		name, status                      string
		enabled, ready, recovered, reject bool
	}{
		{"captured", "pending", true, true, false, false},
		{"disabled", "disabled", false, true, false, false},
		{"no encryption", "encryption_unavailable", true, false, false, false},
		{"recovered input", "privacy_withheld", true, true, true, false},
		{"parent insert fails", "", true, true, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newAuditEvidenceFixture(t, tc.enabled, tc.ready, tc.reject)
			var requests atomic.Int32
			peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, err := io.ReadAll(r.Body)
				if err != nil || !strings.Contains(string(body), "visible HTTP turn") {
					t.Error("upstream did not receive the trigger")
				}
				requests.Add(1)
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusBadRequest)
				_, _ = io.WriteString(w, `{"error":{"code":"cyber_policy","message":"synthetic rejection"}}`)
			}))
			t.Cleanup(peer.Close)
			target, err := url.Parse(peer.URL)
			require.NoError(t, err)
			upstream := moderationLoopbackUpstream{&nativeImageRouteUpstream{target: target, client: peer.Client()}}
			account := service.Account{ID: 11, Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey, Status: service.StatusActive, Schedulable: true, Credentials: map[string]any{"api_key": "test-only", "base_url": "https://fixture.example"}}
			account.GroupIDs = []int64{3131}
			cfg := &config.Config{RunMode: config.RunModeSimple}
			cfg.Default.RateMultiplier = 1
			accountRepo := openAIImagesFailoverAccountRepo{accounts: []service.Account{account}}
			usage := &openAIWSUsageHandlerUsageLogRepoStub{created: make(chan *service.UsageLog, 2)}
			billing := service.NewBillingCacheService(nil, nil, nil, nil, nil, nil, cfg, nil)
			t.Cleanup(billing.Stop)
			gateway := service.NewOpenAIGatewayService(accountRepo, nil, usage, nil, nil, nil, nil, nil, cfg,
				nil, nil, service.NewBillingService(cfg, nil), nil, billing, upstream,
				&service.DeferredService{}, nil, nil, nil, nil, nil, nil, nil)
			t.Cleanup(gateway.CloseOpenAIWSPool)
			h := NewOpenAIGatewayHandler(gateway, service.NewConcurrencyService(nil), billing,
				service.NewAPIKeyService(nil, nil, nil, nil, nil, nil, cfg), nil, nil, nil, nil, cfg)
			h.contentModerationService = f.moderation
			ctx := context.Background()
			if tc.recovered {
				ctx = service.WithRecoveredContextPrivacy(ctx)
			}
			c, rec := newOpenAIResponsesFailoverTestContext(t, ctx)
			c.Request.Body = io.NopCloser(strings.NewReader(`{"model":"gpt-5.1","input":"visible HTTP turn token=confidential-fixture","stream":false}`))
			c.Request.ContentLength = -1
			h.Responses(c)
			require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
			require.EqualValues(t, 1, requests.Load())
			require.Eventually(t, func() bool { return f.logs.attempts.Load() == 1 }, 3*time.Second, 10*time.Millisecond)
			// Re-entering the error boundary on the same gin context must not create a second record.
			h.recordCyberPolicyIfMarked(c, nil, nil, nil, "gpt-5.1", true, nil, service.ChannelUsageFields{}, "")
			select {
			case entry := <-usage.created:
				require.Equal(t, service.RequestTypeCyberBlocked, entry.RequestType)
			case <-time.After(3 * time.Second):
				t.Fatal("missing cyber usage record")
			}
			if tc.status == "pending" {
				f.assertSaved(t, "visible HTTP turn")
				return
			}
			if !tc.reject {
				require.Eventually(t, func() bool { return len(f.logs.logSnapshot()) == 1 }, time.Second, time.Millisecond)
				row := f.logs.logSnapshot()[0]
				require.Equal(t, tc.status, row.EvidenceStatus)
				require.Empty(t, row.InputExcerpt)
				require.False(t, row.AutoBanned)
				if tc.recovered {
					require.NotContains(t, row.Error, "synthetic rejection")
				}
			}
			require.EqualValues(t, 0, f.service.Stats().Queued)
			require.EqualValues(t, 1, f.logs.attempts.Load())
		})
	}
}

func TestCyberEvidenceWebSocketGateway(t *testing.T) {
	f := newAuditEvidenceFixture(t, true, true, false)
	handled := make(chan struct{})
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := coderws.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
		defer cancel()
		_, body, err := conn.Read(ctx)
		if err != nil || !strings.Contains(string(body), "successful first turn") {
			t.Error("missing first turn")
			return
		}
		if err = conn.Write(ctx, coderws.MessageText, []byte(`{"type":"response.completed","response":{"id":"resp_ok","model":"gpt-5.1","usage":{"input_tokens":1,"output_tokens":1}}}`)); err != nil {
			t.Error(err)
			return
		}
		_, body, err = conn.Read(ctx)
		if err != nil || !strings.Contains(string(body), "visible WS turn") {
			t.Error("upstream did not receive the turn")
			return
		}
		err = conn.Write(ctx, coderws.MessageText, []byte(`{"type":"response.failed","response":{"id":"resp_audit_fixture","model":"gpt-5.1","error":{"code":"cyber_policy","message":"synthetic rejection"},"usage":{"input_tokens":11,"output_tokens":3}}}`))
		if err != nil {
			t.Error(err)
			return
		}
		select {
		case <-handled:
		case <-ctx.Done():
		}
	}))
	t.Cleanup(peer.Close)
	t.Cleanup(func() { close(handled) })
	h := newOpenAIWSPassthroughHandlerHarnessWithAudit(t, peer.URL, http.Header{"Session_id": []string{"fixture-session"}}, nil, nil, nil, func(h *OpenAIGatewayHandler) {
		h.contentModerationService = f.moderation
	})
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	err := h.clientConn.Write(ctx, coderws.MessageText, []byte(`{"type":"response.create","model":"gpt-5.1","input":"successful first turn"}`))
	require.NoError(t, err)
	_, first, err := h.clientConn.Read(ctx)
	require.NoError(t, err)
	require.Equal(t, "response.completed", gjson.GetBytes(first, "type").String())
	require.Zero(t, f.service.Stats().Queued)
	err = h.clientConn.Write(ctx, coderws.MessageText, []byte(`{"type":"response.create","model":"gpt-5.1","input":"visible WS turn token=confidential-fixture"}`))
	require.NoError(t, err)
	_, frame, err := h.clientConn.Read(ctx)
	require.NoError(t, err)
	require.Equal(t, "response.failed", gjson.GetBytes(frame, "type").String())
	f.assertSaved(t, "visible WS turn")
	record, err := f.service.Get(ctx, f.logs.logSnapshot()[0].ID)
	require.NoError(t, err)
	require.NotContains(t, record.Payload.Input, "successful first turn")
	require.Contains(t, f.logs.logSnapshot()[0].Error, "upstream_usage=in:11,out:3")
}

func TestCyberEvidenceKeepsClientPayloadBeforeGatewayRewrite(t *testing.T) {
	f := newAuditEvidenceFixture(t, true, true, false)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	service.MarkOpsCyberPolicy(c, service.CyberPolicyMark{Message: "synthetic rejection", UpstreamStatus: 200})
	h := &OpenAIGatewayHandler{contentModerationService: f.moderation}
	key := &service.APIKey{ID: 17, User: &service.User{ID: 42}}
	processed := []byte(`{"input":"gateway-rewritten-input"}`)
	client := []byte(`{"input":"original client-visible input token=confidential-fixture"}`)
	h.recordCyberPolicyIfMarkedWithIdentity(c, key, nil, nil, "gpt-5.1", true, processed, service.ChannelUsageFields{}, "", nil, client)
	f.assertSaved(t, "original client-visible input")
	record, err := f.service.Get(context.Background(), f.logs.logSnapshot()[0].ID)
	require.NoError(t, err)
	require.NotContains(t, record.Payload.Input, "gateway-rewritten-input")
}
