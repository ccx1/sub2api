package service

import (
	"context"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/domain"
)

const AccountImportSourceJSON = "json"
const AccountImportSourceTwoFA = "two_fa"
const OAuthImportSchedulingPausedKey = "oauth_import_scheduling_paused"

func isKnownAccountImportPlatform(platform string) bool { return domain.IsConcretePlatform(platform) }

func (s *adminServiceImpl) applyOAuthImportScheduling(ctx context.Context, input *CreateAccountInput, account *Account) error {
	if input.InitialSchedulable != nil {
		account.Schedulable = *input.InitialSchedulable
	}
	if account.Type != AccountTypeOAuth || input.ImportSource == "" || account.IsVM2APIExecution() {
		return nil
	}
	enabled := true
	if s.settingService != nil && s.settingService.settingRepo != nil {
		settings, err := s.settingService.GetAccountImportSettings(ctx)
		if err != nil {
			return err
		}
		choices := settings.JSONImportAutoSchedule
		if input.ImportSource == AccountImportSourceTwoFA {
			choices = settings.TwoFALoginAutoSchedule
		}
		if value, configured := choices[account.Platform]; configured {
			enabled = value
		}
	}
	complete := strings.TrimSpace(account.GetCredential("access_token")) != "" || strings.TrimSpace(account.GetCredential("refresh_token")) != "" || account.IsOpenAIAgentIdentity()
	if !enabled || !complete || input.InitialSchedulable != nil && !*input.InitialSchedulable {
		account.Schedulable = false
		if account.Extra == nil {
			account.Extra = map[string]any{}
		}
		account.Extra[OAuthImportSchedulingPausedKey] = true
	}
	return nil
}
