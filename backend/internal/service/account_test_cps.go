package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func (s *AccountTestService) testOpenAICPSConnection(c *gin.Context, account *Account, model, prompt, mode string) error {
	if s.openaiGatewayService == nil {
		return s.sendErrorAndEnd(c, "CPS gateway service is unavailable")
	}
	if err := ValidateOpenAICPSAccount(account); err != nil {
		return s.sendErrorAndEnd(c, err.Error())
	}
	ctx := c.Request.Context()
	if IsNativeQualityProbe(ctx) {
		// 入组质检必须测本号，不能由门票或借用出口替代该账号回答。
		copy := *account
		copy.Extra = maps.Clone(account.Extra)
		if copy.Extra == nil {
			copy.Extra = map[string]any{}
		}
		copy.Extra[OpenAICPSTicketEnabledExtraKey] = false
		account = &copy
		ctx = WithAstraTicketBorrowingDisabled(ctx)
	}
	c.Writer.Header().Set("Content-Type", "text/event-stream")
	c.Writer.Header().Set("Cache-Control", "no-cache")
	c.Writer.Header().Set("X-Accel-Buffering", "no")
	s.sendEvent(c, TestEvent{Type: "test_start", Model: model})
	if isOpenAIImageModel(model) {
		return s.testOpenAICPSImage(c, ctx, account, model, prompt)
	}
	payload := createOpenAIResponsesTestPayload(ctx, model, true)
	if _, hasOptions := pelicanTestOptionsFromContext(ctx); !hasOptions {
		payload = createPelicanOpenAIPayload(model, true, prompt, "")
	}
	if mode == AccountTestModeCompact {
		payload = createOpenAICompactProbePayload(model, true)
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return s.sendErrorAndEnd(c, "Failed to create CPS test payload")
	}
	return s.testOpenAICPSResponses(c, ctx, account, model, mode, body)
}

// 管理员鉴权和管理接口头不属于推理协议，探测使用独立入站上下文。
func newAccountTestCPSContext(ctx context.Context, path string, body []byte) (*gin.Context, *httptest.ResponseRecorder) {
	recorder := httptest.NewRecorder()
	probe, _ := gin.CreateTestContext(recorder)
	probe.Request = httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body)).WithContext(ctx)
	probe.Request.Header.Set("Content-Type", "application/json")
	probe.Request.Header.Set("Session-Id", uuid.NewString())
	SetOpenAICPSRequestBody(probe, body)
	return probe, recorder
}

func (s *AccountTestService) sendOpenAICPSProbe(ctx context.Context, account *Account, body []byte) (*http.Response, error) {
	gateway := s.openaiGatewayService
	probe, _ := newAccountTestCPSContext(ctx, "/v1/responses", body)
	ctx, err := gateway.freezeOpenAICPSProfile(probe.Request.Context(), account)
	if err != nil {
		return nil, err
	}
	token, _, err := gateway.GetAccessToken(ctx, account)
	if err != nil {
		return nil, err
	}
	body, err = gateway.scopeOpenAICPSBody(probe, account, body)
	if err != nil {
		return nil, err
	}
	request, err := gateway.buildOpenAICPSRequest(ctx, probe, account, body, token)
	if err != nil {
		return nil, err
	}
	if account.IsOpenAICPSCodexTicketEnabled() && !IsNativeQualityProbe(ctx) {
		if err := gateway.applyOpenAICodexTicketRequest(account, extractOpenAICodexTicketModel(body), request); err != nil {
			return nil, err
		}
	}
	return s.doOpenAIAccountTestUpstream(request, resolveAccountProxyURL(account), account, true)
}

func (s *AccountTestService) testOpenAICPSResponses(c *gin.Context, ctx context.Context, account *Account, model, mode string, body []byte) error {
	response, err := s.sendOpenAICPSProbe(ctx, account, body)
	if err != nil {
		s.recordOpenAICPSProbe(ctx, account, mode, nil, nil, err)
		return s.sendErrorAndEnd(c, fmt.Sprintf("CPS request failed: %s", err.Error()))
	}
	if response == nil || response.Body == nil {
		return s.sendErrorAndEnd(c, "CPS upstream returned no response body")
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		payload, _ := io.ReadAll(io.LimitReader(response.Body, 2<<20))
		s.recordOpenAICPSProbe(ctx, account, mode, response, payload, nil)
		if !IsNativeQualityProbe(ctx) {
			s.openaiGatewayService.handleOpenAIAccountUpstreamError(ctx, account, response.StatusCode, response.Header, payload, model)
		}
		return s.sendErrorAndEnd(c, fmt.Sprintf("CPS API returned %d: %s", response.StatusCode, string(payload)))
	}
	if mode == AccountTestModeCompact {
		return s.finishOpenAICPSCompactProbe(c, ctx, account, model, response)
	}
	s.recordOpenAICPSProbe(ctx, account, mode, response, nil, nil)
	if IsNativeQualityProbe(ctx) {
		return s.processNativeQualityStream(c, response.Body, model)
	}
	observer := s.openAICPSProbeObserver(c, account, model, response.Header)
	defer observer.applyFailureSideEffects()
	defer observer.finish()
	return s.processOpenAIStream(c, &openAICPSProbeBody{ReadCloser: response.Body, observer: observer})
}

func (s *AccountTestService) finishOpenAICPSCompactProbe(c *gin.Context, ctx context.Context, account *Account, model string, response *http.Response) error {
	body, err := io.ReadAll(io.LimitReader(response.Body, 2<<20))
	if !IsNativeQualityProbe(ctx) && err == nil {
		observer := s.openAICPSProbeObserver(c, account, model, response.Header)
		defer observer.applyFailureSideEffects()
		err = observer.push(body)
		observer.finish()
		if err == nil && observer.failure != nil {
			err = observer.failure
		}
	}
	s.recordOpenAICPSProbe(ctx, account, AccountTestModeCompact, response, body, err)
	if err != nil {
		return s.sendErrorAndEnd(c, "Failed to read CPS compact response")
	}
	if !openAICompactProbeFoundCompactionItem(body) {
		return s.sendErrorAndEnd(c, "CPS upstream returned no native remote compaction v2 output item")
	}
	s.sendEvent(c, TestEvent{Type: "content", Text: "Compact probe succeeded (CPS native remote compaction v2)"})
	s.sendEvent(c, TestEvent{Type: "test_complete", Success: true})
	return nil
}

func (s *AccountTestService) openAICPSProbeObserver(c *gin.Context, account *Account, model string, headers http.Header) *openAICPSResponseObserver {
	result := &OpenAIForwardResult{Model: model, UpstreamModel: model, UpstreamHeaders: headers}
	limit := defaultMaxLineSize
	if s.cfg != nil && s.cfg.Gateway.MaxLineSize > 0 {
		limit = s.cfg.Gateway.MaxLineSize
	}
	return newOpenAICPSResponseObserver(s.openaiGatewayService, c, account, result, time.Now(), limit)
}

// 只解析响应副本，管理员页面仍收到原来的 TestEvent SSE。
type openAICPSProbeBody struct {
	io.ReadCloser
	observer *openAICPSResponseObserver
}

func (b *openAICPSProbeBody) Read(data []byte) (int, error) {
	n, err := b.ReadCloser.Read(data)
	if n > 0 {
		if observeErr := b.observer.push(data[:n]); observeErr != nil {
			return n, observeErr
		}
	}
	if err == io.EOF {
		b.observer.finish()
	}
	return n, err
}

func (s *AccountTestService) recordOpenAICPSProbe(ctx context.Context, account *Account, mode string, response *http.Response, body []byte, probeErr error) {
	if s.accountRepo == nil || IsNativeQualityProbe(ctx) {
		return
	}
	var updates map[string]any
	if mode == AccountTestModeCompact {
		updates = buildOpenAICompactProbeExtraUpdates(response, body, probeErr, openAICompactProbeFoundCompactionItem(body), time.Now())
	}
	if response != nil {
		if codex, err := extractOpenAICodexProbeUpdates(response); err == nil {
			updates = mergeExtraUpdates(updates, codex)
		}
	}
	if len(updates) > 0 {
		_ = s.accountRepo.UpdateExtra(ctx, account.ID, updates)
		mergeAccountExtra(account, updates)
	}
}

func (s *AccountTestService) testOpenAICPSImage(c *gin.Context, ctx context.Context, account *Account, model, prompt string) error {
	if strings.TrimSpace(prompt) == "" {
		prompt = defaultOpenAIImageTestPrompt
	}
	body, err := json.Marshal(map[string]any{"model": model, "prompt": prompt})
	if err != nil {
		return s.sendErrorAndEnd(c, "Failed to create CPS image test")
	}
	probe, recorder := newAccountTestCPSContext(ctx, openAIImagesGenerationsEndpoint, body)
	parsed, err := s.openaiGatewayService.ParseOpenAIImagesRequest(probe, body)
	if err != nil {
		return s.sendErrorAndEnd(c, err.Error())
	}
	_, err = s.openaiGatewayService.forwardOpenAICPSImages(ctx, probe, account, body, parsed, "")
	if err != nil {
		return s.sendErrorAndEnd(c, fmt.Sprintf("CPS image request failed: %s", err.Error()))
	}
	results, err := parseCodexDirectImagesResponse(recorder.Body.Bytes())
	if err != nil || len(results) == 0 {
		return s.sendErrorAndEnd(c, "CPS image response contained no image")
	}
	for _, item := range results {
		if item.RevisedPrompt != "" {
			s.sendEvent(c, TestEvent{Type: "content", Text: item.RevisedPrompt})
		}
		mime := openAIImageOutputMIMEType(item.OutputFormat)
		s.sendEvent(c, TestEvent{Type: "image", ImageURL: "data:" + mime + ";base64," + item.Result, MimeType: mime})
	}
	s.sendEvent(c, TestEvent{Type: "test_complete", Success: true})
	return nil
}
