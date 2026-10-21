package service

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestOpenAICPSImagesUsesNativeRawJSONAndPreservesProxy(t *testing.T) {
	for _, endpoint := range []string{openAIImagesGenerationsEndpoint, openAIImagesEditsEndpoint} {
		t.Run(endpoint, func(t *testing.T) {
			body := []byte(` {"model":"gpt-image-2","prompt":"draw","future":{"keep":1}} `)
			s, u, a, c, w := cpsHTTPFixture(t, body, "")
			a.Proxy = &Proxy{ID: 9, Protocol: "http", Host: "own-egress", Port: 8080}
			a.ProxyID = &a.Proxy.ID
			u.resp.Header.Set("Content-Type", "application/json")
			response := ` {"created":123,"data":[{"b64_json":"AA=="}],"usage":{"input_tokens":4,"output_tokens":8},"future":"keep"} `
			u.resp.Body = io.NopCloser(strings.NewReader(response))
			c.Request.Header.Set("x-codex-image-turn-id", "image-turn")
			parsed := &OpenAIImagesRequest{Endpoint: endpoint, ContentType: "application/json", Model: "gpt-image-2", N: 1, Size: "1024x1024", SizeTier: "1K"}
			result, err := s.ForwardImages(context.Background(), c, a, body, parsed, "")
			require.NoError(t, err)
			require.Equal(t, response, w.Body.String())
			require.Equal(t, body, u.lastBody)
			require.Equal(t, "https://chatgpt.com/backend-api/codex"+strings.TrimPrefix(endpoint, "/v1"), u.lastReq.URL.String())
			require.Empty(t, u.lastReq.Header.Get("Content-Encoding"))
			require.Equal(t, "image-turn", u.lastReq.Header.Get("x-codex-image-turn-id"))
			require.True(t, openAICPSBypassed(u.lastReq.Context()))
			require.True(t, AstraTicketBorrowingDisabled(u.lastReq.Context()))
			require.Equal(t, 1, result.ImageCount)
			require.Equal(t, "gpt-image-2", result.BillingModel)
			require.Equal(t, 8, result.Usage.OutputTokens)
			require.Equal(t, "http://own-egress:8080", a.Proxy.URL())
		})
	}
}

func TestOpenAICPSImagesWithoutTokenUsageStillChargesConfirmedImages(t *testing.T) {
	usageRepo := &openAIRecordUsageLogRepoStub{inserted: true}
	userRepo := &openAIRecordUsageUserRepoStub{}
	s := newOpenAIRecordUsageServiceForTest(usageRepo, userRepo, &openAIRecordUsageSubRepoStub{}, nil)
	price := 0.25
	err := s.RecordUsage(t.Context(), &OpenAIRecordUsageInput{
		Result: &OpenAIForwardResult{RequestID: "cps_image_no_tokens", Model: "gpt-image-2", ImageCount: 2, ImageSize: "1K", UsageUnavailable: true, Duration: time.Second},
		APIKey: &APIKey{ID: 100, GroupID: i64p(1), Group: &Group{ID: 1, RateMultiplier: 1, ImagePrice1K: &price}},
		User:   &User{ID: 200}, Account: cpsWSAccount(),
	})
	require.NoError(t, err)
	require.NotNil(t, usageRepo.lastLog)
	require.Equal(t, 2, usageRepo.lastLog.ImageCount)
	require.InDelta(t, 0.5, usageRepo.lastLog.ActualCost, 1e-12)
	require.Equal(t, 1, userRepo.deductCalls)
	require.Equal(t, 0, usageRepo.lastLog.InputTokens)
	require.Equal(t, 0, usageRepo.lastLog.OutputTokens)
}

func TestOpenAICPSImagesRejectsUnsupportedFormatsBeforeSending(t *testing.T) {
	for _, p := range []*OpenAIImagesRequest{
		{Endpoint: openAIImagesEditsEndpoint, ContentType: "multipart/form-data; boundary=test", Multipart: true},
		{Endpoint: openAIImagesGenerationsEndpoint, ContentType: "application/json", Stream: true},
	} {
		s, u, a, c, w := cpsHTTPFixture(t, []byte(`{"model":"gpt-image-2"}`), "")
		_, err := s.ForwardImages(t.Context(), c, a, []byte(`{"model":"gpt-image-2"}`), p, "")
		require.ErrorContains(t, err, "non-streaming JSON")
		require.Equal(t, http.StatusBadRequest, w.Code)
		require.Empty(t, u.requests)
	}
}
