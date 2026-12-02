package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type vm2apiHTTPError struct {
	Status     int
	Stage      string
	Code       string
	RetryAfter time.Duration
}

func (e *vm2apiHTTPError) Error() string {
	switch e.Code {
	case vm2apiLocalCooldownCode:
		return "vm2api 管理接口限流冷却中，等待重试"
	case vm2apiLocalPacingCode:
		return "管理接口调用排队超时，等待重试"
	}
	return fmt.Sprintf("vm2api 管理接口返回 HTTP %d", e.Status)
}
func vm2apiHasStatus(err error, status int) bool {
	var e *vm2apiHTTPError
	return errors.As(err, &e) && e.Status == status
}

type vm2apiClient struct {
	baseURL, key string
	http         *http.Client
	gate         *vm2apiRequestGate
	gateKey      string
	pacingWait   time.Duration
	cache        *vm2apiManagementCache
}

func validateVM2APIURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("vm2api 地址必须是无凭证、无查询参数的 HTTP(S) 地址")
	}
	return strings.TrimRight(u.String(), "/"), nil
}

func newVM2APIClient(c *VM2APIConnection, encryptor SecretEncryptor) (*vm2apiClient, error) {
	if c == nil || c.HostingProvider() != ExternalHostingProviderVM2API {
		return nil, errors.New("该外部托管连接不使用 VM 管理接口")
	}
	base, err := validateVM2APIURL(c.BaseURL)
	if err != nil || encryptor == nil {
		return nil, errors.New("vm2api 连接配置不可用")
	}
	key, err := encryptor.Decrypt(c.ManagementKeyCiphertext)
	if err != nil || key == "" {
		return nil, errors.New("vm2api 管理密钥不可用")
	}
	return &vm2apiClient{baseURL: base, key: key, http: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

// 导入凭据、启动 VM 时 vm2api 要在请求里拉镜像、启动容器并等内核就绪（KVM 冷启动可到 8 分钟），
// 45 秒就放弃会让 sub2api 误判失败并重推凭据；其余管理请求保持短超时。
const (
	vm2apiShortCallTimeout  = 45 * time.Second
	vm2apiMediumCallTimeout = 3 * time.Minute
	vm2apiLongCallTimeout   = 10 * time.Minute
)

func vm2apiCallTimeout(stage string) time.Duration {
	switch stage {
	case "reset_openai_quota":
		return 70 * time.Second
	case "import_credentials", "start_vm":
		return vm2apiLongCallTimeout
	case "create_vm", "stop_vm", "delete_vm", "configure_proxy":
		return vm2apiMediumCallTimeout
	default:
		return vm2apiShortCallTimeout
	}
}

// 远端错误体可能包含账号 Token，只提取白名单错误码，不传播原文。
func (c *vm2apiClient) call(ctx context.Context, method, path string, body any, out any) error {
	return c.callPath(ctx, method, "/api/panel"+path, body, out)
}

func (c *vm2apiClient) callPath(ctx context.Context, method, path string, body any, out any) error {
	return c.callPathHeaders(ctx, method, path, body, out, nil)
}

func (c *vm2apiClient) callHeaders(ctx context.Context, method, path string, body, out any, headers http.Header) error {
	return c.callPathHeaders(ctx, method, "/api/panel"+path, body, out, headers)
}

func (c *vm2apiClient) callPathHeaders(ctx context.Context, method, path string, body, out any, headers http.Header) error {
	stage := vm2apiRequestStage(method, path)
	pacingWait := c.pacingWait
	if pacingWait <= 0 {
		pacingWait = vm2apiSyncPacingWait
	}
	if err := c.gate.acquire(ctx, c.gateKey, stage, pacingWait); err != nil {
		return err
	}
	var input io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return errors.New("vm2api 请求编码失败")
		}
		input = bytes.NewReader(raw)
	}
	// 超时从拿到限速令牌后才开始计算，排队时间不挤占请求本身的时间。
	callCtx, cancel := context.WithTimeout(ctx, vm2apiCallTimeout(stage))
	defer cancel()
	req, err := http.NewRequestWithContext(callCtx, method, c.baseURL+path, input)
	if err != nil {
		return errors.New("vm2api 请求构造失败")
	}
	req.Header.Set("Authorization", "Bearer "+c.key)
	req.Header.Set("Content-Type", "application/json")
	if value := headers.Get("Idempotency-Key"); value != "" {
		req.Header.Set("Idempotency-Key", value)
	}
	resp, err := c.http.Do(req)
	c.forgetAfterMutation(method, path)
	if err != nil {
		// 连接没建立起来时请求一定没有发出；连上之后的中断、超时则不知道远端是否已执行。
		var dial *net.OpError
		unsent := errors.As(err, &dial) && dial.Op == "dial"
		if callCtx.Err() != nil {
			return &vm2apiTransportError{Stage: stage, Cause: callCtx.Err(), Unsent: unsent}
		}
		return &vm2apiTransportError{Stage: stage, Cause: err, Unsent: unsent}
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		failure := &vm2apiHTTPError{Status: resp.StatusCode, Stage: stage,
			Code: vm2apiResponseErrorCode(resp.Body), RetryAfter: vm2apiRetryAfter(resp.Header.Get("Retry-After"), time.Now())}
		if resp.StatusCode == http.StatusTooManyRequests {
			if failure.RetryAfter < 30*time.Second {
				failure.RetryAfter = 30 * time.Second
			}
			c.gate.cooldown(c.gateKey, failure.RetryAfter)
		}
		return failure
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return vm2apiFailure(stage, "connection_failed", "vm2api 响应读取失败", true)
	}
	var envelope struct {
		OK   *bool           `json:"ok"`
		Data json.RawMessage `json:"data"`
	}
	if json.Unmarshal(raw, &envelope) != nil || (envelope.OK != nil && !*envelope.OK) || (strings.HasPrefix(path, "/api/panel") && envelope.OK == nil) {
		return vm2apiFailure(stage, "invalid_response", "vm2api 返回无效响应", false)
	}
	if out == nil {
		return nil
	}
	if len(envelope.Data) > 0 && string(envelope.Data) != "null" {
		raw = envelope.Data
	}
	if json.Unmarshal(raw, out) != nil {
		return vm2apiFailure(stage, "invalid_response", "vm2api 返回不兼容响应", false)
	}
	return nil
}

type vm2apiVM struct {
	ID, Platform, Status string
	OwnerUserID          string `json:"owner_user_id"`
	HasToken             bool   `json:"has_token"`
	Schedulable          bool   `json:"schedulable"`
	ProxyConfigured      bool   `json:"proxy_configured"`
	CanImportCredential  bool   `json:"can_import_credential"`
	Kernel               string `json:"kernel"`
	Active               bool   `json:"active"`
	// 凭据身份与新旧，用于判断是否已经导入过同一份登录（详情、原始摘要的形状不同，字段都按宽松格式解析）。
	HasRefresh   bool               `json:"has_refresh"`
	Email        string             `json:"email"`
	AccountUUID  string             `json:"account_uuid"`
	OrgUUID      string             `json:"org_uuid"`
	ExpiresAt    vm2apiFlexibleTime `json:"expires_at"`
	RefreshError json.RawMessage    `json:"refresh_error"`
	// 槽位并发：详情返回 concurrency_override，原始摘要返回 max_concurrency_override。
	MaxConcurrency      vm2apiFlexibleInt `json:"max_concurrency"`
	ConcurrencyOverride bool              `json:"concurrency_override"`
}

func (v vm2apiVM) refreshFailed() bool {
	raw := strings.TrimSpace(string(v.RefreshError))
	return raw != "" && raw != "null" && raw != `""` && raw != "false"
}

// vm2apiFlexibleTime 接受秒、毫秒、数字字符串或 RFC3339；无法识别时视为未知，不让整个响应解析失败。
type vm2apiFlexibleTime struct{ at time.Time }

func (t *vm2apiFlexibleTime) UnmarshalJSON(raw []byte) error {
	t.at = time.Time{}
	text := strings.Trim(strings.TrimSpace(string(raw)), `"`)
	if text == "" || text == "null" {
		return nil
	}
	if parsed, err := time.Parse(time.RFC3339, text); err == nil {
		t.at = parsed
		return nil
	}
	if n, err := strconv.ParseFloat(text, 64); err == nil && n > 0 {
		t.at = vm2apiEpochTime(int64(n))
	}
	return nil
}

func (t vm2apiFlexibleTime) Time() time.Time { return t.at }

// vm2apiFlexibleInt 接受数字或数字字符串；缺失或无法识别时 Known 为 false。
type vm2apiFlexibleInt struct {
	Value int
	Known bool
}

func (n *vm2apiFlexibleInt) UnmarshalJSON(raw []byte) error {
	*n = vm2apiFlexibleInt{}
	text := strings.Trim(strings.TrimSpace(string(raw)), `"`)
	if value, err := strconv.ParseFloat(text, 64); err == nil {
		*n = vm2apiFlexibleInt{Value: int(value), Known: true}
	}
	return nil
}

type vm2apiKernelHealth struct {
	Reachable *bool `json:"reachable"`
	ProcessUp *bool `json:"process_up"`
}
type vm2apiKernel struct {
	Rust  *vm2apiKernelHealth `json:"rust_health"`
	Codex *vm2apiKernelHealth `json:"codex_health"`
}
type vm2apiVMReply struct {
	VM           vm2apiVM     `json:"vm"`
	Kernel       vm2apiKernel `json:"kernel"`
	DetailLoaded bool         `json:"-"`
}

func (c *vm2apiClient) vm(ctx context.Context, id string) (*vm2apiVMReply, error) {
	var v vm2apiVMReply
	var raw json.RawMessage
	if err := c.call(ctx, http.MethodGet, "/vms/"+url.PathEscape(id), nil, &raw); err != nil {
		return &v, err
	}
	if json.Unmarshal(raw, &v) != nil {
		return &v, vm2apiFailure("inspect_vm", "invalid_response", "vm2api 返回不兼容响应", false)
	}
	c.rememberDetail(id, raw)
	v.DetailLoaded = true
	// 面板详情的 enrichVm 不返回 owner_user_id；管理员原始摘要才包含属主。
	var metadata vm2apiVMReply
	err := c.callPath(ctx, http.MethodGet, "/admin/vms/"+url.PathEscape(id), nil, &metadata)
	if err == nil && (metadata.VM.ID != v.VM.ID || metadata.VM.Platform != v.VM.Platform) {
		err = errors.New("vm2api VM 摘要身份不一致")
	}
	v.VM.OwnerUserID = metadata.VM.OwnerUserID
	return &v, err
}
func (c *vm2apiClient) vmAction(ctx context.Context, id, action string, body any) error {
	return c.call(ctx, http.MethodPost, "/vms/"+url.PathEscape(id)+"/"+action, body, nil)
}

func (v *vm2apiVMReply) health() *vm2apiKernelHealth {
	if v.VM.Platform == PlatformOpenAI {
		return v.Kernel.Codex
	}
	return v.Kernel.Rust
}

func (v *vm2apiVMReply) kernelStopped() bool {
	h := v.health()
	return h != nil && h.ProcessUp != nil && !*h.ProcessUp && h.Reachable != nil && !*h.Reachable
}

func (v *vm2apiVMReply) kernelReady() bool {
	h := v.health()
	return h != nil && h.ProcessUp != nil && *h.ProcessUp && h.Reachable != nil && *h.Reachable
}

func (c *vm2apiClient) stopVM(ctx context.Context, id string) error {
	var reply struct {
		Halt struct {
			OK     bool   `json:"ok"`
			Action string `json:"action"`
		} `json:"halt"`
	}
	if err := c.call(ctx, http.MethodPost, "/vms/"+url.PathEscape(id)+"/stop", map[string]any{}, &reply); err != nil {
		return err
	}
	// halt 来自 Docker inspect/stop 实际结果，不能仅凭 vm.json 的 status 声称停止。
	if !reply.Halt.OK || (reply.Halt.Action != "stopped" && reply.Halt.Action != "already-stopped" && reply.Halt.Action != "absent") {
		return errors.New("VM 容器停止尚未确认")
	}
	return nil
}
