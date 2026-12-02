package service

import (
	"context"
	"encoding/json"
	"errors"
	"math/rand/v2"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

type VM2APIService struct {
	repo                   VM2APIRepository
	encryptor              SecretEncryptor
	encryptionConfigured   bool
	mu                     sync.Mutex
	featureMu              sync.RWMutex
	managementGate         vm2apiRequestGate
	managementCache        vm2apiManagementCache
	connectionGateKeys     sync.Map // 连接 ID → 管理限流键，后台同步据此跳过冷却中的连接
	cancel                 context.CancelFunc
	done                   chan struct{}
	resolveAccountOverride func(context.Context, *Account) (*VM2APIResolvedAccount, error)
}

func NewVM2APIService(repo VM2APIRepository, encryptor SecretEncryptor) *VM2APIService {
	return &VM2APIService{repo: repo, encryptor: encryptor, encryptionConfigured: encryptor != nil}
}

func (s *VM2APIService) ListConnections(ctx context.Context) ([]VM2APIConnection, error) {
	items, err := s.repo.ListConnections(ctx)
	for i := range items {
		items[i].Provider = items[i].HostingProvider()
		items[i].ManagementKey = ""
		items[i].ManagementKeySet = items[i].ManagementKeyCiphertext != ""
		items[i].ManagementKeyCiphertext = ""
	}
	return items, err
}

func (s *VM2APIService) SaveConnection(ctx context.Context, c *VM2APIConnection) error {
	if !s.encryptionConfigured {
		return errors.New("外部托管需要配置持久化加密密钥")
	}
	if c == nil {
		return errors.New("vm2api 连接不能为空")
	}
	base, err := validateVM2APIURL(c.BaseURL)
	if err != nil {
		return err
	}
	c.BaseURL = base
	if c.ID == "" {
		c.ID = uuid.NewString()
	}
	old, e := s.repo.GetConnection(ctx, c.ID)
	if e != nil {
		return e
	}
	if strings.TrimSpace(c.Provider) == "" && old != nil {
		c.Provider = old.HostingProvider()
	}
	if err = normalizeExternalHostingConnection(c); err != nil {
		return err
	}
	if old != nil && old.HostingProvider() != c.Provider {
		return errors.New("已保存的连接不能更换托管类型，请新增连接")
	}
	if strings.TrimSpace(c.ManagementKey) != "" {
		if s.encryptor == nil {
			return errors.New("密钥加密不可用")
		}
		c.ManagementKeyCiphertext, err = s.encryptor.Encrypt(c.ManagementKey)
		c.ManagementKey = ""
		if err != nil {
			return errors.New("管理密钥加密失败")
		}
	} else {
		if old != nil {
			c.ManagementKeyCiphertext = old.ManagementKeyCiphertext
		}
	}
	if old != nil && (old.BaseURL != c.BaseURL || old.TenantUserID != c.TenantUserID ||
		old.RuntimeType != c.RuntimeType || old.ProxyID != c.ProxyID) {
		bindings, e := s.repo.ListAccountBindings(ctx)
		if e != nil {
			return e
		}
		for _, b := range bindings {
			if b.ConnectionID == c.ID && b.ObservedState != "deleted" {
				return errors.New("连接已绑定账号，不能修改地址、技术租户、运行类型或出口代理；请新增连接")
			}
		}
	}
	if c.ManagementKeyCiphertext == "" {
		return errors.New("必须设置外部托管管理密钥")
	}
	return s.repo.SaveConnection(ctx, c)
}

func (s *VM2APIService) TestConnection(ctx context.Context, id string) error {
	c, err := s.repo.GetConnection(ctx, id)
	if err != nil {
		return err
	}
	if c == nil {
		return errors.New("vm2api 连接不存在")
	}
	if c.HostingProvider() == ExternalHostingProviderCPS {
		return s.TestCPSHostingConnection(ctx, c)
	}
	client, err := s.interactiveManagementClient(c)
	if err != nil {
		return err
	}
	// 测试连接总是实时确认，并刷新后台同步使用的租户校验缓存。
	return client.ensureTenant(ctx, c.TenantUserID, true)
}

func (s *VM2APIService) ReconcileAccount(ctx context.Context, id int64) error {
	return s.repo.ReconcileAccount(ctx, id)
}

func (s *VM2APIService) ResolveAccount(ctx context.Context, a *Account) (*VM2APIResolvedAccount, error) {
	if s.resolveAccountOverride != nil && s.repo == nil {
		return s.resolveAccountOverride(ctx, a)
	}
	enabled, err := s.FeatureEnabled(ctx)
	if err != nil || !enabled {
		return nil, ErrVM2APINotReady
	}
	if s.resolveAccountOverride != nil {
		return s.resolveAccountOverride(ctx, a)
	}
	if !s.encryptionConfigured {
		return nil, ErrVM2APINotReady
	}
	if a == nil || !a.IsVM2APIExecution() {
		return nil, ErrVM2APINotReady
	}
	state, err := s.repo.CurrentAccount(ctx, a.ID)
	if err != nil {
		return nil, err
	}
	if VM2APIDesiredState(state) != "ready" {
		return nil, ErrVM2APINotReady
	}
	b, err := s.repo.GetBinding(ctx, a.ID)
	if err != nil {
		return nil, err
	}
	if b == nil || b.DesiredState != "ready" || b.ObservedState != "ready" || b.KeyID == "" || b.KeyCiphertext == "" || b.ConnectionID != state.Account.GetExtraString("vm2api_connection_id") {
		return nil, ErrVM2APINotReady
	}
	c, err := s.repo.GetConnection(ctx, b.ConnectionID)
	if err != nil {
		return nil, err
	}
	if c == nil || !c.Enabled {
		return nil, ErrVM2APINotReady
	}
	switch c.HostingProvider() {
	case ExternalHostingProviderCPS:
		return s.resolveCPSHostingAccount(ctx, state.Account, b, c)
	case ExternalHostingProviderVM2API:
	default:
		return nil, ErrVM2APINotReady
	}
	key, err := s.encryptor.Decrypt(b.KeyCiphertext)
	if err != nil || key == "" {
		return nil, ErrVM2APINotReady
	}
	return &VM2APIResolvedAccount{BaseURL: c.BaseURL, APIKey: key, VMID: b.VMID}, nil
}

func (s *VM2APIService) Start() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil || s.repo == nil || s.encryptor == nil || !s.encryptionConfigured {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.done = make(chan struct{})
	go s.run(ctx, s.done)
}

func (s *VM2APIService) Stop() {
	s.mu.Lock()
	cancel, done := s.cancel, s.done
	s.mu.Unlock()
	if cancel == nil {
		return
	}
	cancel()
	<-done
	s.mu.Lock()
	s.cancel = nil
	s.mu.Unlock()
}

// 单个同步任务的预算要容得下“导入凭据 + 启动 VM”两次长调用（KVM 冷启动、首次拉镜像），
// 租约再留出余量：任务还在跑时租约过期，别的实例会接手并发起第二次导入。
const (
	vm2apiJobTimeout = 15 * time.Minute
	vm2apiWorkLease  = 20 * time.Minute
)

func (s *VM2APIService) run(ctx context.Context, done chan struct{}) {
	defer close(done)
	s.workerPool().run(ctx)
}

func (s *VM2APIService) current(ctx context.Context, w *VM2APIWork) (*VM2APIAccountState, error) {
	b, err := s.repo.GetBinding(ctx, w.Binding.AccountID)
	if err != nil {
		return nil, err
	}
	if b == nil || b.Generation != w.Lease.Generation {
		return nil, ErrVM2APIChanged
	}
	state, err := s.repo.CurrentAccount(ctx, w.Binding.AccountID)
	if err != nil {
		return nil, err
	}
	connection, err := s.repo.GetConnection(ctx, w.Binding.ConnectionID)
	if err != nil {
		return nil, err
	}
	desired := s.effectiveDesiredState(ctx, state, connection)
	if state != nil && state.Account != nil && state.Account.GetExtraString("vm2api_connection_id") != w.Binding.ConnectionID {
		desired = "deleted"
	}
	if desired != w.Binding.DesiredState {
		return nil, ErrVM2APIChanged
	}
	if state != nil && state.Account != nil && w.Binding.DesiredState != "deleted" && state.Account.GetExtraString("vm2api_connection_id") != w.Binding.ConnectionID {
		return nil, ErrVM2APIChanged
	}
	return state, nil
}

func (s *VM2APIService) processWork(ctx context.Context, w *VM2APIWork) error {
	state, err := s.current(ctx, w)
	if err != nil {
		return err
	}
	c, err := s.repo.GetConnection(ctx, w.Binding.ConnectionID)
	if err != nil {
		return err
	}
	if c == nil {
		return errors.New("vm2api 连接不存在")
	}
	switch c.HostingProvider() {
	case ExternalHostingProviderCPS:
		var account *Account
		if state != nil {
			account = state.Account
		}
		return s.processCPSHostingWork(ctx, w, account, c)
	case ExternalHostingProviderVM2API:
	default:
		return vm2apiFailure("reconcile", "connection_invalid", "外部托管连接类型无效", false)
	}
	client, err := s.managementClient(c)
	if err != nil {
		return err
	}
	if w.Binding.DesiredState != "ready" {
		return s.stopRemote(ctx, w, client, w.Binding.DesiredState == "deleted")
	}
	if !c.Enabled {
		return errors.New("vm2api 连接已停用")
	}
	w.ReadinessLost = !vm2apiCanInspectReady(w.Binding, state.Account)
	if err = client.ensureTenant(ctx, c.TenantUserID, false); err != nil {
		return err
	}
	if vm2apiCanInspectReady(w.Binding, state.Account) {
		return s.inspectReady(ctx, w, state.Account, c, client)
	}
	w.ReadinessLost = true
	if err = s.prepareHandoff(ctx, w, state.Account); err != nil {
		return err
	}
	return s.provision(ctx, w, state.Account, c, client)
}

func vm2apiExport(a *Account) ([]byte, error) {
	return json.Marshal(map[string]any{"name": a.Name, "platform": a.Platform, "type": a.Type, "credentials": a.Credentials})
}

// vm2apiJitter 给下次同步时间加最多 1/8 的随机延后，避免同一批账号总在同一时刻集中调用管理接口。
func vm2apiJitter(delay time.Duration) time.Duration {
	if delay <= 0 {
		return delay
	}
	return delay + rand.N(delay/8+1)
}
