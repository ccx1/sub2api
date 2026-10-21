package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/google/uuid"
)

type OpenAIExcelLoginConfig struct {
	Enabled    bool   `json:"enabled"`
	Email      string `json:"email"`
	Password   string `json:"password"`
	TOTPSecret string `json:"totp_secret"`
}

type OpenAIExcelTask struct {
	ID               int64  `json:"id"`
	AccountID        int64  `json:"account_id"`
	Status           string `json:"status"`
	Stage            string `json:"stage"`
	ErrorCode        string `json:"error_code,omitempty"`
	ExpectedRevision string `json:"-"`
	Binding          string `json:"-"`
	ConfigRevision   string `json:"-"`
	LoginCiphertext  string `json:"-"`
}

type OpenAIExcelTaskRepository interface {
	SaveExcelLoginConfig(context.Context, int64, bool, string, string) error
	ClaimExcelTask(context.Context, string) (*OpenAIExcelTask, error)
	GetExcelTask(context.Context, int64, string) (*OpenAIExcelTask, error)
	ProgressExcelTask(context.Context, int64, string, string) error
	FailExcelTask(context.Context, int64, string, string) error
	LatestExcelTask(context.Context, int64) (*OpenAIExcelTask, error)
}

type OpenAIExcelLoginState struct {
	Enabled    bool   `json:"enabled"`
	Email      string `json:"email"`
	Configured bool   `json:"configured"`
}

func (s *OpenAIExcelOAuthService) LoginState(ctx context.Context, id int64) (*OpenAIExcelLoginState, error) {
	reader, ok := s.repo.(interface {
		ReadExcelLoginConfig(context.Context, int64) (bool, string, error)
	})
	if !ok {
		return nil, errors.New("Excel login storage is unavailable")
	}
	enabled, encrypted, err := reader.ReadExcelLoginConfig(ctx, id)
	if err != nil {
		return nil, err
	}
	state := &OpenAIExcelLoginState{Enabled: enabled, Configured: encrypted != ""}
	if encrypted == "" {
		return state, nil
	}
	plain, err := s.encryptor.Decrypt(encrypted)
	var login OpenAIExcelLoginConfig
	if err != nil || json.Unmarshal([]byte(plain), &login) != nil {
		return nil, errors.New("Excel login configuration could not be read")
	}
	state.Email = login.Email
	return state, nil
}

type OpenAIExcelWorkerClaim struct {
	TaskID            int64  `json:"task_id"`
	AccountID         int64  `json:"account_id"`
	OAuthProfile      string `json:"oauth_profile"`
	CredentialMode    string `json:"credential_mode"`
	Engine            string `json:"engine"`
	Email             string `json:"login_email"`
	Password          string `json:"password"`
	TOTPSecret        string `json:"totp_secret"`
	ProxyURL          string `json:"proxy_url"`
	ExpectedWorkspace string `json:"expected_workspace"`
}

func (s *OpenAIExcelOAuthService) taskRepository() (OpenAIExcelTaskRepository, error) {
	repo, ok := s.repo.(OpenAIExcelTaskRepository)
	if !ok {
		return nil, errors.New("Excel authorization task storage is unavailable")
	}
	return repo, nil
}

func (s *OpenAIExcelOAuthService) ConfigureLogin(ctx context.Context, id int64, input OpenAIExcelLoginConfig) error {
	account, err := s.accounts.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if account.Platform != PlatformOpenAI || account.Type != AccountTypeOAuth || account.IsExcelOAuth() {
		return infraerrors.BadRequest("OPENAI_EXCEL_LOGIN_ACCOUNT", "Automatic independent authorization requires a Codex OAuth account")
	}
	input.Email = strings.TrimSpace(input.Email)
	if input.Enabled && (input.Email == "" || input.Password == "" || len(input.Password) > 4096 || len(input.TOTPSecret) > 256) {
		return infraerrors.BadRequest("OPENAI_EXCEL_LOGIN_CONFIG", "Login email and password are required")
	}
	if email := account.GetCredential("email"); input.Enabled && email != "" && !strings.EqualFold(email, input.Email) {
		return infraerrors.BadRequest("OPENAI_EXCEL_LOGIN_IDENTITY", "Login email must match the account")
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return err
	}
	ciphertext, err := s.encryptor.Encrypt(string(raw))
	if err != nil {
		return errors.New("Excel login configuration could not be encrypted")
	}
	repo, err := s.taskRepository()
	if err != nil {
		return err
	}
	return repo.SaveExcelLoginConfig(ctx, id, input.Enabled, ciphertext, uuid.NewString())
}

func (s *OpenAIExcelOAuthService) Claim(ctx context.Context, worker string) (*OpenAIExcelWorkerClaim, error) {
	repo, err := s.taskRepository()
	if err != nil {
		return nil, err
	}
	task, err := repo.ClaimExcelTask(ctx, worker)
	if err != nil || task == nil {
		return nil, err
	}
	account, err := s.accounts.GetByID(ctx, task.AccountID)
	if err != nil {
		return nil, err
	}
	if task.Binding != OpenAIExcelAccountBinding(account) || !account.IsSchedulable() || account.Extra["openai_excel_bps"] != true || account.IsExcelOAuth() {
		_ = repo.FailExcelTask(ctx, task.ID, worker, "account_changed")
		return nil, nil
	}
	plain, err := s.encryptor.Decrypt(task.LoginCiphertext)
	var login OpenAIExcelLoginConfig
	if err != nil || json.Unmarshal([]byte(plain), &login) != nil || !login.Enabled {
		_ = repo.FailExcelTask(ctx, task.ID, worker, "config_invalid")
		return nil, errors.New("Excel login configuration is unavailable")
	}
	if email := account.GetCredential("email"); email != "" && !strings.EqualFold(email, login.Email) {
		_ = repo.FailExcelTask(ctx, task.ID, worker, "account_changed")
		return nil, nil
	}
	proxy, err := s.resolveProxy(ctx, account)
	if err != nil {
		_ = repo.FailExcelTask(ctx, task.ID, worker, "proxy_unavailable")
		return nil, err
	}
	return &OpenAIExcelWorkerClaim{TaskID: task.ID, AccountID: account.ID, OAuthProfile: "excel", CredentialMode: "password_totp", Engine: "local_worker", Email: login.Email, Password: login.Password, TOTPSecret: login.TOTPSecret, ProxyURL: proxy, ExpectedWorkspace: account.GetCredential("chatgpt_account_id")}, nil
}

func (s *OpenAIExcelOAuthService) CompleteTask(ctx context.Context, id int64, worker string, credentials map[string]any) (*OpenAIExcelTask, error) {
	repo, err := s.taskRepository()
	if err != nil {
		return nil, err
	}
	task, err := repo.GetExcelTask(ctx, id, worker)
	if err != nil {
		return nil, err
	}
	if task == nil {
		return nil, infraerrors.Conflict("OPENAI_EXCEL_TASK_STALE", "Authorization task is no longer active")
	}
	account, err := s.accounts.GetByID(ctx, task.AccountID)
	if err != nil {
		return nil, err
	}
	if task.Binding != OpenAIExcelAccountBinding(account) {
		return nil, infraerrors.Conflict("OPENAI_EXCEL_TASK_CHANGED", "Account identity changed while authorizing")
	}
	_, err = s.saveGrant(ctx, OpenAIExcelGrantMutation{AccountID: task.AccountID, ExpectedRevision: task.ExpectedRevision, TaskID: id, WorkerID: worker}, credentials)
	if err != nil {
		return nil, err
	}
	task.Status, task.Stage = "succeeded", "succeeded"
	return task, nil
}

func (s *OpenAIExcelOAuthService) TaskProgress(ctx context.Context, id int64, worker, stage string) error {
	allowed := map[string]bool{"starting": true, "protocol_connecting": true, "password_login": true, "waiting_callback": true, "credentials_ready": true}
	if !allowed[stage] {
		stage = "running"
	}
	repo, err := s.taskRepository()
	if err != nil {
		return err
	}
	return repo.ProgressExcelTask(ctx, id, worker, stage)
}
func (s *OpenAIExcelOAuthService) TaskFail(ctx context.Context, id int64, worker string) error {
	repo, err := s.taskRepository()
	if err != nil {
		return err
	}
	return repo.FailExcelTask(ctx, id, worker, "authorization_failed")
}
func (s *OpenAIExcelOAuthService) TaskState(ctx context.Context, id int64) (*OpenAIExcelTask, error) {
	repo, err := s.taskRepository()
	if err != nil {
		return nil, err
	}
	return repo.LatestExcelTask(ctx, id)
}
