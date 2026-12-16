//go:build unit

package service

import (
	"context"
	"errors"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

type videoTasksSettingsRepo struct {
	SettingRepository
	values map[string]string
	err    error
}

func (r *videoTasksSettingsRepo) GetValue(_ context.Context, key string) (string, error) {
	if r.err != nil {
		return "", r.err
	}
	if value, ok := r.values[key]; ok {
		return value, nil
	}
	return "", ErrSettingNotFound
}

func (r *videoTasksSettingsRepo) GetAll(context.Context) (map[string]string, error) {
	return r.values, r.err
}

func (r *videoTasksSettingsRepo) GetMultiple(_ context.Context, keys []string) (map[string]string, error) {
	values := make(map[string]string, len(keys))
	for _, key := range keys {
		if value, ok := r.values[key]; ok {
			values[key] = value
		}
	}
	return values, r.err
}

func (r *videoTasksSettingsRepo) SetMultiple(_ context.Context, values map[string]string) error {
	for key, value := range values {
		r.values[key] = value
	}
	return r.err
}

func TestSettingServiceVideoTasksStrictOptIn(t *testing.T) {
	for _, value := range []string{"", "false", "true", "TRUE", "1", " true "} {
		t.Run(value, func(t *testing.T) {
			repo := &videoTasksSettingsRepo{values: map[string]string{SettingKeyVideoTasksEnabled: value}}
			svc := NewSettingService(repo, &config.Config{})
			require.Equal(t, value == "true", svc.IsVideoTasksEnabled(t.Context()))
			settings, err := svc.GetAllSettings(t.Context())
			require.NoError(t, err)
			require.Equal(t, value == "true", settings.VideoTasksEnabled)
			public, err := svc.GetPublicSettings(t.Context())
			require.NoError(t, err)
			require.Equal(t, value == "true", public.VideoTasksEnabled)
			injected, err := svc.GetPublicSettingsForInjection(t.Context())
			require.NoError(t, err)
			require.Equal(t, public.VideoTasksEnabled, injected.(*PublicSettingsInjectionPayload).VideoTasksEnabled)
		})
	}
}

func TestSettingServiceVideoTasksDefaultsPersistDisabled(t *testing.T) {
	repo := &videoTasksSettingsRepo{values: map[string]string{}}
	svc := NewSettingService(repo, &config.Config{})
	require.False(t, svc.IsVideoTasksEnabled(t.Context()))
	public, err := svc.GetPublicSettings(t.Context())
	require.NoError(t, err)
	require.False(t, public.VideoTasksEnabled)
	require.NoError(t, svc.InitializeDefaultSettings(t.Context()))
	require.Equal(t, "false", repo.values[SettingKeyVideoTasksEnabled])
}

func TestSettingServiceVideoTasksFailsClosed(t *testing.T) {
	var absent *SettingService
	require.False(t, absent.IsVideoTasksEnabled(t.Context()))
	require.False(t, NewSettingService(nil, &config.Config{}).IsVideoTasksEnabled(t.Context()))
	repo := &videoTasksSettingsRepo{values: map[string]string{SettingKeyVideoTasksEnabled: "true"}, err: errors.New("unavailable")}
	require.False(t, NewSettingService(repo, &config.Config{}).IsVideoTasksEnabled(t.Context()))
}
