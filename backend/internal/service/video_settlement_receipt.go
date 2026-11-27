package service

import (
	"context"
	"encoding/json"
	"errors"
)

type UsageBillingSettlementReader interface {
	GetSettlementReceipt(context.Context, string, int64) (json.RawMessage, error)
}

type videoSettlementKey struct{}

type videoSettlementReceipt struct {
	TaskID                string  `json:"task_id"`
	UserID                int64   `json:"user_id"`
	APIKeyID              int64   `json:"api_key_id"`
	AccountID             int64   `json:"account_id"`
	ConnectionFingerprint string  `json:"connection_fingerprint"`
	TariffFingerprint     string  `json:"tariff_fingerprint"`
	BaseCost              float64 `json:"base_cost"`
	RateMultiplier        float64 `json:"rate_multiplier"`
	BilledSeconds         float64 `json:"billed_seconds"`
}

func videoSettlementEvidence(input *OpenAIRecordUsageInput) (*videoSettlementReceipt, error) {
	result := input.Result
	if !IsOpenAIVideoTaskID(result.ResponseID) || result.VideoBaseCost == nil {
		return nil, nil
	}
	if input.User == nil || input.APIKey == nil || input.Account == nil ||
		input.User.ID <= 0 || input.APIKey.ID <= 0 || input.Account.ID <= 0 || len(result.VideoTariffFingerprint) != 64 || result.VideoRateMultiplier == nil {
		return nil, errors.New("accepted video settlement identity unavailable")
	}
	seconds := float64(result.VideoDurationSeconds)
	if result.WanBilledSeconds > 0 {
		seconds = result.WanBilledSeconds
	}
	return &videoSettlementReceipt{TaskID: result.ResponseID, UserID: input.User.ID,
		APIKeyID: input.APIKey.ID, AccountID: input.Account.ID,
		ConnectionFingerprint: OpenAIVideoAccountFingerprint(input.Account), TariffFingerprint: result.VideoTariffFingerprint,
		BaseCost: *result.VideoBaseCost, RateMultiplier: *result.VideoRateMultiplier, BilledSeconds: seconds}, nil
}

// 后续查询核验已提交的同一任务，不能按当前额度开关重建旧账单。
func confirmVideoSettlement(ctx context.Context, repo UsageBillingRepository, expected *videoSettlementReceipt) (bool, error) {
	reader, ok := repo.(UsageBillingSettlementReader)
	if !ok || expected == nil {
		return false, nil
	}
	raw, err := reader.GetSettlementReceipt(ctx, StableGrokVideoBillingRequestID(expected.TaskID), expected.APIKeyID)
	if err != nil || len(raw) == 0 {
		return false, err
	}
	var stored usageSettlementReceipt
	if json.Unmarshal(raw, &stored) != nil || stored.Version != 1 || stored.Video == nil || *stored.Video != *expected {
		return false, ErrUsageBillingRequestConflict
	}
	return true, nil
}
