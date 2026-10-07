package service

import (
	"context"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

func (s *QualityAdmissionService) ruleRepository() (QualityAdmissionRuleRepository, error) {
	if s == nil {
		return nil, qualityAdmissionUnavailable()
	}
	repo, ok := s.repo.(QualityAdmissionRuleRepository)
	if !ok {
		return nil, qualityAdmissionUnavailable()
	}
	return repo, nil
}

func (s *QualityAdmissionService) ListRules(ctx context.Context) (*QualityAdmissionRules, error) {
	repo, err := s.ruleRepository()
	if err != nil {
		return nil, err
	}
	items, err := repo.ListRules(ctx)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []QualityAdmissionPolicy{}
	}
	return &QualityAdmissionRules{Items: items, Defaults: DefaultQualityAdmissionPolicy()}, nil
}

func (s *QualityAdmissionService) GetRule(ctx context.Context, id int64, page, size int) (*QualityAdmissionSnapshot, error) {
	if id <= 0 || page < 1 || size < 1 || size > 100 {
		return nil, admissionInvalid("规则 ID 或分页参数无效")
	}
	repo, err := s.ruleRepository()
	if err != nil {
		return nil, err
	}
	result, err := repo.RuleSnapshot(ctx, id, page, size)
	if err != nil {
		return nil, err
	}
	if result == nil {
		return nil, admissionRuleNotFound()
	}
	return result, nil
}

func (s *QualityAdmissionService) SaveRule(ctx context.Context, input *QualityAdmissionPolicy) (*QualityAdmissionPolicy, error) {
	repo, err := s.ruleRepository()
	if err != nil {
		return nil, err
	}
	if input == nil {
		return nil, admissionInvalid("自动筛选配置不能为空")
	}
	p := *input
	if p.ID == 0 && p.Revision != 0 {
		return nil, admissionInvalid("新规则的版本必须为 0")
	}
	if err := normalizeQualityAdmissionPolicy(&p); err != nil {
		return nil, err
	}
	var current *QualityAdmissionPolicy
	if p.ID > 0 {
		current, err = repo.GetRule(ctx, p.ID)
		if err != nil {
			return nil, err
		}
		if current == nil {
			return nil, admissionRuleNotFound()
		}
	}
	if err := s.validateRuleGroups(ctx, &p, current); err != nil {
		return nil, err
	}
	p.ActivatedAt, p.Generation = nil, 0
	return repo.SaveRule(ctx, &p)
}

func (s *QualityAdmissionService) DeleteRule(ctx context.Context, id, revision int64) error {
	if id <= 0 || revision < 0 {
		return admissionInvalid("规则 ID 或版本无效")
	}
	repo, err := s.ruleRepository()
	if err != nil {
		return err
	}
	return repo.DeleteRule(ctx, id, revision)
}

func admissionRuleNotFound() error {
	return infraerrors.NotFound("QUALITY_ADMISSION_NOT_FOUND", "分流规则不存在")
}

func (s *QualityAdmissionService) validateRuleGroups(ctx context.Context, p, old *QualityAdmissionPolicy) error {
	previous := QualityAdmissionPolicy{}
	if old != nil {
		previous = *old
	}
	checks := []struct {
		id, previous int64
		model        string
	}{
		{p.SourceGroupID, previous.SourceGroupID, ""},
		{p.TargetGroupID, previous.TargetGroupID, p.ModelID},
		{p.FailureGroupID, previous.FailureGroupID, ""},
	}
	for _, check := range checks {
		changed := check.id != check.previous || check.model != "" && p.ModelID != previous.ModelID
		if check.id > 0 && (p.Enabled || old == nil || changed) {
			if err := s.validateGroup(ctx, check.id, check.model, true); err != nil {
				return err
			}
		}
	}
	if p.Enabled && p.Judge != nil {
		return s.validateGroup(ctx, p.Judge.GroupID, p.Judge.ModelID, false)
	}
	return nil
}
