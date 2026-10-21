package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

type excelTaskCipher struct{}

func (excelTaskCipher) Encrypt(s string) (string, error) {
	return base64.StdEncoding.EncodeToString([]byte(s)), nil
}
func (excelTaskCipher) Decrypt(s string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(s)
	return string(raw), err
}

type excelTaskMemoryRepo struct {
	excelGrantMemoryRepo
	login   string
	enabled bool
	task    *OpenAIExcelTask
	saved   int
}

func (r *excelTaskMemoryRepo) SaveExcelLoginConfig(_ context.Context, _ int64, enabled bool, encrypted, _ string) error {
	r.login, r.enabled = encrypted, enabled
	r.saved++
	return nil
}
func (r *excelTaskMemoryRepo) ReadExcelLoginConfig(context.Context, int64) (bool, string, error) {
	return r.enabled, r.login, nil
}
func (r *excelTaskMemoryRepo) ClaimExcelTask(context.Context, string) (*OpenAIExcelTask, error) {
	return r.task, nil
}
func (r *excelTaskMemoryRepo) GetExcelTask(context.Context, int64, string) (*OpenAIExcelTask, error) {
	return r.task, nil
}
func (r *excelTaskMemoryRepo) ProgressExcelTask(context.Context, int64, string, string) error {
	return nil
}
func (r *excelTaskMemoryRepo) FailExcelTask(context.Context, int64, string, string) error {
	r.task = nil
	return nil
}
func (r *excelTaskMemoryRepo) LatestExcelTask(context.Context, int64) (*OpenAIExcelTask, error) {
	return r.task, nil
}

func TestExcelAutomaticLoginConfigAndSafeRead(t *testing.T) {
	svc, _, account := excelGrantTestService(t)
	repo := &excelTaskMemoryRepo{}
	svc.repo, svc.encryptor = repo, excelTaskCipher{}
	account.Credentials["email"] = "owner@example.test"
	config := OpenAIExcelLoginConfig{Enabled: true, Email: "other@example.test", Password: "fixture-password", TOTPSecret: "fixture-totp"}
	require.Error(t, svc.ConfigureLogin(t.Context(), account.ID, config))
	require.Zero(t, repo.saved)
	config.Email = "owner@example.test"
	require.NoError(t, svc.ConfigureLogin(t.Context(), account.ID, config))
	require.NotContains(t, repo.login, "fixture-password")
	state, err := svc.LoginState(t.Context(), account.ID)
	require.NoError(t, err)
	require.True(t, state.Enabled)
	raw, err := json.Marshal(state)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "password")
	require.NotContains(t, string(raw), "totp")
	require.Equal(t, "codex-at", account.GetCredential("access_token"))
}

func TestExcelAutomaticClaimRejectsManualDisableAndIdentityChange(t *testing.T) {
	svc, _, account := excelGrantTestService(t)
	repo := &excelTaskMemoryRepo{}
	svc.repo, svc.encryptor = repo, excelTaskCipher{}
	require.NoError(t, svc.ConfigureLogin(t.Context(), account.ID, OpenAIExcelLoginConfig{Enabled: true, Email: "owner@example.test", Password: "fixture"}))
	newTask := func() *OpenAIExcelTask {
		return &OpenAIExcelTask{ID: 1, AccountID: account.ID, Status: "running", Binding: OpenAIExcelAccountBinding(account), LoginCiphertext: repo.login}
	}
	repo.task = newTask()
	account.Schedulable = false
	claim, err := svc.Claim(t.Context(), "worker")
	require.NoError(t, err)
	require.Nil(t, claim)
	require.Nil(t, repo.task)
	account.Schedulable = true
	repo.task = newTask()
	account.Credentials["chatgpt_account_id"] = "changed"
	claim, err = svc.Claim(t.Context(), "worker")
	require.NoError(t, err)
	require.Nil(t, claim)
	repo.task = newTask()
	repo.task.Binding = "stale"
	_, err = svc.CompleteTask(t.Context(), 1, "worker", syntheticExcelGrant(t, "grant", time.Now().Add(time.Hour)))
	require.Error(t, err)
	require.Nil(t, repo.record)
	repo.task = nil
	_, err = svc.CompleteTask(t.Context(), 1, "worker", nil)
	require.Error(t, err)
}

func TestExcelLoginStateRejectsCorruptCiphertext(t *testing.T) {
	svc, _, _ := excelGrantTestService(t)
	repo := &excelTaskMemoryRepo{login: "invalid"}
	svc.repo, svc.encryptor = repo, excelTaskCipher{}
	_, err := svc.LoginState(t.Context(), 42)
	require.Error(t, err)
	require.False(t, errors.Is(err, context.Canceled))
}
