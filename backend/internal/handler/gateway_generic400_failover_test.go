//go:build unit

package handler

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	middleware "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

const generic400HandlerBody = `{"type":"error","error":{"type":"invalid_request_error","message":"The request could not be processed. Please check the request parameters."}}`

type generic400HandlerUpstream struct {
	service.HTTPUpstream
	client *http.Client
	target *url.URL
	mode   string
	cancel context.CancelFunc
	mu     sync.Mutex
	seen   []int64
}

func (u *generic400HandlerUpstream) DoWithTLS(req *http.Request, _ string, accountID int64, _ int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	u.mu.Lock()
	u.seen = append(u.seen, accountID)
	u.mu.Unlock()
	cloned := req.Clone(req.Context())
	target := *req.URL
	target.Scheme, target.Host = u.target.Scheme, u.target.Host
	cloned.URL = &target
	cloned.Header.Set("X-Fixture-Account", strconv.FormatInt(accountID, 10))
	response, err := u.client.Do(cloned)
	if err != nil {
		return nil, err
	}
	if accountID == 9801 && (u.mode == "cancel" || u.mode == "read_failure") {
		response.Body = &generic400HandlerFaultBody{ReadCloser: response.Body, mode: u.mode, cancel: u.cancel}
	}
	return response, nil
}

type generic400HandlerFaultBody struct {
	io.ReadCloser
	mode   string
	cancel context.CancelFunc
	once   sync.Once
}

func (b *generic400HandlerFaultBody) Read(p []byte) (int, error) {
	if b.mode != "read_failure" {
		return b.ReadCloser.Read(p)
	}
	n, _ := b.ReadCloser.Read(p)
	return n, io.ErrUnexpectedEOF
}

func (b *generic400HandlerFaultBody) Close() error {
	err := b.ReadCloser.Close()
	if b.mode == "cancel" {
		b.once.Do(b.cancel)
	}
	return err
}

type generic400HandlerRun struct {
	handler  *GatewayHandler
	upstream *generic400HandlerUpstream
	usage    *openAIWSUsageHandlerUsageLogRepoStub
	billing  *compatStreamUsageBillingRepo
	key      *service.APIKey
}

func newGeneric400HandlerRun(t *testing.T, mode string, stream bool, switches int) generic400HandlerRun {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/v1/messages", r.URL.Path)
		id, err := strconv.ParseInt(r.Header.Get("X-Fixture-Account"), 10, 64)
		require.NoError(t, err)
		require.Equal(t, fmt.Sprintf("fixture-key-%d", id), r.Header.Get("X-Api-Key"))
		payload, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		require.Contains(t, string(payload), "fixture prompt")
		w.Header().Set("X-Request-Id", fmt.Sprintf("generic400-up-%d", id))
		if mode == "all_fail" || id == 9801 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(400)
			_, _ = io.WriteString(w, generic400HandlerBody)
			return
		}
		if stream {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, compatStreamUsagePartialStream+compatStreamUsageCompletion)
		} else {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"id":"msg_generic400_success","type":"message","role":"assistant","model":"claude-sonnet-4-5","content":[{"type":"text","text":"success"}],"stop_reason":"end_turn","usage":{"input_tokens":12,"output_tokens":7}}`)
		}
	}))
	t.Cleanup(server.Close)
	target, err := url.Parse(server.URL)
	require.NoError(t, err)
	upstream := &generic400HandlerUpstream{client: server.Client(), target: target, mode: mode}
	return buildGeneric400HandlerRun(t, upstream, switches)
}

func buildGeneric400HandlerRun(t *testing.T, upstream *generic400HandlerUpstream, switches int) generic400HandlerRun {
	t.Helper()
	groupID := int64(9800)
	group := &service.Group{ID: groupID, Hydrated: true, Platform: service.PlatformAnthropic, Status: service.StatusActive, RateMultiplier: 1}
	accounts := make([]*service.Account, 0, 4)
	for i := 0; i < 4; i++ {
		id := int64(9801 + i)
		accounts = append(accounts, &service.Account{ID: id, Name: fmt.Sprintf("generic400-%d", id), Platform: service.PlatformAnthropic,
			Type: service.AccountTypeAPIKey, Status: service.StatusActive, Schedulable: true, Concurrency: 1, Priority: i,
			Credentials: map[string]any{"api_key": fmt.Sprintf("fixture-key-%d", id)}, AccountGroups: []service.AccountGroup{{AccountID: id, GroupID: groupID}}})
	}
	cfg := &config.Config{}
	cfg.Default.RateMultiplier = 1
	cfg.Gateway.FailoverOn400 = true
	usage := &openAIWSUsageHandlerUsageLogRepoStub{created: make(chan *service.UsageLog, 8)}
	billing := &compatStreamUsageBillingRepo{}
	billingCache := service.NewBillingCacheService(newHandlerInflightCache(100), nil, nil, nil, nil, nil, cfg, nil)
	t.Cleanup(billingCache.Stop)
	snapshot := service.NewSchedulerSnapshotService(&fakeSchedulerCache{accounts: accounts}, nil, nil, nil, nil)
	settings := service.NewSettingService(&contentModerationHandlerSettingRepo{values: map[string]string{}}, nil)
	gw := service.NewGatewayService(nil, &fakeGroupRepo{group: group}, usage, billing, nil, nil, nil, nil, cfg,
		snapshot, nil, service.NewBillingService(cfg, nil), service.NewRateLimitService(nil, nil, cfg, nil, nil), nil, nil, upstream,
		&service.DeferredService{}, nil, nil, nil, nil, settings, nil, nil, nil, nil, nil, nil)
	h := &GatewayHandler{gatewayService: gw, billingCacheService: billingCache, cfg: cfg, maxAccountSwitches: switches,
		concurrencyHelper: NewConcurrencyHelper(service.NewConcurrencyService(&fakeConcurrencyCache{}), SSEPingFormatClaude, 0)}
	key := &service.APIKey{ID: 9890, UserID: 9891, GroupID: &groupID, Group: group, User: &service.User{ID: 9891, Balance: 100}}
	return generic400HandlerRun{handler: h, upstream: upstream, usage: usage, billing: billing, key: key}
}

func (r generic400HandlerRun) call(ctx context.Context, stream bool) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	body := fmt.Sprintf(`{"model":"claude-sonnet-4-5","max_tokens":32,"stream":%t,"messages":[{"role":"user","content":"fixture prompt"}]}`, stream)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(body)).WithContext(ctx)
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set(string(middleware.ContextKeyAPIKey), r.key)
	c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: r.key.UserID})
	r.handler.Messages(c)
	return recorder
}

func TestGatewayGeneric400RealHTTPFailoverBillsOnlySuccessfulAccount(t *testing.T) {
	for _, stream := range []bool{false, true} {
		t.Run(fmt.Sprintf("stream=%t", stream), func(t *testing.T) {
			run := newGeneric400HandlerRun(t, "success", stream, 1)
			recorder := run.call(t.Context(), stream)
			require.Equal(t, []int64{9801, 9802}, run.upstream.seen, "原预算允许换到第二账号，禁止同账号额外提交")
			require.Equal(t, 200, recorder.Code, recorder.Body.String())
			require.NotContains(t, recorder.Body.String(), "The request could not be processed")
			if stream {
				require.Contains(t, recorder.Body.String(), "message_stop")
			} else {
				require.Contains(t, recorder.Body.String(), "success")
			}
			run.billing.mu.Lock()
			defer run.billing.mu.Unlock()
			require.Len(t, run.billing.commands, 1)
			command := run.billing.commands[0]
			require.Equal(t, int64(9802), command.AccountID)
			require.Equal(t, 12, command.InputTokens)
			require.Equal(t, 7, command.OutputTokens)
			require.Len(t, run.usage.created, 1)
			require.Equal(t, int64(9802), (<-run.usage.created).AccountID)
		})
	}
}

func TestGatewayGeneric400RealHTTPRespectsConfiguredSwitchBudget(t *testing.T) {
	for _, switches := range []int{1, 2} {
		t.Run(fmt.Sprintf("switches=%d", switches), func(t *testing.T) {
			run := newGeneric400HandlerRun(t, "all_fail", false, switches)
			recorder := run.call(t.Context(), false)
			require.Len(t, run.upstream.seen, switches+1)
			for i, id := range run.upstream.seen {
				require.Equal(t, int64(9801+i), id)
			}
			require.GreaterOrEqual(t, recorder.Code, 400)
			require.Empty(t, run.billing.commands, "失败尝试没有成功usage不能收费")
			require.Empty(t, run.usage.created)
		})
	}
}

func TestGatewayGeneric400RealHTTPDoesNotReplayAfterCancellationOrReadFailure(t *testing.T) {
	for _, mode := range []string{"cancel", "read_failure"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			run := newGeneric400HandlerRun(t, mode, false, 2)
			run.upstream.cancel = cancel
			_ = run.call(ctx, false)
			require.Equal(t, []int64{9801}, run.upstream.seen, "不完整错误证据或客户端取消不得触发新提交")
			if mode == "cancel" {
				require.True(t, errors.Is(ctx.Err(), context.Canceled))
			}
			require.Empty(t, run.billing.commands)
			require.Empty(t, run.usage.created)
		})
	}
}
