package service

import (
	"context"
	"encoding/json"
	"errors"
	"math"
)

type usageSettlementReceipt struct {
	Version int                     `json:"version"`
	Image   *ImageBillingReceipt    `json:"image,omitempty"`
	Probe   *ProbePenaltyReceipt    `json:"probe,omitempty"`
	Video   *videoSettlementReceipt `json:"video,omitempty"`
}

func prepareUsageSettlementReceipt(ctx context.Context, cmd *UsageBillingCommand, log *UsageLog) (bool, error) {
	if cmd == nil || log == nil {
		return false, nil
	}
	var imageSink *ImageBillingReceipt
	var probeSink *ForwardResult
	if ctx != nil {
		imageSink, _ = ctx.Value(imageBillingReceiptKey{}).(*ImageBillingReceipt)
		probeSink, _ = ctx.Value(probePenaltyResultKey{}).(*ForwardResult)
	}
	details := log.CustomerCostDetails
	var video *videoSettlementReceipt
	if ctx != nil {
		video, _ = ctx.Value(videoSettlementKey{}).(*videoSettlementReceipt)
	}
	if imageSink == nil && probeSink == nil && video == nil && (details == nil || (details.ProbePenalty == nil && details.ImageMinimumCharge == 0)) {
		return false, nil
	}
	receipt := usageSettlementReceipt{Version: 1, Video: video}
	if imageSink != nil || (details != nil && details.ImageMinimumCharge > 0) {
		receipt.Image = &ImageBillingReceipt{ActualCost: QuantizeUsageBillingAmount(log.ActualCost), ImageCount: log.ImageCount}
		if log.BillingMode != nil {
			receipt.Image.BillingMode = *log.BillingMode
		}
		if details != nil {
			receipt.Image.MinimumCharge = details.ImageMinimumCharge
			receipt.Image.MinimumChargeAdjustment = details.ImageMinimumChargeAdjustment
		}
	}
	if details != nil {
		receipt.Probe = details.ProbePenalty
	}
	encoded, err := json.Marshal(receipt)
	if err != nil {
		return true, err
	}
	cmd.SettlementReceipt = encoded
	return true, nil
}

func publishUsageSettlementReceipt(ctx context.Context, raw json.RawMessage) error {
	var receipt usageSettlementReceipt
	if len(raw) == 0 || json.Unmarshal(raw, &receipt) != nil || receipt.Version != 1 {
		return errors.New("canonical settlement receipt unavailable")
	}
	if receipt.Image != nil && (math.IsNaN(receipt.Image.ActualCost) || math.IsInf(receipt.Image.ActualCost, 0) || receipt.Image.ActualCost < 0 || receipt.Image.ImageCount < 0) {
		return errors.New("canonical image settlement receipt invalid")
	}
	if ctx == nil {
		return nil
	}
	if sink, _ := ctx.Value(imageBillingReceiptKey{}).(*ImageBillingReceipt); sink != nil {
		if receipt.Image == nil {
			return errors.New("canonical image settlement receipt missing")
		}
		*sink = *receipt.Image
		sink.Settled = true
	}
	if sink, _ := ctx.Value(probePenaltyResultKey{}).(*ForwardResult); sink != nil {
		sink.ProbePenalty = receipt.Probe
	}
	return nil
}
