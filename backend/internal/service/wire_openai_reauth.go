package service

import (
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/Wei-Shaw/sub2api/internal/pkg/redissession"
	"github.com/redis/go-redis/v9"
)

func ProvideOpenAIExcelOAuthService(repo OpenAIExcelOAuthRepository, accounts AccountRepository, encryptor OpenAICredentialEncryptor, oauth *OpenAIOAuthService, cache OpenAITokenCache) *OpenAIExcelOAuthService {
	return NewOpenAIExcelOAuthService(repo, accounts, encryptor, oauth, cache)
}

// ProvideOpenAIOAuthReauthService wires the durable mailbox/task flow while
// keeping the pure HTTP protocol runner in a separately run worker process.
func ProvideOpenAIOAuthReauthService(
	repo OpenAIOAuthReauthRepository,
	sessionExportRepo OpenAISessionExportRepository,
	adminService AdminService,
	accountRepo AccountRepository,
	openaiOAuthService *OpenAIOAuthService,
	secretEncryptor OpenAICredentialEncryptor,
	cfg *config.Config,
	tokenCacheInvalidator TokenCacheInvalidator,
	runtimeBlocker AccountRuntimeBlocker,
	buildInfo BuildInfo,
	settings SettingRepository,
	redisClient *redis.Client,
	excelGrant *OpenAIExcelOAuthService,
) *OpenAIOAuthReauthService {
	credentialUpdater, _ := accountRepo.(OpenAIOAuthReauthCredentialUpdater)
	svc := NewOpenAIOAuthReauthService(repo, adminService, credentialUpdater, openaiOAuthService, secretEncryptor, cfg != nil && cfg.Totp.EncryptionKeyConfigured, tokenCacheInvalidator, runtimeBlocker)
	if redisClient != nil {
		svc.siwcSessionStore = redissession.New(redisClient, siwcSessionPrefix, openai.SessionTTL)
	}
	svc.SetSessionExportRepository(sessionExportRepo)
	svc.settings = settings
	svc.proxySource = accountRepo
	svc.excelGrant = excelGrant
	if admin, ok := adminService.(*adminServiceImpl); ok {
		admin.openaiOAuthReauth = svc
	}
	svc.configureWorker(cfg, buildInfo)
	if gateway, ok := runtimeBlocker.(*OpenAIGatewayService); ok {
		gateway.excelOAuthReauth = svc
	}
	return svc
}

func ProvideAccountTokenGuardV2Service(repo AccountTokenGuardV2Repository, settings SettingRepository, accounts AdminService, gateway *OpenAIGatewayService, reauth *OpenAIOAuthReauthService, cfg *config.Config) *AccountTokenGuardV2Service {
	svc := NewAccountTokenGuardV2Service(repo, settings, accounts, gateway, reauth)
	if cfg != nil && cfg.RunsBackgroundJobs() {
		svc.Start()
	}
	return svc
}
