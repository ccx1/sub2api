//go:build unit

package service

import (
	"context"
	"errors"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

type multiGroupSettingsRepo struct {
	SettingRepository
	values map[string]string
	writes map[string]string
	err    error
}

func (r *multiGroupSettingsRepo) GetValue(_ context.Context, key string) (string, error) {
	if r.err != nil {
		return "", r.err
	}
	if value, ok := r.values[key]; ok {
		return value, nil
	}
	return "", ErrSettingNotFound
}

func (r *multiGroupSettingsRepo) GetMultiple(_ context.Context, keys []string) (map[string]string, error) {
	if r.err != nil {
		return nil, r.err
	}
	out := map[string]string{}
	for _, key := range keys {
		if value, ok := r.values[key]; ok {
			out[key] = value
		}
	}
	return out, nil
}

func (r *multiGroupSettingsRepo) GetAll(context.Context) (map[string]string, error) {
	if r.err != nil {
		return nil, r.err
	}
	out := map[string]string{}
	for key, value := range r.values {
		out[key] = value
	}
	return out, nil
}

func (r *multiGroupSettingsRepo) SetMultiple(_ context.Context, values map[string]string) error {
	if r.err != nil {
		return r.err
	}
	r.writes = values
	for key, value := range values {
		r.values[key] = value
	}
	return nil
}

func TestMultiGroupSettingDefaultAndRuntimePublicAgreement(t *testing.T) {
	for _, tc := range []struct {
		name, value string
		present     bool
		want        bool
	}{
		{"missing", "", false, false},
		{"enabled", "true", true, true},
		{"disabled", "false", true, false},
		{"empty", "", true, false},
		{"malformed", "enabled", true, false},
		{"case is not explicit opt in", "TRUE", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := &multiGroupSettingsRepo{values: map[string]string{}}
			if tc.present {
				repo.values[SettingKeyAPIKeyMultiGroupEnabled] = tc.value
			}
			svc := NewSettingService(repo, &config.Config{})
			runtime, err := svc.APIKeyMultiGroupEnabled(context.Background())
			require.NoError(t, err)
			require.Equal(t, tc.want, runtime)
			admin, err := svc.GetAllSettings(context.Background())
			require.NoError(t, err)
			require.Equal(t, runtime, admin.APIKeyMultiGroupEnabled)
			public, err := svc.GetPublicSettings(context.Background())
			require.NoError(t, err)
			require.Equal(t, runtime, public.APIKeyMultiGroupEnabled)
			injected, err := svc.GetPublicSettingsForInjection(context.Background())
			require.NoError(t, err)
			require.Equal(t, runtime, injected.(*PublicSettingsInjectionPayload).APIKeyMultiGroupEnabled)
			require.Nil(t, repo.writes, "reading flags never enables or writes the feature")
		})
	}
}

func TestMultiGroupSettingUnavailableDoesNotAuthorizeAdditionalGroups(t *testing.T) {
	svc := NewSettingService(&multiGroupSettingsRepo{err: errors.New("private storage error")}, &config.Config{})
	enabled, err := svc.APIKeyMultiGroupEnabled(context.Background())
	require.False(t, enabled)
	require.ErrorIs(t, err, ErrAPIKeyGroupPolicyUnavailable)
	require.NotContains(t, err.Error(), "private storage error")
	var absent *SettingService
	enabled, err = absent.APIKeyMultiGroupEnabled(context.Background())
	require.False(t, enabled)
	require.ErrorIs(t, err, ErrAPIKeyGroupPolicyUnavailable)
}

func TestMultiGroupSettingUpdatePersistsExplicitAndPreservesOmitted(t *testing.T) {
	repo := &multiGroupSettingsRepo{values: map[string]string{}}
	svc := NewSettingService(repo, &config.Config{})
	require.NoError(t, svc.UpdateSettings(context.Background(), &SystemSettings{APIKeyMultiGroupEnabled: true}))
	require.Equal(t, "true", repo.writes[SettingKeyAPIKeyMultiGroupEnabled])
	require.NoError(t, svc.UpdateSettingsOmitting(context.Background(), &SystemSettings{SiteName: "rename"}, OmittedSettingKeys{SettingKeyAPIKeyMultiGroupEnabled: {}}))
	require.NotContains(t, repo.writes, SettingKeyAPIKeyMultiGroupEnabled)
	enabled, err := svc.APIKeyMultiGroupEnabled(context.Background())
	require.NoError(t, err)
	require.True(t, enabled, "an old settings client must not clear a switch it never sent")
	require.NoError(t, svc.UpdateSettings(context.Background(), &SystemSettings{APIKeyMultiGroupEnabled: false}))
	require.Equal(t, "false", repo.writes[SettingKeyAPIKeyMultiGroupEnabled])
	enabled, err = svc.APIKeyMultiGroupEnabled(context.Background())
	require.NoError(t, err)
	require.False(t, enabled)
}
