package service

import (
	"context"
	"errors"
	"net/http"
	"net/url"

	"github.com/google/uuid"
)

type cpsHostingResetCredit struct {
	ID        string `json:"id"`
	Status    string `json:"status"`
	ExpiresAt string `json:"expiresAt"`
	ResetType string `json:"resetType"`
}

func (session *cpsHostingQuotaSession) readResetCredits(ctx context.Context) (*OpenAIRateLimitResetCredits, error) {
	if !session.account.Capabilities.ResetCredits {
		return nil, cpsHostingQuotaUnsupported()
	}
	var reply struct {
		AvailableCount *int                    `json:"availableCount"`
		Credits        []cpsHostingResetCredit `json:"credits"`
	}
	path := "/api/admin/accounts/reset-credits?accountId=" + url.QueryEscape(session.binding.ProviderState["remote_account_id"])
	if err := session.client.call(ctx, http.MethodGet, path, nil, &reply); err != nil {
		return nil, err
	}
	if reply.AvailableCount == nil || *reply.AvailableCount < 0 || reply.Credits == nil {
		return nil, cpsHostingQuotaResponseError()
	}
	result := &OpenAIRateLimitResetCredits{AvailableCount: *reply.AvailableCount}
	for _, credit := range reply.Credits {
		if credit.ExpiresAt != "" && vm2apiUsageTime(credit.ExpiresAt) == nil {
			return nil, cpsHostingQuotaResponseError()
		}
		result.Credits = append(result.Credits, OpenAIRateLimitResetCreditDetail{ExpiresAt: credit.ExpiresAt})
	}
	return result, nil
}

func cpsHostingResetRequestID(ctx context.Context, accountID int64) (string, error) {
	id, err := openAIQuotaResetRequestID(ctx, accountID)
	if err != nil {
		return "", err
	}
	value, err := uuid.Parse(id)
	if err != nil {
		return "", err
	}
	// 保留同次确认的稳定标识，同时符合 CPS 明确要求的 UUIDv4 线协议。
	value[6], value[8] = value[6]&0x0f|0x40, value[8]&0x3f|0x80
	return value.String(), nil
}

func (s *VM2APIService) cpsResetOpenAIQuota(ctx context.Context, account *Account, session *cpsHostingQuotaSession) (*OpenAIQuotaResetResult, error) {
	if !session.account.Capabilities.ConsumeResetCredit {
		return nil, cpsHostingQuotaUnsupported()
	}
	id, err := cpsHostingResetRequestID(ctx, account.ID)
	if err != nil {
		return nil, err
	}
	var reply struct {
		Code   string                 `json:"code"`
		Credit *cpsHostingResetCredit `json:"credit"`
	}
	body := map[string]string{"accountId": session.binding.ProviderState["remote_account_id"], "redeemRequestId": id}
	if err = session.client.call(ctx, http.MethodPost, "/api/admin/accounts/reset-credits", body, &reply); err != nil {
		var transport *vm2apiTransportError
		var remote *vm2apiHTTPError
		if errors.As(err, &transport) && transport.Unsent || errors.As(err, &remote) && remote.Status < 500 {
			return nil, err
		}
		return nil, ErrOpenAIQuotaResetUnconfirmed
	}
	if reply.Code != "reset" {
		return nil, ErrOpenAIQuotaResetUnconfirmed
	}
	result := &OpenAIQuotaResetResult{Code: reply.Code}
	if reply.Credit != nil {
		result.Credit = &OpenAIQuotaResetCredit{ID: reply.Credit.ID, Status: reply.Credit.Status, ResetType: reply.Credit.ResetType}
		if vm2apiUsageTime(reply.Credit.ExpiresAt) != nil {
			result.Credit.ExpiresAt = reply.Credit.ExpiresAt
		}
	}
	// 消费成功后查询失败不能伪装消费失败，从而诱发新一轮重置。
	result.PostResetQuotaKnown = true
	if s.cpsQuotaSessionCurrent(ctx, account, session) == nil {
		quota, readErr := session.readQuota(ctx, true)
		if readErr == nil && s.cpsQuotaSessionCurrent(ctx, account, session) == nil {
			result.PostResetQuota = quota
		}
	}
	return result, nil
}
