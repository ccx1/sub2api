package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const SettingKeyOpenAITwoFAAdmission = "openai_two_fa_admission"

func (s *SettingService) GetOpenAITwoFAAdmission(ctx context.Context) (*OpenAITwoFAAdmissionConfig, error) {
	p := DefaultOpenAITwoFAAdmissionConfig()
	if s == nil || s.settingRepo == nil {
		return &p, nil
	}
	raw, err := s.settingRepo.GetValue(ctx, SettingKeyOpenAITwoFAAdmission)
	if errors.Is(err, ErrSettingNotFound) {
		return &p, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		return nil, err
	}
	return &p, p.Validate()
}

func (s *SettingService) SaveOpenAITwoFAAdmission(ctx context.Context, p OpenAITwoFAAdmissionConfig) error {
	if err := s.validateOpenAITwoFAAdmission(ctx, p); err != nil {
		return err
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	return s.settingRepo.Set(ctx, SettingKeyOpenAITwoFAAdmission, string(raw))
}

func (s *SettingService) validateOpenAITwoFAAdmission(ctx context.Context, p OpenAITwoFAAdmissionConfig) error {
	if err := p.Validate(); err != nil {
		return infraerrors.BadRequest("INVALID_2FA_ADMISSION", err.Error())
	}
	if p.Enabled {
		if s.defaultSubGroupReader == nil {
			return infraerrors.ServiceUnavailable("2FA_ADMISSION_GROUP_UNAVAILABLE", "分组校验服务不可用")
		}
		g, err := s.defaultSubGroupReader.GetByID(ctx, p.IsolationGroupID)
		if err != nil {
			return err
		}
		if g.Platform != PlatformOpenAI || g.Status != StatusActive || g.IsExclusive {
			return infraerrors.BadRequest("INVALID_2FA_ADMISSION_GROUP", "请选择启用的 OpenAI 非专属隔离分组")
		}
	}
	return nil
}

func (s *adminServiceImpl) prepareOpenAITwoFAAdmission(ctx context.Context, input *CreateAccountInput, account *Account) error {
	if !input.InitialOpenAITwoFA || account.Platform != PlatformOpenAI || account.Type != AccountTypeOAuth {
		return nil
	}
	if _, observer := ObserverGroupIDs(ctx); observer {
		return ErrObserverScope
	}
	p, err := s.settingService.GetOpenAITwoFAAdmission(ctx)
	if err != nil || !p.Enabled {
		return err
	}
	if account.IsVM2APIExecution() || account.ParentAccountID != nil {
		return fmt.Errorf("首次 2FA 准入只支持本地独立 OAuth 账号")
	}
	if err := s.settingService.validateOpenAITwoFAAdmission(ctx, *p); err != nil {
		return err
	}
	now := time.Now().UTC()
	account.InitialAdmissionPlan = &ScheduledTestPlan{ModelID: p.ModelID, CronExpression: "* * * * *", Enabled: true, MaxResults: 100, NextRunAt: &now,
		PelicanConfig: &PelicanTestConfig{QuestionKind: "candy", Prompt: CandyPrompt, ReasoningEffort: p.ReasoningEffort, ParallelCount: 1,
			Quality: &QualityPolicy{Action: QualityActionOpenAITwoFAAdmission, ExpectedAnswer: "21", Admission: p}}}
	account.Concurrency, account.Schedulable = 1, false
	if account.Extra == nil {
		account.Extra = map[string]any{}
	}
	account.Extra[OpenAITwoFAAdmissionExtraKey] = OpenAITwoFAAdmissionState{Policy: *p, Phase: "pending"}
	return nil
}
