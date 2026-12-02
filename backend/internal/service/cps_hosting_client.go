package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type cpsHostingClient struct {
	baseURL, key string
	http         *http.Client
	gate         *vm2apiRequestGate
	gateKey      string
}

func (s *VM2APIService) cpsHostingClient(c *VM2APIConnection) (*cpsHostingClient, error) {
	if c == nil || c.HostingProvider() != ExternalHostingProviderCPS || s.encryptor == nil {
		return nil, cpsHostingFailure("reconcile", "connection_invalid", "CPS 托管连接不可用")
	}
	base, err := validateVM2APIURL(c.BaseURL)
	if err != nil {
		return nil, cpsHostingFailure("reconcile", "connection_invalid", "CPS 地址必须是无凭证、无查询参数的 HTTP(S) 地址")
	}
	key, err := s.encryptor.Decrypt(c.ManagementKeyCiphertext)
	if err != nil || strings.TrimSpace(key) == "" {
		return nil, cpsHostingFailure("reconcile", "credentials_invalid", "CPS 管理密钥不可用")
	}
	client := &cpsHostingClient{baseURL: base, key: key, gate: &s.managementGate,
		http: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	client.gateKey = vm2apiManagementGateKey("cps:"+base, key)
	s.connectionGateKeys.Store(c.ID, client.gateKey)
	return client, nil
}

func cpsHostingFailure(stage, code, message string) error {
	return vm2apiFailure(stage, code, message, code == "sync_pending" || code == "invalid_response")
}

func cpsHostingCallStage(path string) string {
	switch {
	case strings.Contains(path, "/accounts/reset-credits"):
		return "reset_openai_quota"
	case strings.Contains(path, "/accounts/import"):
		return "import_credentials"
	case strings.Contains(path, "/client-keys"):
		return "verify_key"
	case strings.Contains(path, "/account-groups"):
		return "verify_owner"
	case strings.Contains(path, "/quota"):
		return "inspect_vm"
	default:
		return "inspect_vm"
	}
}

// 管理密钥只发给已配置的固定 origin；拒绝重定向及非管理路径。
func (c *cpsHostingClient) call(ctx context.Context, method, path string, body, out any) error {
	parsed, err := url.Parse(path)
	if err != nil || parsed.IsAbs() || parsed.Host != "" || !strings.HasPrefix(parsed.Path, "/api/admin/") ||
		strings.Contains(parsed.Path, "..") || parsed.Fragment != "" || (method != http.MethodGet && method != http.MethodPost) {
		return cpsHostingFailure("reconcile", "connection_invalid", "CPS 管理请求目标无效")
	}
	stage := cpsHostingCallStage(path)
	// CPS 不使用 vm2api 专有令牌桶，只遵循实际 429 的共享冷却。
	if err = c.gate.check(c.gateKey, stage); err != nil {
		return err
	}
	var input io.Reader
	if body != nil {
		raw, marshalErr := json.Marshal(body)
		if marshalErr != nil {
			return cpsHostingFailure(stage, "invalid_response", "CPS 请求编码失败")
		}
		input = bytes.NewReader(raw)
	}
	budget := vm2apiCallTimeout(stage)
	if stage == "import_credentials" {
		budget = vm2apiLongCallTimeout
	}
	callCtx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	request, err := http.NewRequestWithContext(callCtx, method, c.baseURL+path, input)
	if err != nil {
		return cpsHostingFailure(stage, "invalid_response", "CPS 请求构造失败")
	}
	request.Header.Set("x-api-key", c.key)
	request.Header.Set("Content-Type", "application/json")
	response, err := c.http.Do(request)
	if err != nil {
		var dial *net.OpError
		return &vm2apiTransportError{Stage: stage, Cause: err, Unsent: errors.As(err, &dial) && dial.Op == "dial"}
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		failure := &vm2apiHTTPError{Status: response.StatusCode, Stage: stage,
			RetryAfter: vm2apiRetryAfter(response.Header.Get("Retry-After"), time.Now())}
		if response.StatusCode == http.StatusTooManyRequests {
			if failure.RetryAfter < 30*time.Second {
				failure.RetryAfter = 30 * time.Second
			}
			c.gate.cooldown(c.gateKey, failure.RetryAfter)
		}
		return failure
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, (4<<20)+1))
	if err != nil || len(raw) > 4<<20 {
		return cpsHostingFailure(stage, "invalid_response", "CPS 响应读取失败或超过限制")
	}
	var envelope struct {
		Code int             `json:"code"`
		Data json.RawMessage `json:"data"`
	}
	if json.Unmarshal(raw, &envelope) != nil || envelope.Code != 200 || len(envelope.Data) == 0 || string(envelope.Data) == "null" {
		return cpsHostingFailure(stage, "invalid_response", "CPS 返回无效响应")
	}
	if out != nil && json.Unmarshal(envelope.Data, out) != nil {
		return cpsHostingFailure(stage, "invalid_response", "CPS 返回不兼容响应")
	}
	return nil
}

func (s *VM2APIService) TestCPSHostingConnection(ctx context.Context, connection *VM2APIConnection) error {
	client, err := s.cpsHostingClient(connection)
	if err != nil {
		return err
	}
	var result cpsHostingAccountPage
	if err = client.call(ctx, http.MethodGet, "/api/admin/accounts?page=1&pageSize=1", nil, &result); err != nil {
		return err
	}
	if result.Page.Total == nil || *result.Page.Total < 0 || result.Items == nil || len(result.Items) > *result.Page.Total {
		return cpsHostingFailure("inspect_vm", "invalid_response", "CPS 账号管理接口返回不兼容响应")
	}
	if _, err = client.groups(ctx, "Sub2API CPS connection check"); err != nil {
		return err
	}
	if _, err = client.keys(ctx, "Sub2API CPS connection check"); err != nil {
		return err
	}
	return nil
}
