package service

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/google/uuid"
)

const ExcelBPSAuthorizationPendingKey = "openai_excel_bps_authorization_pending"

type OpenAIExcelGrantRecord struct {
	Revision       string
	Ciphertext     string
	AccountBinding string
}

type OpenAIExcelGrantMutation struct {
	TaskID           int64
	WorkerID         string
	AccountID        int64
	ExpectedRevision string
	Binding          string
	Record           *OpenAIExcelGrantRecord
	State            ExcelBPSCredentialState
	Ready            bool
}

type OpenAIExcelOAuthRepository interface {
	GetExcelGrant(context.Context, int64) (*OpenAIExcelGrantRecord, error)
	MutateExcelGrant(context.Context, OpenAIExcelGrantMutation) (bool, error)
	RejectPrimaryExcelAccessToken(context.Context, int64, string) (bool, error)
}

type OpenAIExcelOAuthState struct {
	ExcelBPSCredentialState
	Revision string `json:"revision"`
}

type OpenAIExcelOAuthService struct {
	repo      OpenAIExcelOAuthRepository
	accounts  AccountRepository
	encryptor SecretEncryptor
	oauth     *OpenAIOAuthService
	cache     OpenAITokenCache
}

func NewOpenAIExcelOAuthService(repo OpenAIExcelOAuthRepository, accounts AccountRepository, encryptor SecretEncryptor, oauth *OpenAIOAuthService, cache OpenAITokenCache) *OpenAIExcelOAuthService {
	return &OpenAIExcelOAuthService{repo: repo, accounts: accounts, encryptor: encryptor, oauth: oauth, cache: cache}
}

// 授权结果只写独立 grant。旧 Worker 的 revision 不能覆盖后续人工授权。
func (s *OpenAIExcelOAuthService) SaveGrant(ctx context.Context, id int64, expectedRevision string, credentials map[string]any) (*OpenAIExcelOAuthState, error) {
	return s.saveGrant(ctx, OpenAIExcelGrantMutation{AccountID: id, ExpectedRevision: expectedRevision}, credentials)
}

func (s *OpenAIExcelOAuthService) saveGrant(ctx context.Context, mutation OpenAIExcelGrantMutation, credentials map[string]any) (*OpenAIExcelOAuthState, error) {
	id := mutation.AccountID
	account, err := s.accounts.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	info, err := validateExcelGrant(account, credentials, false)
	if err != nil {
		return nil, infraerrors.BadRequest("OPENAI_EXCEL_AUTH_INVALID", err.Error())
	}
	stored := s.oauth.BuildAccountCredentials(info)
	record, err := s.encodeGrant(account, stored)
	if err != nil {
		return nil, err
	}
	state := ExcelBPSGrantState(info.ExpiresAt)
	mutation.Binding, mutation.Record, mutation.State, mutation.Ready = record.AccountBinding, record, state, true
	changed, err := s.repo.MutateExcelGrant(ctx, mutation)
	if err != nil {
		return nil, err
	}
	if !changed {
		return nil, infraerrors.Conflict("OPENAI_EXCEL_AUTH_CHANGED", "Excel authorization changed; reload before saving")
	}
	state.RequiresManualResume = !account.Schedulable || account.Status != StatusActive
	return &OpenAIExcelOAuthState{ExcelBPSCredentialState: state, Revision: record.Revision}, nil
}

func (s *OpenAIExcelOAuthService) State(ctx context.Context, id int64) (*OpenAIExcelOAuthState, error) {
	account, err := s.accounts.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	state := ExcelBPSCredentialStateFromAccount(account, time.Now())
	if state == nil {
		state = &ExcelBPSCredentialState{Status: "unknown"}
	}
	record, err := s.repo.GetExcelGrant(ctx, id)
	if err != nil {
		return nil, err
	}
	result := &OpenAIExcelOAuthState{ExcelBPSCredentialState: *state}
	if record != nil {
		result.Revision = record.Revision
		if record.AccountBinding != OpenAIExcelAccountBinding(account) {
			result.Status, result.ErrorCode = "auth_failed", "authentication_failed"
		}
	}
	return result, nil
}

// 授权尚未完成时保留原生路由；只修改待保存的账号副本。
func (s *OpenAIExcelOAuthService) PrepareActivation(ctx context.Context, account *Account) error {
	if account == nil || account.Extra["openai_excel_bps"] != true || account.IsExcelOAuth() {
		if account != nil {
			delete(account.Extra, ExcelBPSAuthorizationPendingKey)
		}
		return nil
	}
	if account.ID == 0 {
		account.Extra[ExcelBPSAuthorizationPendingKey] = true
		return nil
	}
	record, err := s.repo.GetExcelGrant(ctx, account.ID)
	if err != nil {
		return err
	}
	ready := record != nil && record.AccountBinding == OpenAIExcelAccountBinding(account)
	if ready {
		_, _, err = s.readGrant(ctx, account)
		ready = err == nil
	}
	if !ready {
		account.Extra[ExcelBPSAuthorizationPendingKey] = true
	} else {
		delete(account.Extra, ExcelBPSAuthorizationPendingKey)
	}
	return nil
}

func (s *OpenAIExcelOAuthService) encodeGrant(account *Account, credentials map[string]any) (*OpenAIExcelGrantRecord, error) {
	raw, err := json.Marshal(credentials)
	if err != nil || s.encryptor == nil {
		return nil, errors.New("Excel credential encryption is unavailable")
	}
	ciphertext, err := s.encryptor.Encrypt(string(raw))
	if err != nil {
		return nil, errors.New("Excel credential encryption failed")
	}
	return &OpenAIExcelGrantRecord{Revision: uuid.NewString(), Ciphertext: ciphertext, AccountBinding: OpenAIExcelAccountBinding(account)}, nil
}

func (s *OpenAIExcelOAuthService) readGrant(ctx context.Context, account *Account) (*OpenAIExcelGrantRecord, map[string]any, error) {
	record, err := s.repo.GetExcelGrant(ctx, account.ID)
	if err != nil {
		return nil, nil, err
	}
	if record == nil || record.AccountBinding != OpenAIExcelAccountBinding(account) {
		return nil, nil, infraerrors.ServiceUnavailable("OPENAI_EXCEL_AUTH_REQUIRED", "Independent Excel authorization is required")
	}
	plain, err := s.encryptor.Decrypt(record.Ciphertext)
	var credentials map[string]any
	if err != nil || json.Unmarshal([]byte(plain), &credentials) != nil {
		return nil, nil, errors.New("Excel credentials could not be read")
	}
	if _, err := validateExcelGrant(account, credentials, true); err != nil {
		return nil, nil, err
	}
	return record, credentials, nil
}

func (s *OpenAIExcelOAuthService) HasReadyGrant(ctx context.Context, account *Account) (bool, error) {
	if account == nil || !account.IsExcelBPSEnabled() {
		return false, nil
	}
	if account.IsExcelOAuth() {
		return true, nil
	}
	_, grant, err := s.readGrant(ctx, account)
	if IsExcelAuthorizationError(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return grant[excelAccessTokenRejectedKey] != true, nil
}

func (s *OpenAIGatewayService) getExcelBPSAccessToken(ctx context.Context, account *Account) (string, error) {
	if account.IsExcelOAuth() {
		token, _, err := s.GetAccessToken(context.WithValue(ctx, excelOAuthCredentialContextKey{}, true), account)
		return token, err
	}
	if s.excelGrant == nil {
		return "", infraerrors.ServiceUnavailable("OPENAI_EXCEL_AUTH_UNAVAILABLE", "Independent Excel authorization is unavailable")
	}
	return s.excelGrant.AccessToken(ctx, account)
}

// 白名单替换只能读取已保存授权，不能自动刷新、轮换或停用账号。
func (s *OpenAIGatewayService) getExcelBPSAccessTokenReadOnly(ctx context.Context, account *Account) (string, error) {
	if account == nil || account.IsOpenAIAgentIdentity() {
		return "", errors.New("read-only BPS discovery requires a saved authorization")
	}
	grant := account.Credentials
	if !account.IsExcelOAuth() {
		if s.excelGrant == nil {
			return "", infraerrors.ServiceUnavailable("OPENAI_EXCEL_AUTH_UNAVAILABLE", "Independent Excel authorization is unavailable")
		}
		_, stored, err := s.excelGrant.readGrant(ctx, account)
		if err != nil {
			return "", err
		}
		grant = stored
	}
	info, err := validateExcelGrant(account, grant, false)
	if err != nil || grant[excelAccessTokenRejectedKey] == true || info.ExpiresAt <= time.Now().Add(openAITokenRefreshSkew).Unix() {
		return "", infraerrors.ServiceUnavailable("OPENAI_EXCEL_AUTH_REQUIRED", "Saved Excel authorization requires refresh")
	}
	return info.AccessToken, nil
}

func IsExcelAuthorizationError(err error) bool {
	if isReauthExcelAuthorizationError(err) {
		return true
	}
	switch infraerrors.Reason(err) {
	case "OPENAI_EXCEL_AUTH_REQUIRED", "OPENAI_EXCEL_AUTH_UNAVAILABLE", "OPENAI_EXCEL_AUTH_CHANGED", "OPENAI_EXCEL_AUTH_INVALID":
		return true
	}
	return false
}
