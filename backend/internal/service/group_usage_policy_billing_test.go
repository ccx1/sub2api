//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestGroupUsagePolicyCommonAndOpenAISettlementUsePreparedDiscount(t *testing.T) {
	for _, openai := range []bool{false, true} {
		for _, manual := range []float64{1.2, 0.2} {
			name := "common"
			if openai {
				name = "openai"
			}
			t.Run(name+map[bool]string{true: "/lower_manual", false: "/qualified"}[manual < 0.5], func(t *testing.T) {
				activated := time.Now().UTC()
				cfg := DefaultGroupUsagePolicyConfig()
				cfg.Enabled, cfg.EnabledAt, cfg.ThresholdM = true, &activated, 1
				policy, usage := policyFixture(t, cfg)
				usage.usages[11] = GroupUsagePolicyUsage{UserCreatedAt: activated, Tokens: 1_000_000}
				groupID := int64(7)
				key := &APIKey{ID: 10, UserID: 11, GroupID: &groupID, Group: &Group{ID: groupID, RateMultiplier: 1.2}}
				require.NoError(t, (&APIKeyService{groupUsagePolicy: policy}).PrepareGroupUsagePolicy(context.Background(), key))
				// 模拟上游返回后、异步计费前滚动窗口变化，当前请求仍使用准入时优惠。
				usage.usages[11] = GroupUsagePolicyUsage{UserCreatedAt: activated}
				logs := &openAIRecordUsageLogRepoStub{inserted: true}
				users := &openAIRecordUsageUserRepoStub{}
				rates := &openAIUserGroupRateRepoStub{rate: &manual}
				if openai {
					svc := newOpenAIRecordUsageServiceForTest(logs, users, &openAIRecordUsageSubRepoStub{}, rates)
					svc.settingService = &SettingService{groupUsagePolicy: policy}
					require.NoError(t, svc.RecordUsage(context.Background(), &OpenAIRecordUsageInput{
						Result: &OpenAIForwardResult{RequestID: "policy-openai", Model: "gpt-5.1", Duration: time.Second,
							Usage: OpenAIUsage{InputTokens: 1000, OutputTokens: 200}},
						APIKey: key, User: &User{ID: 11}, Account: &Account{ID: 12},
					}))
				} else {
					svc := newGatewayRecordUsageServiceForTest(logs, users, &openAIRecordUsageSubRepoStub{})
					svc.settingService = &SettingService{groupUsagePolicy: policy}
					svc.userGroupRateResolver = newUserGroupRateResolver(rates, nil, time.Second, nil, "")
					require.NoError(t, svc.RecordUsage(context.Background(), &RecordUsageInput{
						Result: &ForwardResult{RequestID: "policy-common", Model: "claude-sonnet-4", Duration: time.Second,
							Usage: ClaudeUsage{InputTokens: 1000, OutputTokens: 200}},
						APIKey: key, User: &User{ID: 11}, Account: &Account{ID: 12},
					}))
				}
				want := 0.5
				if manual < want {
					want = manual
				}
				require.NotNil(t, logs.lastLog)
				require.Equal(t, want, logs.lastLog.RateMultiplier)
				require.InDelta(t, logs.lastLog.TotalCost*want, logs.lastLog.ActualCost, 1e-12)
				require.InDelta(t, logs.lastLog.ActualCost, users.lastAmount, 1e-12)
				require.Equal(t, 1, users.deductCalls)
			})
		}
	}
}

func TestGroupUsagePolicyIndependentMediaRatesKeepTheirPrecedence(t *testing.T) {
	discount := 0.5
	key := &APIKey{Group: &Group{UsageQualifiedRate: &discount, UsagePolicyEvaluated: true,
		ImageRateIndependent: true, ImageRateMultiplier: 0.8, VideoRateIndependent: true, VideoRateMultiplier: 0.9}}
	require.Equal(t, 0.8, resolveImageRateMultiplier(key, applyGroupUsageRateSnapshot(key, 1)))
	require.Equal(t, 0.9, resolveVideoRateMultiplier(key, applyGroupUsageRateSnapshot(key, 1)))
	key.Group.ImageRateIndependent, key.Group.VideoRateIndependent = false, false
	require.Equal(t, 0.5, resolveImageRateMultiplier(key, applyGroupUsageRateSnapshot(key, 1)))
	require.Equal(t, 0.5, resolveVideoRateMultiplier(key, applyGroupUsageRateSnapshot(key, 1)))
}
