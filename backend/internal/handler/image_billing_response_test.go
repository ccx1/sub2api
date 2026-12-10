//go:build unit

package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestImageBillingPayloadPreservesRawUsage(t *testing.T) {
	r := service.ImageBillingReceipt{Settled: true, ActualCost: .0201, BillingMode: "image", ImageCount: 2}
	for _, raw := range []string{`{"data":[{"url":"https://example.invalid/image"}],"usage":{"input_tokens":9,"output_tokens":1200}}`, `{"data":[{"b64_json":"fixture"}]}`, `{"data":[],"usage":{"input_tokens":0,"output_tokens":0}}`} {
		b, err := imageEquivalentPayload([]byte(raw), r, true)
		require.NoError(t, err)
		var x map[string]any
		require.NoError(t, json.Unmarshal(b, &x))
		u := x["usage"].(map[string]any)
		require.Equal(t, float64(0), u["input_tokens"])
		require.Equal(t, float64(2010000), u["output_tokens"])
		require.Equal(t, "image", x["billing"].(map[string]any)["billing_mode"])
		if strings.Contains(raw, `"usage"`) {
			require.Contains(t, x, "upstream_usage")
		}
	}
}
func TestImageBillingStreamChargesOnlyFinalImageEvent(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	w, err := newImageBillingResponse(c.Writer, true)
	require.NoError(t, err)
	defer w.close()
	raw := "event: image_generation.completed\ndata: {\"type\":\"image_generation.completed\",\"b64_json\":\"first\",\"usage\":{\"output_tokens\":100}}\n\nevent: image_generation.completed\ndata: {\"type\":\"image_generation.completed\",\"b64_json\":\"second\",\"usage\":{\"output_tokens\":200}}\n\ndata: [DONE]\n\n"
	_, err = w.WriteString(raw)
	require.NoError(t, err)
	w.Flush()
	require.NotContains(t, rec.Body.String(), "first")
	require.NoError(t, w.settle(service.ImageBillingReceipt{Settled: true, ActualCost: .02, BillingMode: "image", ImageCount: 2}))
	require.Equal(t, 1, strings.Count(rec.Body.String(), `"usage":`))
	require.Equal(t, 2, strings.Count(rec.Body.String(), `"upstream_usage":`))
	require.Contains(t, rec.Body.String(), `"output_tokens":2000000`)
	require.Contains(t, rec.Body.String(), "[DONE]")
}
func TestImageBillingUnsettledResponseNeverExposesImage(t *testing.T) {
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	w, err := newImageBillingResponse(c.Writer, false)
	require.NoError(t, err)
	defer w.close()
	_, err = w.WriteString(`{"data":[{"b64_json":"secret-result"}]}`)
	require.NoError(t, err)
	require.Error(t, w.settle(service.ImageBillingReceipt{ActualCost: .01}))
	w.errorResponse("image_billing_unavailable", "not settled")
	w.passthrough()
	require.NotContains(t, rec.Body.String(), "secret-result")
	require.Equal(t, 503, rec.Code)
}

func TestImageBillingEarlyReturnCannotLeakUnsettledSuccess(t *testing.T) {
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	w, err := newImageBillingResponse(c.Writer, false)
	require.NoError(t, err)
	defer w.close()
	_, err = w.WriteString(`{"data":[{"b64_json":"unsettled-image"}]}`)
	require.NoError(t, err)
	w.passthrough()
	require.Equal(t, 503, rec.Code)
	require.NotContains(t, rec.Body.String(), "unsettled-image")
}

func TestImageBillingMultilineSSEReplacesUsageOnce(t *testing.T) {
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	w, err := newImageBillingResponse(c.Writer, true)
	require.NoError(t, err)
	defer w.close()
	_, err = w.WriteString("event: image_generation.completed\ndata: {\"type\":\"image_generation.completed\",\n" + "data: \"b64_json\":\"image\",\"usage\":{\"output_tokens\":100},\"billing\":{\"actual_cost\":999}}\n\n")
	require.NoError(t, err)
	require.NoError(t, w.settle(service.ImageBillingReceipt{Settled: true, ActualCost: .01, BillingMode: "token", ImageCount: 1}))
	require.Equal(t, 1, strings.Count(rec.Body.String(), `"usage":`))
	require.Contains(t, rec.Body.String(), `"output_tokens":1000000`)
	require.NotContains(t, rec.Body.String(), "999")
}

type imageSettlementHTTPRepo struct {
	service.UsageBillingRepository
	mu           sync.Mutex
	lastCmd      *service.UsageBillingCommand
	settlement   int
	failure      error
	noReceipt    bool
	fingerprints map[string]string
	receipts     map[string]json.RawMessage
}

func (r *imageSettlementHTTPRepo) GetSettlementReceipt(_ context.Context, requestID string, keyID int64) (json.RawMessage, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append(json.RawMessage(nil), r.receipts[fmt.Sprintf("%d:%s", keyID, requestID)]...), nil
}

func (r *imageSettlementHTTPRepo) Apply(_ context.Context, cmd *service.UsageBillingCommand) (*service.UsageBillingApplyResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.failure != nil {
		return nil, r.failure
	}
	if r.fingerprints == nil {
		r.fingerprints = map[string]string{}
		r.receipts = map[string]json.RawMessage{}
	}
	key := fmt.Sprintf("%d:%s", cmd.APIKeyID, cmd.RequestID)
	if previous, exists := r.fingerprints[key]; exists {
		if previous != cmd.RequestFingerprint {
			return nil, service.ErrUsageBillingRequestConflict
		}
		return &service.UsageBillingApplyResult{Applied: false, SettlementReceipt: append(json.RawMessage(nil), r.receipts[key]...)}, nil
	}
	r.settlement++
	r.lastCmd = cmd
	r.fingerprints[key] = cmd.RequestFingerprint
	r.receipts[key] = append(json.RawMessage(nil), cmd.SettlementReceipt...)
	result := &service.UsageBillingApplyResult{Applied: true, SettlementReceipt: append(json.RawMessage(nil), cmd.SettlementReceipt...)}
	if r.noReceipt {
		result.SettlementReceipt = nil
	}
	return result, nil
}

type imageSettlementUsageRepo struct {
	service.UsageLogRepository
	mu      sync.Mutex
	lastLog *service.UsageLog
}

func (r *imageSettlementUsageRepo) CreateBestEffort(_ context.Context, log *service.UsageLog) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lastLog = log
	return nil
}

type imageSettlementUserRepo struct {
	service.UserRepository
	user *service.User
}

func (r imageSettlementUserRepo) GetByID(context.Context, int64) (*service.User, error) {
	return r.user, nil
}

func runImageSettlementHTTP(t *testing.T, contentType, body string) *httptest.ResponseRecorder {
	return runImageSettlementHTTPWithCount(t, contentType, body, 1)
}

func runImageSettlementHTTPWithCount(t *testing.T, contentType, body string, count int, overrides ...*imageSettlementHTTPRepo) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	cfg := &config.Config{RunMode: config.RunModeStandard}
	groupID := int64(31)
	price := .01
	user := &service.User{ID: 10, Balance: 100, Status: service.StatusActive}
	group := &service.Group{
		ID: groupID, Platform: service.PlatformOpenAI, RateMultiplier: 1, AllowImageGeneration: true,
		ModelPricing: []service.ChannelModelPricing{{
			Models: []string{"gpt-image-2"}, BillingMode: service.BillingModeToken,
			InputPrice: new(float64), OutputPrice: new(float64), ImageMinimumCharge: &price,
		}},
	}
	key := &service.APIKey{ID: 20, UserID: user.ID, User: user, GroupID: &groupID, Group: group, Quota: 100}
	upstreamCalls := 0
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamCalls++
		require.Equal(t, "/v1/images/generations", r.URL.Path)
		require.Equal(t, "Bearer fixture", r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("X-Request-Id", "image-settlement-http")
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(server.Close)
	account := service.Account{ID: 30, Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey,
		Status: service.StatusActive, Schedulable: true, GroupIDs: []int64{groupID},
		Credentials: map[string]any{"api_key": "fixture", "base_url": server.URL}}
	accounts := openAIImagesFailoverAccountRepo{accounts: []service.Account{account}}
	users := imageSettlementUserRepo{user: user}
	billing := &imageSettlementHTTPRepo{}
	if len(overrides) > 0 {
		billing = overrides[0]
	}
	usage := &imageSettlementUsageRepo{}
	upstream := videoHandlerHTTP{client: server.Client()}
	cache := service.NewBillingCacheService(nil, users, nil, nil, nil, nil, cfg, nil)
	t.Cleanup(cache.Stop)
	pricing := service.NewBillingService(cfg, nil)
	gateway := service.NewOpenAIGatewayService(accounts, nil, usage, billing, users, nil, nil, nil, cfg,
		nil, nil, pricing, nil, cache, upstream, &service.DeferredService{}, nil, nil, service.NewModelPricingResolver(nil, pricing), nil, nil, nil, nil)
	h := NewOpenAIGatewayHandler(gateway, service.NewConcurrencyService(nil), cache,
		service.NewAPIKeyService(nil, nil, nil, nil, nil, nil, cfg), nil, nil, nil, nil, cfg)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/images/generations",
		strings.NewReader(`{"model":"gpt-image-2","prompt":"fixture","stream":true}`))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Request.Header.Set("X-Image-Usage", "billing")
	c.Set(string(middleware.ContextKeyAPIKey), key)
	c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: user.ID})
	h.Images(c)
	if billing.failure != nil || billing.noReceipt {
		require.Equal(t, 1, upstreamCalls)
		require.NotContains(t, rec.Body.String(), "b64_json")
		require.NotContains(t, rec.Body.String(), "billing_equivalent")
		require.Contains(t, rec.Body.String(), "do not automatically retry")
		return rec
	}
	require.Equal(t, 1, upstreamCalls)
	if count == 0 {
		require.Zero(t, billing.settlement, "未完成图片不得生成成功结算")
		require.Nil(t, billing.lastCmd)
		require.Nil(t, usage.lastLog)
		return rec
	}
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, 1, billing.settlement)
	require.Equal(t, .01*float64(count), billing.lastCmd.BalanceCost)
	require.Equal(t, .01*float64(count), billing.lastCmd.APIKeyQuotaCost)
	require.Equal(t, count, usage.lastLog.ImageCount)
	return rec
}

func TestImageBillingActualHandlerRequiresCanonicalCommit(t *testing.T) {
	for _, repo := range []*imageSettlementHTTPRepo{{failure: fmt.Errorf("injected rollback")}, {noReceipt: true}} {
		rec := runImageSettlementHTTPWithCount(t, "application/json", `{"data":[{"b64_json":"private-generated-image"}],"usage":{"input_tokens":0,"output_tokens":0}}`, 1, repo)
		require.Equal(t, http.StatusServiceUnavailable, rec.Code, rec.Body.String())
		require.NotContains(t, rec.Body.String(), "private-generated-image")
	}
}

func imageBillingSSEPayloads(t *testing.T, body string) []gjson.Result {
	t.Helper()
	var payloads []gjson.Result
	for _, block := range strings.Split(body, "\n\n") {
		for _, line := range strings.Split(block, "\n") {
			if data, ok := strings.CutPrefix(line, "data: "); ok {
				require.True(t, gjson.Valid(data), data)
				payloads = append(payloads, gjson.Parse(data))
			}
		}
	}
	return payloads
}

func TestImageBillingResponsesCompletedImageEvents(t *testing.T) {
	const item = `{"type":"image_generation_call","id":"image-1","result":"ZmluYWw="}`
	itemDone := `data: {"type":"response.output_item.done","item":` + item + `,"usage":{"output_tokens":100}}` + "\n\n"
	for _, kind := range []string{"response.completed", "response.done", "response.output_item.done"} {
		for _, itemFirst := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/item_first=%t", kind, itemFirst), func(t *testing.T) {
				body := ""
				if itemFirst {
					body = itemDone
				}
				if kind == "response.output_item.done" {
					body += itemDone
				} else {
					body += fmt.Sprintf("data: {\"type\":%q,\"response\":{\"output\":[%s]},\"usage\":{\"output_tokens\":100}}\n\n", kind, item)
				}
				completedIndex := 0
				if itemFirst {
					completedIndex = 1
				}
				// Neither an empty Responses terminal nor a partial with bytes
				// may take the completed image's authoritative request usage.
				body += "data: {\"type\":\"response.completed\",\"response\":{\"output\":[]}}\n\n"
				body += "data: {\"type\":\"image_generation.partial_image\",\"b64_json\":\"unfinished\"}\n\n"
				rec := runImageSettlementHTTP(t, "text/event-stream", body)
				payloads := imageBillingSSEPayloads(t, rec.Body.String())
				require.Len(t, payloads, completedIndex+3)
				var usages int
				for i, payload := range payloads {
					if i == completedIndex {
						require.Equal(t, kind, payload.Get("type").String())
						imagePath := "response.output.0.result"
						if kind == "response.output_item.done" {
							imagePath = "item.result"
						}
						require.Equal(t, "ZmluYWw=", payload.Get(imagePath).String())
						require.EqualValues(t, 1_000_000, payload.Get("usage.output_tokens").Int())
						require.Equal(t, .01, payload.Get("billing.actual_cost").Float())
						require.EqualValues(t, 100, payload.Get("upstream_usage.output_tokens").Int())
					} else {
						require.False(t, payload.Get("usage").Exists())
						require.False(t, payload.Get("billing").Exists())
					}
					if payload.Get("usage").Exists() {
						usages++
					}
				}
				require.Equal(t, 1, usages)
				require.Equal(t, "unfinished", payloads[len(payloads)-1].Get("b64_json").String())
			})
		}
	}
}

func TestImageBillingResponsesWithoutCompletedImage(t *testing.T) {
	for _, raw := range []string{
		`{"type":"response.completed","response":{"output":[]}}`,
		`{"type":"response.done","response":{"output":[{"type":"message","content":[]}]}}`,
		`{"type":"response.completed","response":{"output":[{"type":"image_generation_call","partial_image_index":0,"result":"unfinished"}]}}`,
		`{"type":"image_generation.partial_image","b64_json":"unfinished"}`,
	} {
		t.Run(gjson.Get(raw, "type").String()+"/"+raw, func(t *testing.T) {
			rec := runImageSettlementHTTPWithCount(t, "text/event-stream", "data: "+raw+"\n\n", 0)
			payloads := imageBillingSSEPayloads(t, rec.Body.String())
			require.Len(t, payloads, 1)
			require.Equal(t, "image_usage_unavailable", payloads[0].Get("error.code").String())
			require.False(t, payloads[0].Get("usage").Exists())
			require.False(t, payloads[0].Get("billing").Exists())
			require.NotContains(t, rec.Body.String(), "unfinished")
		})
	}
}

func TestImageBillingStreamRejectedWithoutSettlement(t *testing.T) {
	body := "data: {\"type\":\"error\",\"error\":{\"type\":\"image_generation_user_error\",\"code\":\"content_policy_violation\",\"message\":\"Rejected by the safety system\"}}\n\n"
	rec := runImageSettlementHTTPWithCount(t, "text/event-stream", body, 0)
	payloads := imageBillingSSEPayloads(t, rec.Body.String())
	require.Len(t, payloads, 1)
	require.Equal(t, "content_policy_violation", payloads[0].Get("error.code").String())
	require.Equal(t, "image_generation_user_error", payloads[0].Get("error.type").String())
	require.Equal(t, "Rejected by the safety system", payloads[0].Get("error.message").String())
	require.NotContains(t, rec.Body.String(), "image_billing_unavailable")
	require.False(t, payloads[0].Get("usage").Exists())
	require.False(t, payloads[0].Get("billing").Exists())
}

func TestImageBillingJSONRejectedWithoutSettlement(t *testing.T) {
	for _, body := range []string{
		`{"error":{"type":"image_generation_user_error","code":"content_policy_violation","message":"Rejected"}}`,
		`{"data":[]}`,
	} {
		rec := runImageSettlementHTTPWithCount(t, "application/json", body, 0)
		require.GreaterOrEqual(t, rec.Code, 400)
		require.True(t, json.Valid(rec.Body.Bytes()))
		require.NotContains(t, rec.Body.String(), "image_billing_unavailable")
		require.NotContains(t, rec.Body.String(), `"usage"`)
	}
}

func TestImageBillingStreamPartialImageThenRejection(t *testing.T) {
	body := "data: {\"type\":\"image_generation.completed\",\"b64_json\":\"ZmluYWw=\"}\n\n" +
		"data: {\"type\":\"error\",\"error\":{\"type\":\"image_generation_user_error\",\"code\":\"content_policy_violation\",\"message\":\"Rejected\"}}\n\n"
	rec := runImageSettlementHTTP(t, "text/event-stream", body)
	payloads := imageBillingSSEPayloads(t, rec.Body.String())
	require.Len(t, payloads, 2)
	require.Equal(t, .01, payloads[0].Get("billing.actual_cost").Float())
	require.Equal(t, "content_policy_violation", payloads[1].Get("error.code").String())
	require.False(t, payloads[1].Get("usage").Exists())
}

func TestImageBillingStreamJSONFallback(t *testing.T) {
	for _, contentType := range []string{"application/json", "text/event-stream"} {
		t.Run(contentType, func(t *testing.T) {
			rec := runImageSettlementHTTP(t, contentType, `{"created":1710000009,"data":[{"b64_json":"ZmluYWw="}],"usage":{"input_tokens":10,"output_tokens":18}}`)
			require.Equal(t, "application/json", rec.Result().Header.Get("Content-Type"))
			require.True(t, json.Valid(rec.Body.Bytes()), rec.Body.String())
			result := gjson.ParseBytes(rec.Body.Bytes())
			require.Equal(t, "ZmluYWw=", result.Get("data.0.b64_json").String())
			require.EqualValues(t, 1_000_000, result.Get("usage.output_tokens").Int())
			require.EqualValues(t, 18, result.Get("upstream_usage.output_tokens").Int())
			require.Equal(t, .01, result.Get("billing.actual_cost").Float())
		})
	}
}

func TestImageBillingJSONFallbackIgnoresKeepaliveComments(t *testing.T) {
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	w, err := newImageBillingResponse(c.Writer, true)
	require.NoError(t, err)
	defer w.close()
	w.Header().Set("Content-Type", "text/event-stream")
	for _, part := range []string{":\n\n", "{\n", ":\n\n", `"data":[{"b64_json":"ZmluYWw="}]`, "\n}", ":\n\n"} {
		_, err = w.WriteString(part)
		require.NoError(t, err)
		w.Flush()
		require.Empty(t, rec.Body.String(), "no SSE header or comment may precede JSON delivery")
		require.False(t, w.ResponseWriter.Written())
	}
	require.NoError(t, w.settle(service.ImageBillingReceipt{Settled: true, ActualCost: .01, ImageCount: 1}))
	require.Equal(t, "application/json", rec.Result().Header.Get("Content-Type"))
	require.True(t, json.Valid(rec.Body.Bytes()), rec.Body.String())
	require.Equal(t, "ZmluYWw=", gjson.Get(rec.Body.String(), "data.0.b64_json").String())
	require.EqualValues(t, 1_000_000, gjson.Get(rec.Body.String(), "usage.output_tokens").Int())
}

func TestImageBillingUsageRemainsOnCompletedAfterPartial(t *testing.T) {
	rec := runImageSettlementHTTP(t, "text/event-stream",
		"event: image_generation.completed\ndata: {\"type\":\"image_generation.completed\",\"b64_json\":\"first\",\"usage\":{\"output_tokens\":100}}\n\n"+
			"event: image_generation.partial_image\ndata: {\"type\":\"image_generation.partial_image\",\"partial_image_index\":0,\"b64_json\":\"unfinished-second\"}\n\n"+
			"event: error\ndata: {\"error\":{\"message\":\"second image failed\"}}\n\n")
	require.Equal(t, "text/event-stream", rec.Result().Header.Get("Content-Type"))
	var names []string
	var payloads []gjson.Result
	for _, block := range strings.Split(strings.TrimSpace(rec.Body.String()), "\n\n") {
		name, data, ok := strings.Cut(block, "\ndata: ")
		if !ok {
			continue
		}
		names = append(names, strings.TrimPrefix(name, "event: "))
		require.True(t, gjson.Valid(data), data)
		payloads = append(payloads, gjson.Parse(data))
	}
	require.Equal(t, []string{"image_generation.completed", "image_generation.partial_image", "error"}, names)
	require.Equal(t, "first", payloads[0].Get("b64_json").String())
	require.EqualValues(t, 1_000_000, payloads[0].Get("usage.output_tokens").Int())
	require.EqualValues(t, 100, payloads[0].Get("upstream_usage.output_tokens").Int())
	require.Equal(t, .01, payloads[0].Get("billing.actual_cost").Float())
	require.Equal(t, "unfinished-second", payloads[1].Get("b64_json").String())
	require.Equal(t, "second image failed", payloads[2].Get("error.message").String())
	for _, event := range payloads[1:] {
		require.False(t, event.Get("usage").Exists())
		require.False(t, event.Get("billing").Exists())
	}
}
