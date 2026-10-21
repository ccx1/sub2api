package service

import (
	"context"
	"errors"
)

const VM2APIEnabledSettingKey = "vm2api_enabled"

type VM2APIFeatureRepository interface {
	VM2APIEnabled(context.Context) (bool, error)
	SetVM2APIEnabled(context.Context, bool) error
}

type VM2APIFeatureMutationRepository interface {
	WithVM2APIFeatureMutation(context.Context, bool, func(context.Context) error) error
}

func (s *VM2APIService) FeatureEnabled(ctx context.Context) (bool, error) {
	if s == nil || s.repo == nil {
		return false, errors.New("VM 托管服务不可用")
	}
	if repo, ok := s.repo.(VM2APIFeatureRepository); ok {
		return repo.VM2APIEnabled(ctx)
	}
	return true, nil
}

func (s *VM2APIService) SetFeatureEnabled(ctx context.Context, enabled bool) error {
	if s == nil || s.repo == nil {
		return errors.New("VM 托管服务不可用")
	}
	repo, ok := s.repo.(VM2APIFeatureRepository)
	if !ok {
		return errors.New("VM 托管开关持久化不可用")
	}
	// 等待本进程已开始的远端变更结束，旧任务之后只能执行停止清理。
	s.featureMu.Lock()
	defer s.featureMu.Unlock()
	return repo.SetVM2APIEnabled(ctx, enabled)
}

func (s *VM2APIService) effectiveDesiredState(ctx context.Context, state *VM2APIAccountState, connection *VM2APIConnection) string {
	desired := VM2APIEffectiveDesiredState(state, connection)
	if desired != "ready" {
		return desired
	}
	enabled, err := s.FeatureEnabled(ctx)
	if err != nil || !enabled {
		return "stopped"
	}
	return desired
}
