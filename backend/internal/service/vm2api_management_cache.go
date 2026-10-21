package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// 管理接口的只读结果在进程内短暂复用，减少每次巡检的调用次数。
// 只缓存“验证通过”的结论；失败、变更类请求和测试连接都回到 vm2api 实时确认。
const (
	vm2apiTenantCacheTTL  = 10 * time.Minute
	vm2apiKeyListCacheTTL = 30 * time.Second
	vm2apiRevealCacheTTL  = 30 * time.Minute
	vm2apiOwnerCacheTTL   = 5 * time.Minute
	// 后台巡检约每 2 分钟读一次 VM 详情；账号列表的用量展示直接复用，不再逐个请求。
	vm2apiDetailCacheTTL = 3 * time.Minute
)

type vm2apiCachedKeys struct {
	keys      []vm2apiKey
	fetchedAt time.Time
}

type vm2apiCachedReveal struct {
	digest     [32]byte
	verifiedAt time.Time
}

type vm2apiCachedDetail struct {
	raw       json.RawMessage
	fetchedAt time.Time
}

type vm2apiManagementCache struct {
	mu       sync.Mutex
	tenants  map[string]time.Time
	keyLists map[string]vm2apiCachedKeys
	reveals  map[string]vm2apiCachedReveal
	owners   map[string]time.Time
	details  map[string]vm2apiCachedDetail
}

func vm2apiCacheKey(parts ...string) string { return strings.Join(parts, "\x00") }

func vm2apiCachedFresh(at time.Time, ttl time.Duration) bool {
	return !at.IsZero() && time.Since(at) < ttl
}

// ensureTenant 校验技术租户；同一连接在 TTL 内只向 vm2api 确认一次，fresh 时强制实时确认。
func (c *vm2apiClient) ensureTenant(ctx context.Context, id string, fresh bool) error {
	key := vm2apiCacheKey(c.gateKey, id)
	if c.cache != nil && !fresh {
		c.cache.mu.Lock()
		hit := vm2apiCachedFresh(c.cache.tenants[key], vm2apiTenantCacheTTL)
		c.cache.mu.Unlock()
		if hit {
			return nil
		}
	}
	err := c.validateTenant(ctx, id)
	if c.cache == nil {
		return err
	}
	c.cache.mu.Lock()
	defer c.cache.mu.Unlock()
	if err != nil {
		delete(c.cache.tenants, key)
		return err
	}
	if c.cache.tenants == nil {
		c.cache.tenants = make(map[string]time.Time)
	}
	c.cache.tenants[key] = time.Now()
	return nil
}

// cachedKeys 供只读巡检使用；创建、停用、删除密钥前仍各自实时读取列表。
func (c *vm2apiClient) cachedKeys(ctx context.Context) ([]vm2apiKey, error) {
	if c.cache != nil {
		c.cache.mu.Lock()
		entry, ok := c.cache.keyLists[c.gateKey]
		c.cache.mu.Unlock()
		if ok && vm2apiCachedFresh(entry.fetchedAt, vm2apiKeyListCacheTTL) {
			return append([]vm2apiKey(nil), entry.keys...), nil
		}
	}
	var list struct {
		Keys []vm2apiKey `json:"keys"`
	}
	if err := c.call(ctx, http.MethodGet, "/api-keys", nil, &list); err != nil {
		return nil, err
	}
	if c.cache != nil {
		c.cache.mu.Lock()
		if c.cache.keyLists == nil {
			c.cache.keyLists = make(map[string]vm2apiCachedKeys)
		}
		c.cache.keyLists[c.gateKey] = vm2apiCachedKeys{keys: append([]vm2apiKey(nil), list.Keys...), fetchedAt: time.Now()}
		c.cache.mu.Unlock()
	}
	return list.Keys, nil
}

// forgetKeys 只丢弃列表；reveal 结论按密钥 ID 和本地密钥摘要记录，状态变化不影响它。
func (c *vm2apiClient) forgetKeys() {
	if c.cache == nil {
		return
	}
	c.cache.mu.Lock()
	defer c.cache.mu.Unlock()
	delete(c.cache.keyLists, c.gateKey)
}

// revealVerified 表示近期已用 reveal 确认过远端密钥与本地持久化密钥一致。
func (c *vm2apiClient) revealVerified(keyID, plain string) bool {
	if c.cache == nil || keyID == "" || plain == "" {
		return false
	}
	c.cache.mu.Lock()
	defer c.cache.mu.Unlock()
	entry, ok := c.cache.reveals[vm2apiCacheKey(c.gateKey, keyID)]
	return ok && entry.digest == sha256.Sum256([]byte(plain)) && vm2apiCachedFresh(entry.verifiedAt, vm2apiRevealCacheTTL)
}

func (c *vm2apiClient) rememberReveal(keyID, plain string, matched bool) {
	if c.cache == nil || keyID == "" {
		return
	}
	c.cache.mu.Lock()
	defer c.cache.mu.Unlock()
	key := vm2apiCacheKey(c.gateKey, keyID)
	if !matched {
		delete(c.cache.reveals, key)
		return
	}
	if c.cache.reveals == nil {
		c.cache.reveals = make(map[string]vm2apiCachedReveal)
	}
	c.cache.reveals[key] = vm2apiCachedReveal{digest: sha256.Sum256([]byte(plain)), verifiedAt: time.Now()}
}

// ownerVerified 供界面只读查询复用近期的属主确认；会改变远端状态的操作必须实时确认。
func (c *vm2apiClient) ownerVerified(vmID, tenant, platform string) bool {
	if c.cache == nil {
		return false
	}
	c.cache.mu.Lock()
	defer c.cache.mu.Unlock()
	return vm2apiCachedFresh(c.cache.owners[vm2apiCacheKey(c.gateKey, vmID, tenant, platform)], vm2apiOwnerCacheTTL)
}

func (c *vm2apiClient) rememberOwner(vmID, tenant, platform string) {
	if c.cache == nil || vmID == "" {
		return
	}
	c.cache.mu.Lock()
	defer c.cache.mu.Unlock()
	if c.cache.owners == nil {
		c.cache.owners = make(map[string]time.Time)
	}
	c.cache.owners[vm2apiCacheKey(c.gateKey, vmID, tenant, platform)] = time.Now()
}

func (c *vm2apiClient) forgetOwners() {
	if c.cache == nil {
		return
	}
	c.cache.mu.Lock()
	defer c.cache.mu.Unlock()
	for key := range c.cache.owners {
		if strings.HasPrefix(key, c.gateKey+"\x00") {
			delete(c.cache.owners, key)
		}
	}
}

// recentDetail 返回近期读到的 VM 详情（GET /vms/:id 的 data），只供界面展示用量；
// 巡检、开通和清理始终实时读取。
func (c *vm2apiClient) recentDetail(vmID string) (json.RawMessage, bool) {
	if c.cache == nil {
		return nil, false
	}
	c.cache.mu.Lock()
	defer c.cache.mu.Unlock()
	entry, ok := c.cache.details[vm2apiCacheKey(c.gateKey, vmID)]
	if !ok || !vm2apiCachedFresh(entry.fetchedAt, vm2apiDetailCacheTTL) {
		return nil, false
	}
	return append(json.RawMessage(nil), entry.raw...), true
}

func (c *vm2apiClient) rememberDetail(vmID string, raw json.RawMessage) {
	if c.cache == nil || vmID == "" || len(raw) == 0 {
		return
	}
	c.cache.mu.Lock()
	defer c.cache.mu.Unlock()
	if c.cache.details == nil {
		c.cache.details = make(map[string]vm2apiCachedDetail)
	}
	c.cache.details[vm2apiCacheKey(c.gateKey, vmID)] = vm2apiCachedDetail{raw: append(json.RawMessage(nil), raw...), fetchedAt: time.Now()}
}

func (c *vm2apiClient) forgetDetail(vmID string) {
	if c.cache == nil {
		return
	}
	c.cache.mu.Lock()
	defer c.cache.mu.Unlock()
	delete(c.cache.details, vm2apiCacheKey(c.gateKey, vmID))
}

// forgetAfterMutation 在可能改变密钥、属主或 VM 状态的请求之后丢弃相关缓存；结果未知（失败、超时）同样丢弃。
func (c *vm2apiClient) forgetAfterMutation(method, path string) {
	if method == http.MethodGet {
		return
	}
	path = strings.TrimPrefix(path, "/api/panel")
	switch {
	case strings.HasPrefix(path, "/api-keys") && !strings.HasSuffix(path, "/reveal"):
		c.forgetKeys()
	case strings.HasSuffix(path, "/owner") || (method == http.MethodDelete && strings.HasPrefix(path, "/vms/")):
		c.forgetOwners()
	}
	// 探测、启停、额度刷新等都会改变 VM 详情里的状态和用量。
	if rest, ok := strings.CutPrefix(path, "/vms/"); ok {
		id, _, _ := strings.Cut(rest, "/")
		if unescaped, err := url.PathUnescape(id); err == nil {
			id = unescaped
		}
		c.forgetDetail(id)
	}
}
