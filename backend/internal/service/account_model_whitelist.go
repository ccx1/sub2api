package service

import (
	"context"
	"encoding/json"
	"maps"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

type AccountModelWhitelistWriter interface {
	ApplyAccountModelWhitelist(context.Context, *Account, map[string]string) error
}

func (s *AccountTestService) SyncUpstreamModelWhitelist(ctx context.Context, account *Account) (*UpstreamModelCatalog, error) {
	if account == nil || account.ID <= 0 || account.IsShadow() || account.IsVM2APIExecution() || account.IsOpenAIAgentIdentity() {
		return nil, newUpstreamModelSyncUnsupportedError("Read-only model sync is unavailable for this account", nil)
	}
	if account.Type == AccountTypeOAuth && (account.Platform == PlatformAntigravity || account.Platform == PlatformGemini) {
		return nil, newUpstreamModelSyncUnsupportedError("This provider cannot discover models without changing OAuth state", nil)
	}
	if account.IsOAuth() && strings.TrimSpace(account.GetCredential("access_token")) == "" && !account.IsExcelBPSEnabled() {
		return nil, newUpstreamModelSyncConfigError("Read-only model discovery requires a current access token", nil)
	}
	writer, ok := s.accountRepo.(AccountModelWhitelistWriter)
	if !ok {
		return nil, newUpstreamModelSyncInternalError("Atomic model sync unavailable", nil)
	}
	models, body, err := s.fetchReadonlyWhitelistModels(ctx, account)
	if err != nil {
		return nil, err
	}
	var page struct {
		HasMore       bool   `json:"has_more"`
		NextPageToken string `json:"nextPageToken"`
	}
	if len(body) > 0 && json.Unmarshal(body, &page) == nil && (page.HasMore || page.NextPageToken != "") {
		return nil, newUpstreamModelSyncUpstreamError("The upstream catalog is incomplete; existing whitelist retained", nil)
	}
	models = dedupeAndSortModelIDs(models)
	if len(models) == 0 {
		return nil, newUpstreamModelSyncUpstreamError("The upstream returned no models", nil)
	}
	mapping := make(map[string]string, len(models))
	for _, model := range models {
		mapping[model] = model
	}
	for alias, target := range account.GetModelMapping() {
		if alias != target && mapping[target] != "" {
			mapping[alias] = target
		}
	}
	changed := !maps.Equal(account.GetModelMapping(), mapping)
	if err := writer.ApplyAccountModelWhitelist(ctx, account, mapping); err != nil {
		return nil, err
	}
	applied := true
	return &UpstreamModelCatalog{Models: models, DiscoverySource: "upstream", Applied: &applied, Changed: &changed}, nil
}

func (s *AccountTestService) fetchReadonlyWhitelistModels(ctx context.Context, account *Account) ([]string, []byte, error) {
	copyAccount := *account
	copyAccount.Credentials = maps.Clone(account.Credentials)
	if err := ResolveRandomProxyFromSource(ctx, &copyAccount, s.accountRepo); err != nil {
		return nil, nil, err
	}
	if account.IsExcelBPSEnabled() && s.openaiGatewayService != nil {
		response, err := s.openaiGatewayService.fetchExcelBPSAccountModelsWithPolicy(ctx, &copyAccount, true)
		if err != nil {
			return nil, nil, err
		}
		models, _, err := extractUpstreamModelCatalog(response.Body, false)
		return models, response.Body, err
	}
	if account.Platform == PlatformGrok && account.IsOAuth() {
		// The API-key builder uses the same declared model endpoint without invoking refresh jobs.
		copyAccount.Type = AccountTypeAPIKey
		copyAccount.Credentials["api_key"] = account.GetCredential("access_token")
	}
	if account.Extra[PrismBrowserEnabledKey] == true {
		return nil, nil, infraerrors.BadRequest("READONLY_MODEL_SYNC_UNSUPPORTED", "Use the account's dedicated managed model catalog")
	}
	return s.fetchUpstreamModelList(ctx, &copyAccount)
}
