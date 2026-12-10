package service

import (
	"net/http"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/poolguard"
)

func ValidatePoolErrorGuard(credentials map[string]any) error {
	if _, err := poolguard.Parse(credentials[poolguard.CredentialKey]); err != nil {
		return infraerrors.Newf(http.StatusBadRequest, "INVALID_POOL_ERROR_GUARD", "%s", err)
	}
	if value, ok := credentials["pool_mode"]; ok && value != nil {
		if _, valid := value.(bool); !valid {
			return infraerrors.BadRequest("INVALID_POOL_ERROR_GUARD", "pool_mode must be boolean")
		}
	}
	return nil
}

func validateAccountPoolErrorGuard(account *Account) error {
	if err := ValidatePoolErrorGuard(account.Credentials); err != nil {
		return err
	}
	p, _ := poolguard.Parse(account.Credentials[poolguard.CredentialKey])
	if !p.Enabled {
		return nil
	}
	if account.Type != AccountTypeAPIKey || account.IsShadow() || account.IsVM2APIExecution() {
		return infraerrors.BadRequest("INVALID_POOL_ERROR_GUARD", "pool error protection requires a local API key account")
	}
	return nil
}

func applyAccountImportPoolGuardDefaults(input *CreateAccountInput, settings *AccountImportSettings) {
	if input.Type != AccountTypeAPIKey || (&Account{Type: input.Type, Extra: input.Extra}).IsVM2APIExecution() {
		return
	}
	if input.Credentials == nil {
		input.Credentials = map[string]any{}
	}
	for _, key := range []string{"pool_mode", poolguard.CredentialKey} {
		if _, exists := input.Credentials[key]; !exists {
			if value, configured := settings.Credentials[key]; configured {
				input.Credentials[key] = cloneAccountImportValue(value)
			}
		}
	}
}
