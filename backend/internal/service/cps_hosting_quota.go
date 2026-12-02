package service

import (
	"context"
	"encoding/json"
	"maps"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

type cpsHostingQuotaSession struct {
	client     *cpsHostingClient
	binding    *VM2APIAccountBinding
	account    *cpsHostingAccount
	connection VM2APIConnection
}

type cpsHostingQuotaWindow struct {
	Key           string   `json:"key"`
	LimitID       string   `json:"limitId"`
	WindowSeconds *int64   `json:"windowSeconds"`
	UsedPercent   *float64 `json:"usedPercent"`
	LimitReached  bool     `json:"limitReached"`
}

type cpsHostingQuotaView struct {
	Windows      []cpsHostingQuotaWindow `json:"windows"`
	LimitReached bool                    `json:"limitReached"`
	Credits      *struct {
		HasCredits bool    `json:"hasCredits"`
		Unlimited  bool    `json:"unlimited"`
		Balance    *string `json:"balance"`
	} `json:"credits"`
}

func cpsHostingQuotaUnsupported() error {
	return infraerrors.New(http.StatusNotImplemented, "CPS_HOSTING_QUOTA_UNSUPPORTED", "CPS 托管暂不支持此额度操作")
}

func cpsHostingQuotaResponseError() error {
	return infraerrors.New(http.StatusBadGateway, "CPS_HOSTING_QUOTA_RESPONSE_INVALID", "CPS 托管额度接口返回不兼容响应")
}

// nil 会话仅表示原 VM 协议；CPS 绑定失败不能回落到 VM 或本地 OAuth。
func (s *VM2APIService) cpsQuotaSession(ctx context.Context, account *Account) (*cpsHostingQuotaSession, error) {
	binding, connection, current, err := s.accountManagementBinding(ctx, account)
	if err != nil {
		return nil, err
	}
	if connection.HostingProvider() == ExternalHostingProviderVM2API {
		return nil, nil
	}
	if connection.HostingProvider() != ExternalHostingProviderCPS || current.Platform != PlatformOpenAI || !current.IsOpenAIOAuthLike() || current.IsShadow() {
		return nil, cpsHostingQuotaUnsupported()
	}
	if binding.AccountID != account.ID || current.ID != account.ID {
		return nil, ErrVM2APIChanged
	}
	client, err := s.cpsHostingClient(connection)
	if err != nil {
		return nil, err
	}
	remote, err := s.verifyCPSHostingBinding(ctx, current, binding, connection, client)
	if err != nil {
		return nil, err
	}
	snapshot := *binding
	snapshot.ProviderState = maps.Clone(binding.ProviderState)
	return &cpsHostingQuotaSession{client: client, binding: &snapshot, account: remote, connection: *connection}, nil
}

func (s *VM2APIService) cpsQuotaSessionCurrent(ctx context.Context, account *Account, session *cpsHostingQuotaSession) error {
	binding, connection, _, err := s.accountManagementBinding(ctx, account)
	if err != nil {
		return err
	}
	old := session.binding
	if connection.HostingProvider() != ExternalHostingProviderCPS || connection.BaseURL != session.connection.BaseURL ||
		connection.ManagementKeyCiphertext != session.connection.ManagementKeyCiphertext || binding.Generation != old.Generation || binding.ConnectionID != old.ConnectionID ||
		binding.KeyID != old.KeyID || binding.KeyCiphertext != old.KeyCiphertext || binding.IdentityDigest != old.IdentityDigest ||
		binding.ProviderState["remote_account_id"] != old.ProviderState["remote_account_id"] || binding.ProviderState["remote_group_id"] != old.ProviderState["remote_group_id"] {
		return ErrVM2APIChanged
	}
	return nil
}

func (session *cpsHostingQuotaSession) readQuota(ctx context.Context, force bool) (*OpenAIQuotaUsage, error) {
	if !session.account.Capabilities.Quota || force && !session.account.Capabilities.QuotaRefresh {
		return nil, cpsHostingQuotaUnsupported()
	}
	id := session.binding.ProviderState["remote_account_id"]
	method, path := http.MethodGet, "/api/admin/accounts/quota?accountId="+url.QueryEscape(id)
	var body any
	if force {
		method, path, body = http.MethodPost, "/api/admin/accounts/quota/refresh", map[string]string{"accountId": id}
	}
	var reply struct {
		Account cpsHostingAccount `json:"account"`
	}
	if err := session.client.call(ctx, method, path, body, &reply); err != nil {
		return nil, err
	}
	if reply.Account.ID != id || !cpsHostingIdentityMatches(&reply.Account, session.binding) {
		return nil, cpsHostingQuotaResponseError()
	}
	return cpsHostingOpenAIUsage(&reply.Account)
}

func cpsHostingOpenAIUsage(account *cpsHostingAccount) (*OpenAIQuotaUsage, error) {
	var quota cpsHostingQuotaView
	if json.Unmarshal(account.Quota, &quota) != nil || quota.Windows == nil {
		return nil, cpsHostingQuotaResponseError()
	}
	usage := &OpenAIQuotaUsage{PlanType: account.PlanType, Email: account.Email, AccountID: account.AccountID,
		UserID: account.UserID, FetchedAt: time.Now().Unix()}
	if quota.Credits != nil {
		usage.Credits = &OpenAICredits{HasCredits: quota.Credits.HasCredits, Unlimited: quota.Credits.Unlimited, Balance: quota.Credits.Balance}
	}
	limits := &OpenAIRateLimit{Allowed: true}
	for _, raw := range quota.Windows {
		// Spark 等独立桶不能冒充账号全局 5h/7d 额度；primary/secondary 只表示协议槽位。
		if !strings.EqualFold(strings.TrimSpace(raw.LimitID), "codex") {
			continue
		}
		window, err := cpsHostingOpenAIWindow(raw)
		if err != nil {
			return nil, err
		}
		if window == nil {
			continue
		}
		switch {
		case window.LimitWindowSeconds >= 17100 && window.LimitWindowSeconds <= 18900:
			if limits.PrimaryWindow != nil {
				return nil, cpsHostingQuotaResponseError()
			}
			limits.PrimaryWindow = window
		case window.LimitWindowSeconds >= 574560 && window.LimitWindowSeconds <= 635040:
			if limits.SecondaryWindow != nil {
				return nil, cpsHostingQuotaResponseError()
			}
			limits.SecondaryWindow = window
		default:
			continue
		}
		if raw.LimitReached || window.UsedPercent >= 100 {
			limits.Allowed, limits.LimitReached = false, true
		}
	}
	if limits.PrimaryWindow != nil || limits.SecondaryWindow != nil {
		usage.RateLimit = limits
	}
	return usage, nil
}

func cpsHostingOpenAIWindow(raw cpsHostingQuotaWindow) (*OpenAIRateLimitWindow, error) {
	if raw.WindowSeconds == nil || raw.UsedPercent == nil {
		return nil, nil
	}
	if *raw.WindowSeconds <= 0 || math.IsNaN(*raw.UsedPercent) || math.IsInf(*raw.UsedPercent, 0) || *raw.UsedPercent < 0 || *raw.UsedPercent > 100 {
		return nil, cpsHostingQuotaResponseError()
	}
	// CPS 当前只返回无时区的 resetAtDisplay，不能猜测其为 UTC 并制造倒计时。
	return &OpenAIRateLimitWindow{UsedPercent: *raw.UsedPercent, LimitWindowSeconds: *raw.WindowSeconds}, nil
}

func (s *VM2APIService) cpsQueryOpenAIQuota(ctx context.Context, account *Account, session *cpsHostingQuotaSession) (*OpenAIQuotaUsage, error) {
	usage, err := session.readQuota(ctx, true)
	if err != nil {
		return nil, err
	}
	if session.account.Capabilities.ResetCredits {
		usage.RateLimitResetCredits, err = session.readResetCredits(ctx)
		if err != nil {
			return nil, err
		}
	}
	if err := s.cpsQuotaSessionCurrent(ctx, account, session); err != nil {
		return nil, err
	}
	return usage, nil
}
