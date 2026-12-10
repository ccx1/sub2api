package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"sync"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// 配置独立保存，避免改动已有分组契约及认证快照；用量状态不依赖日志保留期。
type GroupUsagePolicyService struct {
	settings    SettingRepository
	groups      GroupRepository
	repo        GroupUsagePolicyRepository
	rates       UserGroupRateRepository
	configMu    sync.Mutex
	configEpoch uint64
	configs     map[int64]groupUsagePolicyCachedConfig
}

type groupUsagePolicyCachedConfig struct {
	config  GroupUsagePolicyConfig
	expires time.Time
}

func NewGroupUsagePolicyService(settings SettingRepository, groups GroupRepository, repo GroupUsagePolicyRepository, rates UserGroupRateRepository) *GroupUsagePolicyService {
	return &GroupUsagePolicyService{settings: settings, groups: groups, repo: repo, rates: rates}
}

func groupUsagePolicySettingKey(groupID int64) string {
	return groupUsagePolicySettingPrefix + strconv.FormatInt(groupID, 10)
}

func (s *GroupUsagePolicyService) GetConfig(ctx context.Context, groupID int64) (GroupUsagePolicyConfig, error) {
	if s == nil {
		return DefaultGroupUsagePolicyConfig(), errors.New("group usage policy unavailable")
	}
	s.configMu.Lock()
	epoch := s.configEpoch
	if cached, ok := s.configs[groupID]; ok && time.Now().Before(cached.expires) {
		s.configMu.Unlock()
		return cached.config, nil
	}
	s.configMu.Unlock()
	cfg, err := s.loadConfig(ctx, groupID)
	if err != nil {
		return cfg, err
	}
	s.configMu.Lock()
	defer s.configMu.Unlock()
	if epoch == s.configEpoch {
		if s.configs == nil || len(s.configs) >= 512 {
			s.configs = make(map[int64]groupUsagePolicyCachedConfig)
		}
		s.configs[groupID] = groupUsagePolicyCachedConfig{cfg, time.Now().Add(5 * time.Second)}
	}
	return cfg, nil
}

func (s *GroupUsagePolicyService) invalidateConfig(groupID int64) {
	s.configMu.Lock()
	defer s.configMu.Unlock()
	s.configEpoch++
	delete(s.configs, groupID)
}

func (s *GroupUsagePolicyService) loadConfig(ctx context.Context, groupID int64) (GroupUsagePolicyConfig, error) {
	cfg := DefaultGroupUsagePolicyConfig()
	if s == nil || s.settings == nil {
		return cfg, errors.New("group usage policy settings unavailable")
	}
	raw, err := s.settings.GetValue(ctx, groupUsagePolicySettingKey(groupID))
	if errors.Is(err, ErrSettingNotFound) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return cfg, fmt.Errorf("invalid stored group usage policy: %w", err)
	}
	if err := validateGroupUsagePolicy(cfg, math.MaxFloat64); err != nil {
		return cfg, err
	}
	if cfg.Enabled && cfg.EnabledAt == nil {
		return cfg, errors.New("enabled group usage policy has no activation time")
	}
	return cfg, nil
}

func (s *GroupUsagePolicyService) SaveConfig(ctx context.Context, groupID int64, cfg GroupUsagePolicyConfig) (GroupUsagePolicyConfig, error) {
	group, err := s.groups.GetByIDLite(ctx, groupID)
	if err != nil {
		return cfg, err
	}
	if group == nil {
		return cfg, ErrGroupNotFound
	}
	if err := validateGroupUsagePolicy(cfg, group.RateMultiplier); err != nil {
		return cfg, err
	}
	previous, err := s.loadConfig(ctx, groupID)
	if err != nil {
		return cfg, err
	}
	cfg.EnabledAt = previous.EnabledAt
	if cfg.Enabled && (!previous.Enabled || cfg.EnabledAt == nil || cfg.WindowDays != previous.WindowDays ||
		cfg.ThresholdM != previous.ThresholdM || cfg.AssessmentDays != previous.AssessmentDays) {
		now := time.Now().UTC().Truncate(time.Microsecond)
		cfg.EnabledAt = &now
	}
	if writer, ok := s.repo.(GroupUsagePolicyConfigWriter); ok {
		saved, err := writer.SaveConfig(ctx, groupID, cfg)
		if err != nil {
			return cfg, err
		}
		s.invalidateConfig(groupID)
		return saved, nil
	}
	// 先补齐历史，再发布启用配置；发布前失败不会留下已启用的半链路。
	if cfg.Enabled {
		if err := s.repo.Backfill(ctx, groupID, time.Now().Add(-365*24*time.Hour)); err != nil {
			return cfg, err
		}
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return cfg, err
	}
	if err := s.settings.Set(ctx, groupUsagePolicySettingKey(groupID), string(raw)); err != nil {
		return cfg, err
	}
	s.invalidateConfig(groupID)
	return cfg, nil
}

func (s *GroupUsagePolicyService) State(ctx context.Context, userID, groupID int64, baseRate float64) (GroupUsagePolicyState, error) {
	cfg, err := s.GetConfig(ctx, groupID)
	if err != nil {
		return GroupUsagePolicyState{}, err
	}
	if !cfg.Enabled {
		return GroupUsagePolicyState{RateMultiplier: baseRate}, nil
	}
	now := time.Now().UTC()
	usage, err := s.repo.Usage(ctx, userID, groupID, now.Add(-time.Duration(cfg.WindowDays)*24*time.Hour))
	if err != nil {
		return GroupUsagePolicyState{}, err
	}
	state := evaluateGroupUsagePolicy(cfg, usage, baseRate, now)
	if state.AssessmentDeadline != nil && !state.InAssessment && state.AssessmentPassed == nil {
		deadline := *state.AssessmentDeadline
		tokens, err := s.repo.WindowTokens(ctx, userID, groupID, deadline.Add(-time.Duration(cfg.WindowDays)*24*time.Hour), deadline)
		if err != nil {
			return state, err
		}
		passed := tokens >= int64(math.Ceil(cfg.ThresholdM*1e6))
		if err := s.repo.SaveAssessment(ctx, userID, groupID, deadline, passed); err != nil {
			return state, err
		}
		usage, err = s.repo.Usage(ctx, userID, groupID, now.Add(-time.Duration(cfg.WindowDays)*24*time.Hour))
		if err != nil {
			return state, err
		}
		state = evaluateGroupUsagePolicy(cfg, usage, baseRate, now)
	}
	return state, nil
}

func (s *GroupUsagePolicyService) Restore(ctx context.Context, userID, groupID int64) error {
	if _, err := s.groups.GetByIDLite(ctx, groupID); err != nil {
		return err
	}
	return s.repo.Restore(ctx, userID, groupID, time.Now().UTC().Truncate(time.Microsecond))
}

func (s *GroupUsagePolicyService) AdminState(ctx context.Context, userID, groupID int64) (GroupUsagePolicyState, error) {
	group, err := s.groups.GetByIDLite(ctx, groupID)
	if err != nil {
		return GroupUsagePolicyState{}, err
	}
	if group == nil {
		return GroupUsagePolicyState{}, ErrGroupNotFound
	}
	rate := group.RateMultiplier
	if s.rates != nil {
		userRate, err := s.rates.GetByUserAndGroup(ctx, userID, groupID)
		if err != nil {
			return GroupUsagePolicyState{}, err
		}
		if userRate != nil {
			rate = *userRate
		}
	}
	cfg, err := s.GetConfig(ctx, groupID)
	if err != nil {
		return GroupUsagePolicyState{}, err
	}
	if !cfg.Enabled {
		now := time.Now().UTC()
		usage, err := s.repo.Usage(ctx, userID, groupID, now.Add(-time.Duration(cfg.WindowDays)*24*time.Hour))
		if err != nil {
			return GroupUsagePolicyState{}, err
		}
		state := evaluateGroupUsagePolicy(cfg, usage, rate, now)
		state.AssessmentDays, state.AssessmentOverrideDays = cfg.AssessmentDays, usage.AssessmentDays
		if usage.AssessmentDays != nil {
			state.AssessmentDays = *usage.AssessmentDays
		}
		return state, nil
	}
	return s.State(ctx, userID, groupID, rate)
}

func (s *GroupUsagePolicyService) SetAssessmentDays(ctx context.Context, userID, groupID int64, days *int) error {
	if days != nil && (*days < 0 || *days > 3650) {
		return infraerrors.BadRequest("INVALID_ASSESSMENT_DAYS", "考核天数必须为 0–3650，留空表示沿用分组配置")
	}
	return s.repo.SetAssessmentDays(ctx, userID, groupID, days)
}
