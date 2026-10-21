package service

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

type ranxiFeatureRepo struct {
	SettingRepository
	values map[string]string
	err    error
}

func (r ranxiFeatureRepo) GetValue(_ context.Context, key string) (string, error) {
	if r.err != nil {
		return "", r.err
	}
	if value, ok := r.values[key]; ok {
		return value, nil
	}
	return "", ErrSettingNotFound
}

func TestRanxiFeatureSwitchDefaultsAndFailure(t *testing.T) {
	for _, test := range []struct {
		name                 string
		values               map[string]string
		err                  error
		bps, timezone, video bool
	}{
		{name: "legacy", bps: true},
		{name: "enabled", values: map[string]string{SettingKeyExcelBPSEnabled: "true", SettingKeyOpenAIRequestTimezoneEnabled: "true", SettingKeyGrokVideoSourceURLEnabled: "true"}, bps: true, timezone: true, video: true},
		{name: "explicit off", values: map[string]string{SettingKeyExcelBPSEnabled: "false"}},
		{name: "storage failed", err: errors.New("unavailable")},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := &SettingService{settingRepo: ranxiFeatureRepo{values: test.values, err: test.err}}
			require.Equal(t, test.bps, s.IsExcelBPSEnabled(t.Context()))
			require.Equal(t, test.timezone, s.IsOpenAIRequestTimezoneEnabled(t.Context()))
			require.Equal(t, test.video, s.IsGrokVideoSourceURLEnabled(t.Context()))
		})
	}
}
