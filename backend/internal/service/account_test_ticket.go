package service

import (
	"context"
	"io"
	"net/http"
)

func openAIAccountTestObservational(ctx context.Context) bool {
	return IsNativeQualityProbe(ctx) || IsAstraSourceAcquisition(ctx)
}

// 管理员测试按最终出站模型使用本地票据政策；采集和入组质检不能依赖待测票。
func (s *AccountTestService) prepareOpenAIAccountTestTicket(req *http.Request, account *Account) (*http.Request, func(), bool, error) {
	gateway := s.openaiGatewayService
	ctx := req.Context()
	if gateway == nil || req.URL == nil || req.URL.String() != chatgptCodexAPIURL || req.GetBody == nil ||
		openAIAccountTestObservational(ctx) || IsCodexTicketProbeRequest(ctx) || IsOpenAICodexStateProbeRequest(ctx) {
		return req, func() {}, false, nil
	}
	reader, err := req.GetBody()
	if err != nil {
		return req, func() {}, false, err
	}
	body, err := io.ReadAll(reader)
	_ = reader.Close()
	if err != nil {
		return req, func() {}, false, err
	}
	model := extractOpenAICodexTicketModel(body)
	cfg := gateway.openAICodexTicketConfigForAccount(ctx, account)
	if !isOpenAICodexTicketAccount(account, model) || !OpenAICodexTicketAccountEnabled(account) || !codexTicketConfigGatesModel(cfg, model) {
		return req, func() {}, false, nil
	}
	ctx, release, err := gateway.beginCodexTicketBusinessHold(ctx, account)
	if err != nil {
		return req, func() {}, false, err
	}
	req = req.WithContext(ctx)
	if err = gateway.applyOpenAICodexTicketRequest(account, model, req); err == nil {
		err = gateway.validateOpenAICodexTicketSend(req, account)
	}
	if err != nil {
		release()
		return req, func() {}, false, err
	}
	if gateway.codexTicketRequestBound(req, account) {
		req = req.WithContext(WithAstraTicketBorrowingDisabled(req.Context()))
	}
	return req, release, true, nil
}
