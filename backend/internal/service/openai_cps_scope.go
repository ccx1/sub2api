package service

import (
	"context"

	"github.com/tidwall/gjson"
)

type openAICPSRequestScopeKey struct{}
type openAICPSRequestScope struct {
	model string
}

// CPS 请求模式覆盖聊天及原版支持的生图；范围信息只用于运行时路由。
func WithOpenAICPSRequestScope(ctx context.Context, body []byte) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	model := gjson.GetBytes(body, "model").String()
	if session := gjson.GetBytes(body, "session"); gjson.GetBytes(body, "type").String() == "session.update" && session.IsObject() {
		if sessionModel := session.Get("model").String(); sessionModel != "" {
			model = sessionModel
		}
	}
	return context.WithValue(ctx, openAICPSRequestScopeKey{}, openAICPSRequestScope{model: model})
}

func withOpenAICPSImagesScope(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, openAICPSRequestScopeKey{}, openAICPSRequestScope{})
}

// 只复制运行时标记，Extra 和调度缓存中的账号配置保持独立。
func openAICPSAccountForContext(ctx context.Context, account *Account) *Account {
	if account == nil || !account.IsOpenAICPSModeEnabled() {
		return account
	}
	rawResponses := openAICPSUsesRawResponses(ctx, account)
	if rawResponses == account.openaiCPSRawResponses {
		return account
	}
	copy := *account
	copy.openaiCPSRawResponses = rawResponses
	return &copy
}

func openAICPSAccountsForContext(ctx context.Context, accounts []Account) []Account {
	result := accounts
	for i := range accounts {
		if scoped := openAICPSAccountForContext(ctx, &accounts[i]); scoped != &accounts[i] {
			if len(result) > 0 && &result[0] == &accounts[0] {
				result = append([]Account(nil), accounts...)
			}
			result[i] = *scoped
		}
	}
	return result
}

func carryOpenAICPSRequestScope(selected, latest *Account) *Account {
	if selected == nil || latest == nil {
		return latest
	}
	rawResponses := selected.openaiCPSRawResponses || latest.openaiCPSRawResponses
	if rawResponses == latest.openaiCPSRawResponses {
		return latest
	}
	copy := *latest
	copy.openaiCPSRawResponses = rawResponses
	return &copy
}
