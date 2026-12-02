//go:build unit

package handler

import "github.com/Wei-Shaw/sub2api/internal/service"

func issue1085Accounts() []service.Account {
	return []service.Account{{ID: 42, Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey,
		Status: service.StatusActive, Schedulable: true, Concurrency: 1,
		Credentials: map[string]any{"base_url": "https://fixture.invalid", "api_key": "fixture-upstream"}}}
}
