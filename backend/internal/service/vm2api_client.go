package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type vm2apiHTTPError struct{ Status int }

func (e *vm2apiHTTPError) Error() string {
	return fmt.Sprintf("vm2api 管理接口返回 HTTP %d", e.Status)
}
func vm2apiHasStatus(err error, status int) bool {
	var e *vm2apiHTTPError
	return errors.As(err, &e) && e.Status == status
}

type vm2apiClient struct {
	baseURL, key string
	http         *http.Client
}

func validateVM2APIURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("vm2api 地址必须是无凭证、无查询参数的 HTTP(S) 地址")
	}
	return strings.TrimRight(u.String(), "/"), nil
}

func newVM2APIClient(c *VM2APIConnection, encryptor SecretEncryptor) (*vm2apiClient, error) {
	base, err := validateVM2APIURL(c.BaseURL)
	if err != nil || encryptor == nil {
		return nil, errors.New("vm2api 连接配置不可用")
	}
	key, err := encryptor.Decrypt(c.ManagementKeyCiphertext)
	if err != nil || key == "" {
		return nil, errors.New("vm2api 管理密钥不可用")
	}
	return &vm2apiClient{baseURL: base, key: key, http: &http.Client{Timeout: 45 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

// 远端错误体可能包含账号 Token，仅记录状态码；禁止把其带入 API 或日志。
func (c *vm2apiClient) call(ctx context.Context, method, path string, body any, out any) error {
	return c.callPath(ctx, method, "/api/panel"+path, body, out)
}

func (c *vm2apiClient) callPath(ctx context.Context, method, path string, body any, out any) error {
	var input io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return errors.New("vm2api 请求编码失败")
		}
		input = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, input)
	if err != nil {
		return errors.New("vm2api 请求构造失败")
	}
	req.Header.Set("Authorization", "Bearer "+c.key)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("vm2api 管理接口连接失败")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &vm2apiHTTPError{Status: resp.StatusCode}
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return errors.New("vm2api 响应读取失败")
	}
	var envelope struct {
		OK   *bool           `json:"ok"`
		Data json.RawMessage `json:"data"`
	}
	if json.Unmarshal(raw, &envelope) != nil || (envelope.OK != nil && !*envelope.OK) || (strings.HasPrefix(path, "/api/panel") && envelope.OK == nil) {
		return errors.New("vm2api 返回无效响应")
	}
	if out == nil {
		return nil
	}
	if len(envelope.Data) > 0 && string(envelope.Data) != "null" {
		raw = envelope.Data
	}
	if json.Unmarshal(raw, out) != nil {
		return errors.New("vm2api 返回不兼容响应")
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
	VM     vm2apiVM     `json:"vm"`
	Kernel vm2apiKernel `json:"kernel"`
}

func (c *vm2apiClient) vm(ctx context.Context, id string) (*vm2apiVMReply, error) {
	var v vm2apiVMReply
	err := c.call(ctx, http.MethodGet, "/vms/"+url.PathEscape(id), nil, &v)
	if err != nil {
		return &v, err
	}
	// 面板详情的 enrichVm 不返回 owner_user_id；管理员原始摘要才包含属主。
	var metadata vm2apiVMReply
	err = c.callPath(ctx, http.MethodGet, "/admin/vms/"+url.PathEscape(id), nil, &metadata)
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
