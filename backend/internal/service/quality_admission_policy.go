package service

import (
	"reflect"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

func DefaultQualityAdmissionPolicy() QualityAdmissionPolicy {
	return QualityAdmissionPolicy{MembershipMode: "append", MaxMembers: 10, RequiredPasses: 15,
		MaxAttempts: 45, IntervalSeconds: 30, TimeoutSeconds: 120, StandbyTTLSeconds: 3600,
		Prompt: CandyPrompt, ExpectedAnswer: "21", ReasoningEffort: "medium"}
}

func QualityAdmissionCriteriaChanged(old, next QualityAdmissionPolicy) bool {
	return old.TargetGroupID != next.TargetGroupID || old.MembershipMode != next.MembershipMode ||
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
	p.ModelID, p.Prompt = strings.TrimSpace(p.ModelID), strings.TrimSpace(p.Prompt)
	p.ExpectedAnswer, p.ReasoningEffort = strings.TrimSpace(p.ExpectedAnswer), strings.TrimSpace(p.ReasoningEffort)
	if p.Revision < 0 || p.TargetGroupID < 0 || p.MembershipMode != "append" && p.MembershipMode != "replace" {
		return admissionInvalid("配置版本、目标分组或分组方式无效")
	}
	if p.MaxMembers < 1 || p.MaxMembers > 64 || p.RequiredPasses < 1 || p.RequiredPasses > 100 || p.MaxAttempts < p.RequiredPasses || p.MaxAttempts > 1000 {
		return admissionInvalid("名额须为 1–64，通过次数须为 1–100，最大尝试次数须不少于通过次数且不超过 1000")
	}
	if p.IntervalSeconds < 5 || p.IntervalSeconds > 3600 || p.TimeoutSeconds < 5 || p.TimeoutSeconds > 300 || p.StandbyTTLSeconds < 60 || p.StandbyTTLSeconds > 86400 {
		return admissionInvalid("检测间隔、超时或候补有效期超出允许范围")
	}
	if len(p.ModelID) > 100 || strings.ContainsAny(p.ModelID, "*\r\n\t") || len(p.Prompt) > 32000 || len(p.ExpectedAnswer) > 4000 || normalizePelicanReasoningEffort(p.ReasoningEffort) == "" {
		return admissionInvalid("检测模型、题目、答案或推理强度无效")
	}
	if p.Enabled && (p.TargetGroupID == 0 || p.ModelID == "" || p.Prompt == "" || p.ExpectedAnswer == "" || p.Judge == nil) {
		return admissionInvalid("启用前请配置目标分组、检测模型、题目、参考答案及判题器")
	}
	if p.Judge != nil {
		j := *p.Judge
		j.ModelID, j.Prompt = strings.TrimSpace(j.ModelID), strings.TrimSpace(j.Prompt)
		if j.GroupID <= 0 || j.ModelID == "" || len(j.ModelID) > 100 || strings.ContainsAny(j.ModelID, "*\r\n\t") || j.Prompt == "" || len(j.Prompt) > 16000 {
			return admissionInvalid("请填写有效的判题分组、模型和提示词")
		}
		p.Judge = &j
	}
	return nil
}
