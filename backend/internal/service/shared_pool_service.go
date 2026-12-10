package service

import (
	"context"
	"maps"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

type SharedPoolService struct {
	repo        SharedPoolRepository
	accounts    AccountRepository
	groups      GroupRepository
	admin       AdminService
	protection  *AntiDegradeService
	earnings    SharedPoolEarningsRepository
	invalidator TokenCacheInvalidator
}

func NewSharedPoolService(repo SharedPoolRepository, accounts AccountRepository, groups GroupRepository, admin AdminService,
	protection *AntiDegradeService, earnings SharedPoolEarningsRepository, invalidator TokenCacheInvalidator) *SharedPoolService {
	return &SharedPoolService{repo: repo, accounts: accounts, groups: groups, admin: admin, protection: protection, earnings: earnings, invalidator: invalidator}
}

func (s *SharedPoolService) OwnedAccount(ctx context.Context, ownerID, id int64) (*SharedPoolAccountRecord, *Account, error) {
	record, err := s.repo.GetSharedAccount(ctx, ownerID, id)
	if err != nil {
		return nil, nil, err
	}
	account, err := s.accounts.GetByID(ctx, id)
	return record, account, err
}

func (s *SharedPoolService) Create(ctx context.Context, userID int64, in SharedPoolAccountInput) (*SharedPoolAccountView, error) {
	exclusive := in.Exclusive != nil && *in.Exclusive
	if exclusive {
		in.Enabled, in.DispatchConsent = false, false
	}
	if in.Enabled && !in.DispatchConsent {
		return nil, infraerrors.BadRequest("SHARED_DISPATCH_CONSENT_REQUIRED", "启用账号前，请明确授权账号参与平台调度")
	}
	dailyCooldown, err := normalizeSharedDailyCooldown(in.DailyCooldown)
	if err != nil {
		return nil, err
	}
	cfg, err := s.repo.SharedSettings(ctx)
	if err != nil {
		return nil, err
	}
	if err = validateSharedAccountInput(in, cfg); err != nil {
		return nil, err
	}
	credentials, err := sanitizeSharedCredentials(in.Platform, in.Type, in.Credentials)
	if err != nil {
		return nil, err
	}
	fingerprint, err := sharedCredentialFingerprint(in.Platform, in.Type, credentials)
	if err != nil {
		return nil, err
	}
	extra := map[string]any{SharedPoolOwnerKey: userID, SharedPoolEnabledKey: in.Enabled, SharedPoolAdminDisabledKey: false, SharedPoolDispatchConsentKey: in.DispatchConsent}
	if in.UpstreamCostGuard != nil {
		if err := ValidateUpstreamCostGuardConfig(*in.UpstreamCostGuard); err != nil {
			return nil, err
		}
		extra[UpstreamCostGuardExtraKey] = *in.UpstreamCostGuard
	}
	if err := applySharedCreateGatewayOptions(in, credentials, extra); err != nil {
		return nil, err
	}
	if in.WebSearchEmulation != nil {
		extra[featureKeyWebSearchEmulation] = *in.WebSearchEmulation
	}
	if exclusive {
		extra[ExclusiveModeKey] = true
	}
	if in.ExecutionMode != nil {
		extra[AccountExecutionModeExtraKey] = *in.ExecutionMode
	}
	if in.VM2APIConnectionID != nil {
		extra[VM2APIConnectionIDExtraKey] = *in.VM2APIConnectionID
	}
	if (&Account{Extra: extra}).IsVM2APIExecution() {
		if in.ProxyURL != nil && strings.TrimSpace(*in.ProxyURL) != "" {
			return nil, infraerrors.BadRequest("VM2API_LOCAL_PROXY_UNSUPPORTED", "VM 出口由托管连接配置")
		}
		extra[ProxyModeExtraKey] = "direct"
	}
	if dailyCooldown != nil {
		extra[DailyCooldownExtraKey] = dailyCooldown.ExtraValue()
	}
	if in.CodexTicketEnabled != nil {
		extra[OpenAICodexTicketEnabledExtraKey] = *in.CodexTicketEnabled
	}
	bpsExtra, err := sharedExcelBPSExtra(in, &Account{Platform: in.Platform, Type: in.Type, Credentials: credentials})
	if err != nil {
		return nil, err
	}
	if bpsExtra != nil {
		replaceExcelBPSExtra(extra, bpsExtra)
	}
	prismExtra, err := sharedPrismBrowserExtra(in, &Account{Platform: in.Platform, Type: in.Type, Credentials: credentials})
	if err != nil {
		return nil, err
	}
	for key, value := range prismExtra {
		extra[key] = value
	}
	if in.OpenAIRequestTimezone != nil {
		extra[openAIRequestTimezoneExtraKey] = *in.OpenAIRequestTimezone
	}
	if in.OpenAIRPMLimit != nil {
		extra["base_rpm"] = *in.OpenAIRPMLimit
	}
	if in.OpenAIImageSizeTiers != nil {
		extra[AccountExtraOpenAIImageSizeTiers] = *in.OpenAIImageSizeTiers
	}
	if in.ImageInputModels != nil {
		extra[imageInputModelsExtraKey] = *in.ImageInputModels
		if err := normalizeAccountModelCapabilities(extra); err != nil {
			return nil, err
		}
	}
	proxyID, err := s.applyProxy(ctx, userID, in.ProxyURL, extra)
	if err != nil {
		return nil, err
	}
	if (&Account{Extra: extra}).IsVM2APIExecution() {
		extra[ProxyModeExtraKey] = "direct"
		delete(extra, RandomProxyEmptyPoolPolicyExtraKey)
	}
	a, err := buildAccountForCreate(&CreateAccountInput{Name: strings.TrimSpace(in.Name), Platform: in.Platform, Type: in.Type,
		Concurrency: in.Concurrency, Priority: cfg.DefaultPriority, Credentials: credentials, ProxyID: proxyID}, extra)
	if err != nil {
		return nil, err
	}
	if err := s.prepareSharedDispatch(ctx, cfg, a, in.DispatchConsent); err != nil {
		return nil, err
	}
	if err := s.vm2apiRuntime().ValidateAccount(ctx, a); err != nil {
		return nil, err
	}
	if err := s.prepareExcelGrantActivation(ctx, a); err != nil {
		return nil, err
	}
	if err := prepareAccountAdmission(ctx, s.accounts, a); err != nil {
		return nil, err
	}
	persist := func() error { return s.repo.CreateSharedAccount(ctx, a, userID, fingerprint) }
	if in.ProtectionEnabled && !a.IsVM2APIExecution() {
		err = s.protection.CreateProtectedAccount(ctx, a, persist)
	} else {
		a.Extra[AntiDegradationExtraKey] = false
		err = persist()
	}
	if err != nil {
		return nil, err
	}
	// 与管理员创建一致，授权信息由现有服务设置上游隐私，禁止客户端伪造 privacy_mode。
	s.ensureSharedPrivacy(ctx, a)
	return s.Get(ctx, userID, a.ID)
}

func (s *SharedPoolService) Update(ctx context.Context, userID, id int64, in SharedPoolAccountInput) (*SharedPoolAccountView, error) {
	record, a, err := s.OwnedAccount(ctx, userID, id)
	if err != nil {
		return nil, err
	}
	if (in.ExecutionMode != nil && *in.ExecutionMode != a.ExecutionMode()) ||
		(in.VM2APIConnectionID != nil && *in.VM2APIConnectionID != a.GetExtraString(VM2APIConnectionIDExtraKey)) {
		return nil, infraerrors.Forbidden("SHARED_EXECUTION_ADMIN_ONLY", "托管模式和连接由管理员导入规则设置")
	}
	dailyCooldown, err := normalizeSharedDailyCooldown(in.DailyCooldown)
	if err != nil {
		return nil, err
	}
	if in.CodexTicketEnabled != nil && !(in.ExecutionMode != nil && *in.ExecutionMode == AccountExecutionModeVM2API && !*in.CodexTicketEnabled) {
		return nil, infraerrors.Forbidden("SHARED_CODEX_TICKET_ADMIN_ONLY", "打票功能由管理员统一控制")
	}
	if in.Platform != a.Platform || in.Type != a.Type {
		return nil, infraerrors.BadRequest("SHARED_IDENTITY_IMMUTABLE", "平台和认证类型不能修改，请重新创建账号")
	}
	if in.Exclusive != nil && *in.Exclusive != ExclusiveAccountSelected(a) {
		return nil, infraerrors.BadRequest("SHARED_SWITCH_SEPARATE", "请通过独享开关修改账号用途")
	}
	cfg, err := s.repo.SharedSettings(ctx)
	if err != nil {
		return nil, err
	}
	if err = validateSharedAccountInput(in, cfg); err != nil {
		return nil, err
	}
	if in.ProtectionEnabled != a.AntiDegradationEnabled() || in.Enabled != record.Enabled || (in.DispatchConsent && !SharedPoolDispatchConsented(a)) {
		return nil, infraerrors.BadRequest("SHARED_SWITCH_SEPARATE", "请在账号卡片上单独操作共享和保护开关，刷新后重试")
	}
	input := SharedPoolAccountUpdate{Name: strings.TrimSpace(in.Name), Concurrency: in.Concurrency,
		CodexRequestCompression:   in.CodexRequestCompression,
		UpstreamCostGuardRevision: in.UpstreamCostGuardRevision,
		UpstreamCostGuard:         in.UpstreamCostGuard,
		OpenAIChatSessionID:       in.OpenAIChatSessionID,
		OpenAIRPMLimit:            in.OpenAIRPMLimit,
		WebSearchEmulation:        in.WebSearchEmulation,
		OpenAIImageSizeTiers:      in.OpenAIImageSizeTiers,
		ImageInputModels:          in.ImageInputModels,
		ProxyChanged:              in.ProxyURL != nil, DailyCooldown: dailyCooldown, OpenAIRequestTimezone: in.OpenAIRequestTimezone}
	if input.AccountSchedulingThreshold, err = sharedInputSchedulingThreshold(in); err != nil {
		return nil, err
	}
	targetVM := a.IsVM2APIExecution()
	if in.ExecutionMode != nil {
		targetVM = *in.ExecutionMode == AccountExecutionModeVM2API
	}
	if targetVM && in.ProxyURL != nil && strings.TrimSpace(*in.ProxyURL) != "" {
		return nil, infraerrors.BadRequest("VM2API_LOCAL_PROXY_UNSUPPORTED", "VM 出口由托管连接配置")
	}
	if targetVM && input.ProxyChanged {
		input.ExecutionExtra = map[string]any{ProxyModeExtraKey: "direct"}
	}
	if in.ExecutionMode != nil || in.VM2APIConnectionID != nil {
		next := *a
		next.Extra = maps.Clone(a.Extra)
		if next.Extra == nil {
			next.Extra = map[string]any{}
		}
		if in.ExecutionMode != nil {
			next.Extra[AccountExecutionModeExtraKey] = *in.ExecutionMode
		}
		if in.VM2APIConnectionID != nil {
			next.Extra[VM2APIConnectionIDExtraKey] = *in.VM2APIConnectionID
		}
		if next.IsVM2APIExecution() && !a.IsVM2APIExecution() {
			if (in.ExcelBPSEnabled != nil && *in.ExcelBPSEnabled) || (in.PrismBrowserEnabled != nil && *in.PrismBrowserEnabled) {
				return nil, infraerrors.BadRequest("VM2API_EXECUTION_CONFLICT", "VM 与本地执行策略互斥")
			}
			for _, key := range vm2APILocalExecutionKeys {
				next.Extra[key] = false
			}
		}
		if len(in.Credentials) > 0 {
			next.Credentials = in.Credentials
		}
		if next.IsVM2APIExecution() && in.ProxyURL != nil {
			if strings.TrimSpace(*in.ProxyURL) != "" {
				return nil, infraerrors.BadRequest("VM2API_LOCAL_PROXY_UNSUPPORTED", "VM 出口由托管连接配置")
			}
			next.ProxyID = nil
			next.Extra[ProxyModeExtraKey] = "direct"
		}
		// 共享池没有对已有账号重新授权的入口，退出 VM 时仍需同一次提交新的本地凭证。
		if err := validateVM2APIExecutionChangeWithPolicy(ctx, s.vm2apiRuntime(), a, &next, true); err != nil {
			return nil, err
		}
		input.ExecutionExtra = map[string]any{AccountExecutionModeExtraKey: next.ExecutionMode(), VM2APIConnectionIDExtraKey: next.GetExtraString(VM2APIConnectionIDExtraKey)}
		if next.IsVM2APIExecution() {
			input.ExecutionExtra[ProxyModeExtraKey] = "direct"
			for _, key := range vm2APILocalExecutionKeys {
				input.ExecutionExtra[key] = false
			}
		}
	}
	if in.OpenAIRequestTimezone != nil {
		if err := ValidateOpenAIRequestTimezoneExtra(in.Platform, map[string]any{openAIRequestTimezoneExtraKey: *in.OpenAIRequestTimezone}); err != nil {
			return nil, err
		}
	}
	if input.PrismBrowserExtra, err = sharedPrismBrowserExtra(in, a); err != nil {
		return nil, err
	}
	input.PrismBrowserChanged = in.PrismBrowserEnabled != nil
	if input.ProxyChanged {
		input.ProxyID, err = s.applyProxy(ctx, userID, in.ProxyURL, map[string]any{})
		if err != nil {
			return nil, err
		}
	}
	if len(in.Credentials) > 0 {
		input.Credentials, err = sanitizeSharedCredentials(in.Platform, in.Type, in.Credentials)
		if err != nil {
			return nil, err
		}
		input.Fingerprint, err = sharedCredentialFingerprint(in.Platform, in.Type, input.Credentials)
		if err != nil {
			return nil, err
		}
	}
	updated := *a
	updated.Extra = maps.Clone(a.Extra)
	if updated.Extra == nil {
		updated.Extra = map[string]any{}
	}
	for key, value := range input.ExecutionExtra {
		updated.Extra[key] = value
	}
	if input.Credentials != nil {
		updated.Credentials = input.Credentials
	}
	if input.ProxyChanged {
		updated.ProxyID = input.ProxyID
	}
	for key, value := range input.PrismBrowserExtra {
		updated.Extra[key] = value
	}
	if in.ExcelBPSEnabled != nil {
		input.ExcelBPSChanged = true
		if input.ExcelBPSExtra, err = sharedExcelBPSExtra(in, &updated); err != nil {
			return nil, err
		}
	}
	if input.ExcelBPSChanged || input.Credentials != nil {
		updated.Extra = maps.Clone(updated.Extra)
		if updated.Extra == nil {
			updated.Extra = map[string]any{}
		}
		if input.ExcelBPSChanged {
			replaceExcelBPSExtra(updated.Extra, input.ExcelBPSExtra)
		}
		if err := s.prepareExcelGrantActivation(ctx, &updated); err != nil {
			return nil, err
		}
		if updated.Extra[excelBPSExtraKey] == true {
			input.ExcelBPSChanged = true
			input.ExcelBPSExtra = excelBPSManagedOptionsExtra(updated.Extra)
			input.ExcelBPSExtra[ExcelBPSAuthorizationPendingKey] = updated.Extra[ExcelBPSAuthorizationPendingKey] == true
		} else if input.ExcelBPSChanged {
			if input.ExcelBPSExtra == nil {
				input.ExcelBPSExtra = map[string]any{}
			}
			input.ExcelBPSExtra[ExcelBPSAuthorizationPendingKey] = false
		} else if input.Credentials != nil && a.Extra[ExcelBPSAuthorizationPendingKey] == true {
			input.ExcelBPSChanged = true
			input.ExcelBPSExtra = map[string]any{ExcelBPSAuthorizationPendingKey: false}
		}
	}
	if err := ValidateAccountExecutionPolicy(&updated); err != nil {
		return nil, err
	}
	if input.UpstreamCostGuard != nil {
		if err := ValidateUpstreamCostGuardConfig(*input.UpstreamCostGuard); err != nil {
			return nil, err
		}
	}
	if input.OpenAIRPMLimit != nil {
		updated.Extra["base_rpm"] = *input.OpenAIRPMLimit
	}
	if err := validateOpenAIRPMExtra(&updated, updated.Extra); err != nil {
		return nil, err
	}
	if err = s.repo.UpdateSharedAccount(ctx, userID, id, input); err != nil {
		return nil, err
	}
	if input.Credentials != nil {
		updated, e := s.accounts.GetByID(ctx, id)
		if s.invalidator != nil {
			cacheCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			_ = s.invalidator.InvalidateToken(cacheCtx, a)
			if e == nil {
				_ = s.invalidator.InvalidateToken(cacheCtx, updated)
			}
			cancel()
		}
		if e == nil {
			s.ensureSharedPrivacy(ctx, updated)
		}
	}
	return s.Get(ctx, userID, id)
}

// sharedExcelBPSExtra 校验并生成 BPS 整族配置；未开启时返回 nil。子选项只在开启时生效。
func sharedExcelBPSExtra(in SharedPoolAccountInput, account *Account) (map[string]any, error) {
	if in.ExcelBPSEnabled == nil || !*in.ExcelBPSEnabled {
		if in.ExcelBPSOptions != nil {
			return nil, infraerrors.BadRequest("EXCEL_BPS_OPTIONS_REQUIRE_ENABLED", "Excel / BPS 子选项需要先开启协议")
		}
		return nil, nil
	}
	candidate := *account
	candidate.Extra = map[string]any{excelBPSExtraKey: true}
	if !candidate.IsExcelBPSEnabled() {
		return nil, infraerrors.BadRequest("EXCEL_BPS_UNSUPPORTED_ACCOUNT", "Excel / BPS 协议仅支持 OpenAI OAuth 账号")
	}
	options := ExcelBPSOptions{}
	if in.ExcelBPSOptions != nil {
		options = *in.ExcelBPSOptions
	}
	options, err := normalizeExcelBPSOptions(options)
	if err != nil {
		return nil, err
	}
	if options.AutoMoveOn403 || options.TargetGroupID != nil {
		return nil, infraerrors.Forbidden("SHARED_BPS_GROUP_ADMIN_ONLY", "共享池账号分组由管理员管理")
	}
	return excelBPSExtra(options), nil
}

func (s *SharedPoolService) ensureSharedPrivacy(ctx context.Context, a *Account) {
	if a.IsVM2APIExecution() {
		return
	}
	if a.Type != AccountTypeOAuth || (a.Platform != PlatformOpenAI && a.Platform != PlatformAntigravity) {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if err := ResolveRandomProxyFromSource(ctx, a, s.accounts); err != nil {
		return
	}
	if a.Platform == PlatformOpenAI {
		s.admin.EnsureOpenAIPrivacy(ctx, a)
	} else {
		s.admin.EnsureAntigravityPrivacy(ctx, a)
	}
}

func (s *SharedPoolService) SetEnabled(ctx context.Context, userID, id int64, enabled bool, consent *bool) error {
	return s.setSharedEnabled(ctx, userID, id, enabled, consent)
}

func (s *SharedPoolService) SetProtection(ctx context.Context, userID, id int64, enabled, confirm bool) error {
	if _, _, err := s.OwnedAccount(ctx, userID, id); err != nil {
		return err
	}
	_, err := s.protection.SetProtection(ctx, id, enabled, confirm)
	return err
}

func (s *SharedPoolService) Assign(ctx context.Context, id int64, groups *[]int64, disabled *bool) error {
	return s.AdminSetAccountState(ctx, id, SharedPoolAccountState{GroupIDs: groups, AdminDisabled: disabled})
}

func (s *SharedPoolService) AdminSetAccountState(ctx context.Context, id int64, state SharedPoolAccountState) error {
	if state.Priority != nil && (*state.Priority < 0 || *state.Priority > 100) {
		return infraerrors.BadRequest("INVALID_SHARED_PRIORITY", "共享账号优先级须为0至100")
	}
	if state.OwnerID != 0 || state.DispatchConsent != nil || state.DefaultGroupIDs != nil || state.AdmissionPrecheck != nil {
		return infraerrors.Forbidden("SHARED_STATE_FORBIDDEN", "管理员不能代替账号所有者授权")
	}
	if state.SubscriptionTier == nil && (state.Enabled == nil || !*state.Enabled) {
		return s.repo.SetSharedAccountState(ctx, id, state)
	}
	record, account, err := s.OwnedAccount(ctx, 0, id)
	if err != nil {
		return err
	}
	if state.Enabled != nil && *state.Enabled {
		if _, modern := account.Extra[SharedPoolDispatchConsentKey]; modern && !SharedPoolDispatchConsented(account) {
			return infraerrors.Forbidden("SHARED_DISPATCH_CONSENT_REQUIRED", "启用账号前，请账号所有者先授权参与平台调度")
		}
		if record.AdminDisabled && (state.AdminDisabled == nil || *state.AdminDisabled) {
			return infraerrors.Forbidden("SHARED_ADMIN_DISABLED", "请先取消管理员停用状态")
		}
	}
	if state.SubscriptionTier != nil {
		value, err := NormalizeSharedPoolTierOverride(account.Platform, account.Type, *state.SubscriptionTier)
		if err != nil {
			return err
		}
		state.SubscriptionTier = &value
		copy := *account
		copy.Extra = make(map[string]any, len(account.Extra)+1)
		for key, value := range account.Extra {
			copy.Extra[key] = value
		}
		copy.Extra[SharedPoolSubscriptionTierKey] = value
		account = &copy
	}
	if state.Enabled != nil && *state.Enabled && state.GroupIDs == nil && !record.Assigned && len(account.GroupIDs) == 0 && SharedPoolDispatchConsented(account) {
		settings, err := s.repo.SharedSettings(ctx)
		if err != nil {
			return err
		}
		groupIDs, err := s.initialSharedGroups(ctx, settings, account)
		if err != nil {
			return err
		}
		groupIDs, err = s.prepareSharedAdmissionState(ctx, account, &state, groupIDs)
		if err != nil {
			return err
		}
		state.DefaultGroupIDs = groupIDs
	}
	return s.repo.SetSharedAccountState(ctx, id, state)
}

func (s *SharedPoolService) Remove(ctx context.Context, userID, id int64) error {
	return s.repo.RemoveSharedAccount(ctx, userID, id)
}

func validateSharedAccountInput(in SharedPoolAccountInput, cfg *SharedPoolSettings) error {
	if in.CodexRequestCompression != nil && (in.Platform != PlatformOpenAI || in.Type != AccountTypeOAuth) {
		return infraerrors.BadRequest("INVALID_CODEX_REQUEST_COMPRESSION", "Codex 请求压缩仅适用于 OpenAI OAuth 共享账号")
	}
	if _, err := sharedInputSchedulingThreshold(in); err != nil {
		return err
	}
	if in.OpenAIChatSessionID != nil {
		if err := validateAccountGatewayPatch(&Account{Platform: in.Platform, Type: in.Type}, map[string]any{OpenAIChatSessionIDExtraKey: *in.OpenAIChatSessionID}, nil); err != nil {
			return err
		}
	}
	if in.ImageInputModels != nil {
		if err := validateAccountModelCapabilities(&Account{Platform: in.Platform, Type: in.Type}, map[string]any{imageInputModelsExtraKey: *in.ImageInputModels}); err != nil {
			return err
		}
	}
	if in.OpenAIRPMLimit != nil {
		if in.Platform != PlatformOpenAI || in.Type != AccountTypeOAuth {
			return invalidGatewayOptions()
		}
		if err := ValidateOpenAIRPMLimit(*in.OpenAIRPMLimit); err != nil {
			return err
		}
	}
	if in.WebSearchEmulation != nil {
		if err := validateAccountGatewayPatch(&Account{Platform: in.Platform, Type: in.Type}, map[string]any{featureKeyWebSearchEmulation: *in.WebSearchEmulation}, nil); err != nil {
			return err
		}
	}
	if in.OpenAIImageSizeTiers != nil {
		if in.Platform != PlatformOpenAI {
			return infraerrors.BadRequest("INVALID_IMAGE_SIZE_TIERS", "生图尺寸档位仅适用于 OpenAI")
		}
		if err := ValidateOpenAIImageSizeTiersExtra(map[string]any{AccountExtraOpenAIImageSizeTiers: *in.OpenAIImageSizeTiers}); err != nil {
			return err
		}
	}
	if strings.TrimSpace(in.Name) == "" || len([]rune(in.Name)) > 100 {
		return infraerrors.BadRequest("INVALID_NAME", "账号名称需为1至100个字符")
	}
	if !sharedPlatformSupported(in.Platform) || (in.Type != AccountTypeOAuth && in.Type != AccountTypeAPIKey) {
		return infraerrors.BadRequest("INVALID_PLATFORM", "该平台或认证方式暂不支持共享")
	}
	if in.Concurrency < 1 || in.Concurrency > cfg.MaxConcurrency {
		return infraerrors.BadRequest("INVALID_CONCURRENCY", "并发数超出平台允许范围")
	}
	if in.CodexTicketEnabled != nil {
		return validateSharedCodexTicketAccount(&Account{Platform: in.Platform, Type: in.Type})
	}
	return nil
}

func sharedPlatformSupported(platform string) bool {
	switch platform {
	case PlatformOpenAI, PlatformAnthropic, PlatformGemini, PlatformAntigravity:
		return true
	}
	return false
}
