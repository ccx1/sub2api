package service

import (
	"reflect"
	"strings"
	"unicode/utf8"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

func DefaultQualityAdmissionPolicy() QualityAdmissionPolicy {
	return QualityAdmissionPolicy{Name: "新分流规则", FailureMode: "original", MatchGroupIDs: []int64{}, MembershipMode: "append", MaxMembers: 10, RequiredPasses: 15,
		MaxAttempts: 45, IntervalSeconds: 30, TimeoutSeconds: 120, StandbyTTLSeconds: 3600,
		ContinuousCheckIntervalSeconds: 3600,
		Prompt:                         CandyPrompt, ExpectedAnswer: "21", ReasoningEffort: "medium"}
}

func QualityAdmissionCriteriaChanged(old, next QualityAdmissionPolicy) bool {
	return old.SourceGroupID != next.SourceGroupID || old.TargetGroupID != next.TargetGroupID || old.MembershipMode != next.MembershipMode ||
		old.FailureMode != next.FailureMode || old.FailureGroupID != next.FailureGroupID ||
		old.ModelID != next.ModelID || old.Prompt != next.Prompt || old.ExpectedAnswer != next.ExpectedAnswer ||
		old.ReasoningEffort != next.ReasoningEffort || old.RequiredPasses != next.RequiredPasses ||
		!reflect.DeepEqual(old.Judge, next.Judge)
}

func admissionInvalid(message string) error {
	return infraerrors.BadRequest("QUALITY_ADMISSION_INVALID", message)
}

func normalizeQualityAdmissionPolicy(p *QualityAdmissionPolicy) error {
	if p == nil {
		return admissionInvalid("自动筛选配置不能为空")
	}
	if err := normalizeAdmissionRouting(p); err != nil {
		return err
	}
	p.ModelID, p.Prompt = strings.TrimSpace(p.ModelID), strings.TrimSpace(p.Prompt)
	p.ExpectedAnswer, p.ReasoningEffort = strings.TrimSpace(p.ExpectedAnswer), strings.TrimSpace(p.ReasoningEffort)
	if p.ID < 0 || p.Revision < 0 || p.TargetGroupID < 0 || p.MembershipMode != "append" && p.MembershipMode != "replace" {
		return admissionInvalid("配置版本、目标分组或分组方式无效")
	}
	if p.MaxMembers < 1 || p.MaxMembers > 64 || p.RequiredPasses < 1 || p.RequiredPasses > 100 || p.MaxAttempts < p.RequiredPasses || p.MaxAttempts > 1000 {
		return admissionInvalid("名额须为 1–64，通过次数须为 1–100，最大尝试次数须不少于通过次数且不超过 1000")
	}
	if p.IntervalSeconds < 5 || p.IntervalSeconds > 3600 || p.TimeoutSeconds < 5 || p.TimeoutSeconds > 300 || p.StandbyTTLSeconds < 60 || p.StandbyTTLSeconds > 86400 {
		return admissionInvalid("检测间隔、超时或候补有效期超出允许范围")
	}
	if p.ContinuousCheckIntervalSeconds == 0 {
		p.ContinuousCheckIntervalSeconds = 3600
	}
	if p.ContinuousCheckIntervalSeconds < 60 || p.ContinuousCheckIntervalSeconds > 86400 || p.ContinuousMaxAttempts < 0 || p.ContinuousMaxAttempts > 100000 {
		return admissionInvalid("持续质检间隔须为 60–86400 秒，最大次数须为 0 或不超过 100000")
	}
	if len(p.ModelID) > 100 || strings.ContainsAny(p.ModelID, "*\r\n\t") || len(p.Prompt) > 32000 || len(p.ExpectedAnswer) > 4000 || (p.Enabled || p.ReasoningEffort != "") && normalizePelicanReasoningEffort(p.ReasoningEffort) == "" {
		return admissionInvalid("检测模型、题目、答案或推理强度无效")
	}
	if p.Enabled && (p.TargetGroupID == 0 || p.ModelID == "" || p.Prompt == "" || p.ExpectedAnswer == "" || p.Judge == nil) {
		return admissionInvalid("启用前请配置目标分组、检测模型、题目、参考答案及判题器")
	}
	if p.Judge != nil {
		j := *p.Judge
		j.ModelID, j.Prompt = strings.TrimSpace(j.ModelID), strings.TrimSpace(j.Prompt)
		if j.GroupID < 0 || len(j.ModelID) > 100 || strings.ContainsAny(j.ModelID, "*\r\n\t") || len(j.Prompt) > 16000 || p.Enabled && (j.GroupID == 0 || j.ModelID == "" || j.Prompt == "") {
			return admissionInvalid("请填写有效的判题分组、模型和提示词")
		}
		p.Judge = &j
	}
	return nil
}

func normalizeAdmissionRouting(p *QualityAdmissionPolicy) error {
	p.Name = strings.TrimSpace(p.Name)
	if utf8.RuneCountInString(p.Name) > 80 || p.Enabled && p.Name == "" {
		return admissionInvalid("启用规则时名称须为 1–80 个字符")
	}
	if p.FailureMode == "" {
		p.FailureMode = "original"
	}
	if p.SourceGroupID < 0 || p.FailureGroupID < 0 || p.FailureMode != "original" && p.FailureMode != "group" {
		return admissionInvalid("待选分组或未通过去向无效")
	}
	if p.FailureMode == "original" {
		p.FailureGroupID = 0
	}
	if p.Enabled && (p.SourceGroupID == 0 || p.FailureMode == "group" && p.FailureGroupID == 0) {
		return admissionInvalid("启用前请配置待选分组及未通过去向")
	}
	groups := map[int64]bool{}
	for _, id := range []int64{p.SourceGroupID, p.TargetGroupID, p.FailureGroupID} {
		if id > 0 && groups[id] {
			return admissionInvalid("待选、优选和未通过分组必须互不相同")
		}
		groups[id] = true
	}
	if len(p.MatchGroupIDs) > 50 {
		return admissionInvalid("最多选择 50 个原入组分组")
	}
	ids, seen := make([]int64, 0, len(p.MatchGroupIDs)), map[int64]bool{}
	for _, id := range p.MatchGroupIDs {
		if id <= 0 {
			return admissionInvalid("原入组分组 ID 必须为正整数")
		}
		if !seen[id] {
			ids = append(ids, id)
			seen[id] = true
		}
	}
	p.MatchGroupIDs = ids
	return nil
}
