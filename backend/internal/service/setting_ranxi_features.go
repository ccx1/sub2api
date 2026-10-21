package service

import (
	"context"
	"errors"
	"time"
)

const (
	SettingKeyExcelBPSEnabled              = "excel_bps_enabled"
	SettingKeyGrokVideoSourceURLEnabled    = "grok_video_source_url_enabled"
	SettingKeyOpenAIRequestTimezoneEnabled = "openai_request_timezone_enabled"
)

func (s *SettingService) optionalFeatureEnabled(ctx context.Context, key string, missing bool) bool {
	if s == nil || s.settingRepo == nil {
		return missing
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	value, err := s.settingRepo.GetValue(ctx, key)
	if errors.Is(err, ErrSettingNotFound) {
		return missing
	}
	if err != nil {
		return false
	}
	if value == "" {
		return missing
	}
	return value == "true"
}

func (s *SettingService) IsExcelBPSEnabled(ctx context.Context) bool {
	return s.optionalFeatureEnabled(ctx, SettingKeyExcelBPSEnabled, true)
}

func (s *SettingService) IsGrokVideoSourceURLEnabled(ctx context.Context) bool {
	return s.optionalFeatureEnabled(ctx, SettingKeyGrokVideoSourceURLEnabled, false)
}

func (s *SettingService) IsOpenAIRequestTimezoneEnabled(ctx context.Context) bool {
	return s.optionalFeatureEnabled(ctx, SettingKeyOpenAIRequestTimezoneEnabled, false)
}
