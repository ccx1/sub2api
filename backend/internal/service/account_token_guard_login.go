package service

import (
	"context"
	"errors"
	"maps"
	"strings"
	"time"
)

// 手动登录可更新停用账号的令牌，但不改变其调度、限流、分组或代理设置。
type AccountTokenGuardLoginStore interface {
	FindTokenGuardLoginAccounts(context.Context, string) ([]Account, error)
	ApplyTokenGuardLoginCredentials(context.Context, *Account, map[string]any) (time.Time, error)
}

func (s *AccountTokenGuardService) loginCredential(ctx context.Context, cfg AccountTokenGuardConfig, entry AccountTokenGuardReloginAccount) (int64, bool, error) {
	store, ok := s.accounts.(AccountTokenGuardLoginStore)
	if !ok || s.admin == nil {
		return 0, false, errors.New("登录账号服务不可用")
	}
	account, err := findCredentialLoginAccount(ctx, store, entry.Email)
	if err != nil {
		return 0, false, err
	}
	if account != nil {
		ctx, finish, err := s.beginGuardAccount(ctx, account.ID)
		if err != nil {
			return 0, false, err
		}
		defer finish()
		// 取得账号锁后重读，避免在等待期间使用旧代理和令牌。
		account, err = s.accounts.GetByID(ctx, account.ID)
		if err != nil || !credentialLoginAccountMatches(account, entry.Email) {
			return 0, false, ErrAccountTokenGuardStale
		}
		return s.updateCredentialLogin(ctx, cfg, entry, account, store)
	}
	return s.createCredentialLogin(ctx, cfg, entry, store)
}

func findCredentialLoginAccount(ctx context.Context, store AccountTokenGuardLoginStore, email string) (*Account, error) {
	accounts, err := store.FindTokenGuardLoginAccounts(ctx, email)
	if err != nil {
		return nil, errors.New("读取匹配账号失败，请稍后重试")
	}
	if len(accounts) > 1 {
		return nil, errors.New("该邮箱匹配多个账号，请到账号管理中分别重新授权")
	}
	if len(accounts) == 0 {
		return nil, nil
	}
	if !credentialLoginAccountMatches(&accounts[0], email) {
		return nil, ErrAccountTokenGuardStale
	}
	return guardAccountSnapshot(&accounts[0]), nil
}

func credentialLoginAccountMatches(account *Account, email string) bool {
	if account == nil || !account.IsOpenAIOAuth() || account.IsShadow() {
		return false
	}
	if identityEmail := strings.TrimSpace(account.GetCredential("email")); identityEmail != "" {
		return strings.EqualFold(identityEmail, email)
	}
	return strings.EqualFold(strings.TrimSpace(account.Name), email)
}

func (s *AccountTokenGuardService) updateCredentialLogin(ctx context.Context, cfg AccountTokenGuardConfig, entry AccountTokenGuardReloginAccount, account *Account, store AccountTokenGuardLoginStore) (int64, bool, error) {
	credential, err := s.reloginWithMode(ctx, cfg, entry, account)
	if err != nil {
		return 0, false, err
	}
	credential, err = credentialLoginTokens(credential, entry.Email)
	if err != nil {
		return 0, false, err
	}
	if err := validateCredentialLoginIdentity(account, credential); err != nil {
		return 0, false, err
	}
	if err := s.validateCurrentLoginCredential(ctx, entry); err != nil {
		return 0, false, err
	}
	payload := SanitizeStoredCredentials(PlatformOpenAI, MergeCredentials(account.Credentials, credential))
	if _, err := store.ApplyTokenGuardLoginCredentials(ctx, account, payload); err != nil {
		return 0, false, errors.New("账号已变化或凭据保存失败，请刷新后重新登录")
	}
	if s.invalidator != nil {
		cacheCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		_ = s.invalidator.InvalidateToken(cacheCtx, account)
	}
	s.recordEvent(ctx, account, AccountTokenGuardEventReloginOK, "一键登录成功，已更新凭据并保留账号配置", 0)
	return account.ID, false, nil
}

func (s *AccountTokenGuardService) createCredentialLogin(ctx context.Context, cfg AccountTokenGuardConfig, entry AccountTokenGuardReloginAccount, store AccountTokenGuardLoginStore) (int64, bool, error) {
	input, err := s.credentialLoginCreateInput(ctx, entry.Email)
	if err != nil {
		return 0, false, err
	}
	requestAccount := &Account{Name: entry.Email, Platform: PlatformOpenAI, Type: AccountTypeOAuth,
		ProxyID: input.ProxyID, Extra: maps.Clone(input.Extra)}
	credential, err := s.reloginWithMode(ctx, cfg, entry, requestAccount)
	if err != nil {
		return 0, false, err
	}
	input.Credentials, err = credentialLoginTokens(credential, entry.Email)
	if err != nil {
		return 0, false, err
	}
	// 授权期间其它入口可能已导入同邮箱，不能再创建第二个账号。
	matched, err := findCredentialLoginAccount(ctx, store, entry.Email)
	if err != nil {
		return 0, false, err
	}
	if matched != nil {
		return 0, false, errors.New("登录期间该邮箱已被导入，请刷新后重新登录以更新已有账号")
	}
	if err := ctx.Err(); err != nil {
		return 0, false, err
	}
	if err := s.validateCurrentLoginCredential(ctx, entry); err != nil {
		return 0, false, err
	}
	created, err := s.admin.CreateAccount(ctx, input)
	if err != nil {
		return 0, false, errors.New("登录成功但账号保存失败，请检查导入默认设置后重试")
	}
	if created == nil || created.ID <= 0 {
		return 0, false, errors.New("账号保存结果不完整，请刷新账号列表核实")
	}
	s.recordEvent(ctx, created, AccountTokenGuardEventReloginOK, "一键登录成功，已新增未分组账号", 0)
	return created.ID, true, nil
}

func (s *AccountTokenGuardService) credentialLoginCreateInput(ctx context.Context, email string) (*CreateAccountInput, error) {
	input := &CreateAccountInput{Name: email, Platform: PlatformOpenAI, Type: AccountTypeOAuth,
		Concurrency: 3, Priority: 50, SkipDefaultGroupBind: true}
	// 先应用现有导入默认值，让首次授权和最终账号使用同一代理策略。
	if admin, ok := s.admin.(*adminServiceImpl); ok {
		prepared, err := admin.applyAccountImportDefaults(ctx, input)
		if err != nil {
			return nil, errors.New("读取账号导入默认设置失败")
		}
		if (&Account{Extra: prepared.Extra}).IsVM2APIExecution() {
			return nil, errors.New("一键登录仅支持本地 OAuth 账号，请将导入默认执行模式设置为本地")
		}
		input = prepared
	}
	return input, nil
}

func (s *AccountTokenGuardService) validateCurrentLoginCredential(ctx context.Context, entry AccountTokenGuardReloginAccount) error {
	cfg, err := s.GetConfig(ctx)
	if err != nil {
		return errors.New("重新读取登录凭证失败，未保存账号")
	}
	current, ok := findGuardReloginAccount(cfg, entry.Email)
	if !ok || !current.IsActiveAt(time.Now().Unix()) || current.Password != entry.Password || current.MFASecret != entry.MFASecret {
		return errors.New("登录凭证已被修改、停用或过期，请刷新后重试")
	}
	return nil
}
