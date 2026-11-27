//go:build unit

package service

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type videoLoopbackUpstream struct {
	HTTPUpstream
	client *http.Client
}

type videoAdmissionChangeRepo struct {
	AccountRepository
	latest *Account
}

func (r videoAdmissionChangeRepo) GetOpenAITurnAdmission(context.Context, int64) (*Account, *Account, error) {
	return r.latest, nil, nil
}

func (u videoLoopbackUpstream) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	client := *u.client
	if HTTPUpstreamRedirectsDisabled(req.Context()) {
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	}
	return client.Do(req)
}

func videoTransportContext(method, path string, body []byte) (*gin.Context, *httptest.ResponseRecorder) {
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(method, path, bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	return c, recorder
}

func videoTransportAccount(base string) *Account {
	return &Account{ID: 31, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true,
		Credentials: map[string]any{"base_url": base, "api_key": "fixture-video-key", "openai_capabilities": []string{"videos"}, "model_mapping": map[string]any{"video-public": "video-provider"}}}
}

func TestOpenAIVideoActualHTTPCreateAndStatus(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var calls atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		require.Equal(t, "Bearer fixture-video-key", r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/prefix/v1/videos":
			body, err := io.ReadAll(r.Body)
			require.NoError(t, err)
			require.Equal(t, "video-provider", gjson.GetBytes(body, "model").String())
			require.Equal(t, int64(30), gjson.GetBytes(body, "seconds").Int())
			require.Equal(t, "9007199254740993", gjson.GetBytes(body, "opaque").Raw)
			_, _ = io.WriteString(w, `{"id":"upstream-task","status":"completed","url":"https://cdn.example.invalid/video.mp4","counter":9007199254740993}`)
		case r.Method == http.MethodGet && r.URL.Path == "/prefix/v1/videos/upstream-task":
			_, _ = io.WriteString(w, `{"id":"upstream-task","status":"completed","metadata":{"url":"https://cdn.example.invalid/video.mp4"}}`)
		default:
			w.WriteHeader(http.StatusNotImplemented)
		}
	}))
	defer server.Close()
	svc := &OpenAIGatewayService{httpUpstream: videoLoopbackUpstream{client: server.Client()}}
	account := videoTransportAccount(server.URL + "/prefix/v1")
	body := []byte(`{"model":"video-public","seconds":30,"prompt":"waves","opaque":9007199254740993}`)
	info, err := ParseOpenAIVideoRequest("application/json", body)
	require.NoError(t, err)
	c, rec := videoTransportContext(http.MethodPost, "/v1/videos", body)
	result, creation, err := svc.ForwardOpenAIVideo(context.Background(), c, account, OpenAIVideoEndpointCreate, "", "", body, "application/json", info)
	require.NoError(t, err)
	require.NotNil(t, creation)
	require.Empty(t, rec.Body.String(), "task response must wait until ownership and tariff are saved")
	require.True(t, IsOpenAIVideoTaskID(result.ResponseID))
	require.Equal(t, "upstream-task", creation.UpstreamTaskID)
	require.NotEmpty(t, creation.ConnectionFingerprint)
	creation.WriteResponse()
	require.Equal(t, "queued", gjson.Get(rec.Body.String(), "status").String())
	require.NotContains(t, rec.Body.String(), "cdn.example.invalid")
	require.Contains(t, rec.Body.String(), "9007199254740993")
	c, rec = videoTransportContext(http.MethodGet, "/v1/videos/"+result.ResponseID, nil)
	completed, _, err := svc.ForwardOpenAIVideo(context.Background(), c, account, OpenAIVideoEndpointStatus, result.ResponseID, creation.UpstreamTaskID, nil, "", info)
	require.NoError(t, err)
	require.Equal(t, 1, completed.VideoCount)
	require.NotContains(t, rec.Body.String(), "cdn.example.invalid")
	require.Equal(t, int32(2), calls.Load())
}

func TestOpenAIVideoCanceledAcceptedPOSTIsNotReplayed(t *testing.T) {
	var calls atomic.Int32
	started := make(chan struct{})
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		if calls.Add(1) == 1 {
			close(started)
		}
		<-r.Context().Done()
	}))
	defer server.Close()
	svc := &OpenAIGatewayService{httpUpstream: videoLoopbackUpstream{client: server.Client()}}
	body := []byte(`{"model":"video-public","seconds":5}`)
	info, err := ParseOpenAIVideoRequest("application/json", body)
	require.NoError(t, err)
	c, _ := videoTransportContext(http.MethodPost, "/v1/videos", body)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, creation, forwardErr := svc.ForwardOpenAIVideo(ctx, c, videoTransportAccount(server.URL), OpenAIVideoEndpointCreate, "", "", body, "application/json", info)
		if creation != nil {
			done <- io.ErrUnexpectedEOF
			return
		}
		done <- forwardErr
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("upstream POST did not run")
	}
	cancel()
	select {
	case err := <-done:
		require.Error(t, err)
	case <-time.After(3 * time.Second):
		t.Fatal("canceled POST did not stop")
	}
	require.Equal(t, int32(1), calls.Load())
}

func TestOpenAIVideoTransportErrorsAndForeignTask(t *testing.T) {
	for _, tc := range []struct {
		response   string
		status     int
		wantStatus int
	}{
		{`{"error":{"code":"quota_exhausted"}}`, 429, 429},
		{`{"id":"foreign-task","status":"completed"}`, 200, 200},
		{`<html>bad gateway</html>`, 502, 502},
	} {
		var calls atomic.Int32
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			w.WriteHeader(tc.status)
			_, _ = io.WriteString(w, tc.response)
		}))
		svc := &OpenAIGatewayService{httpUpstream: videoLoopbackUpstream{client: server.Client()}}
		c, _ := videoTransportContext(http.MethodGet, "/v1/videos/video_proxy_fixture", nil)
		_, _, err := svc.ForwardOpenAIVideo(context.Background(), c, videoTransportAccount(server.URL), OpenAIVideoEndpointStatus, "video_proxy_fixture", "owned-task", nil, "", GrokMediaRequestInfo{})
		require.Error(t, err)
		require.Equal(t, int32(1), calls.Load())
		server.Close()
	}
}

func TestOpenAIVideoErrorsNeverExposeProviderCredentials(t *testing.T) {
	for _, body := range []string{
		`{"error":{"message":"Incorrect API key provided: fixture-video-key","code":"fixture-video-key"}}`,
		`<html>Debug provider credential fixture-video-key at https://upstream.invalid/private</html>`,
	} {
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, body)
		}))
		svc := &OpenAIGatewayService{httpUpstream: videoLoopbackUpstream{client: server.Client()}}
		c, rec := videoTransportContext(http.MethodGet, "/v1/videos/video_proxy_fixture", nil)
		_, _, err := svc.ForwardOpenAIVideo(context.Background(), c, videoTransportAccount(server.URL), OpenAIVideoEndpointStatus, "video_proxy_fixture", "owned-task", nil, "", GrokMediaRequestInfo{})
		require.Error(t, err)
		require.Equal(t, http.StatusUnauthorized, rec.Code)
		require.NotContains(t, rec.Body.String(), "fixture-video-key")
		require.NotContains(t, rec.Body.String(), "<html>")
		require.NotContains(t, rec.Body.String(), "upstream.invalid")
		require.True(t, gjson.Valid(rec.Body.String()))
		server.Close()
	}
}

func TestVideoTariffRejectsMissingOrTokenPriceAndFreezesValue(t *testing.T) {
	svc := newOpenAIRecordUsageServiceWithBillingRepoForTest(nil, &mediaSettlementRepo{}, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{}, nil)
	svc.resolver = NewModelPricingResolver(nil, svc.billingService)
	gid := int64(1)
	price := .25
	key := &APIKey{GroupID: &gid, Group: &Group{ID: gid, RateMultiplier: .5}, User: &User{ID: 1}}
	_, err := svc.QuoteOpenAIVideo(context.Background(), key, "sora", "720p")
	require.Error(t, err)
	key.Group.ModelPricing = []ChannelModelPricing{{Models: []string{"sora"}, BillingMode: BillingModeToken, InputPrice: &price}}
	_, err = svc.QuoteOpenAIVideo(context.Background(), key, "sora", "720p")
	require.Error(t, err)
	key.Group.ModelPricing[0] = ChannelModelPricing{Models: []string{"sora"}, BillingMode: BillingModeVideo, PerRequestPrice: &price}
	quote, err := svc.QuoteOpenAIVideo(context.Background(), key, "sora", "720p")
	require.NoError(t, err)
	account := videoTransportAccount("https://example.invalid")
	require.NoError(t, svc.FreezeVideoTariffMultiplier(context.Background(), key, account, quote))
	price = 9
	key.Group.RateMultiplier = 9
	encoded, err := json.Marshal(quote)
	require.NoError(t, err)
	var restored VideoTariffSnapshot
	require.NoError(t, json.Unmarshal(encoded, &restored))
	cost, err := restored.CompletionCost(30)
	require.NoError(t, err)
	require.Equal(t, 7.5, cost)
	require.Equal(t, .5, *restored.RateMultiplier)
	_, err = restored.CompletionCost(-1)
	require.Error(t, err)
	restored.Mode = BillingModePerRequest
	cost, err = restored.CompletionCost(30)
	require.NoError(t, err)
	require.Equal(t, .25, cost)
	require.False(t, strings.Contains(string(encoded), "api_key"))
}

func TestOpenAIVideoRechecksBindingAfterAuthoritativeRead(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.WriteHeader(http.StatusNotImplemented) }))
	defer server.Close()
	selected := videoTransportAccount(server.URL)
	latest := *selected
	latest.Credentials = map[string]any{}
	for key, value := range selected.Credentials {
		latest.Credentials[key] = value
	}
	latest.Credentials["api_key"] = "rotated-during-admission"
	svc := &OpenAIGatewayService{accountRepo: videoAdmissionChangeRepo{latest: &latest}, httpUpstream: videoLoopbackUpstream{client: server.Client()}, requireLatestTurnAdmission: true}
	c, _ := videoTransportContext(http.MethodGet, "/v1/videos/video_proxy_fixture", nil)
	ctx := WithOpenAIVideoBinding(context.Background(), OpenAIVideoAccountFingerprint(selected))
	_, _, err := svc.ForwardOpenAIVideo(ctx, c, selected, OpenAIVideoEndpointStatus, "video_proxy_fixture", "old-provider-task", nil, "", GrokMediaRequestInfo{})
	require.Error(t, err)
	require.Contains(t, err.Error(), "connection changed")
	require.Zero(t, calls.Load(), "latest credential must not receive a task owned by the old credential")
}
