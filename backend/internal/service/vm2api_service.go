package service

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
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
		items[i].ManagementKey = ""
		items[i].ManagementKeySet = items[i].ManagementKeyCiphertext != ""
		items[i].ManagementKeyCiphertext = ""
	}
	return items, err
}

func (s *VM2APIService) SaveConnection(ctx context.Context, c *VM2APIConnection) error {
	if !s.encryptionConfigured {
		return errors.New("VM 托管需要配置持久化加密密钥")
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
	if c.RuntimeType == "" {
		c.RuntimeType = "docker"
	}
	if c.RuntimeType != "docker" && c.RuntimeType != "kvm" {
		return errors.New("VM 运行类型必须是 docker 或 kvm")
	}
	if c.TenantUserID == "" {
		return errors.New("必须指定 vm2api 技术租户用户 ID（普通用户角色）")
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
		old, e := s.repo.GetConnection(ctx, c.ID)
		if e != nil {
			return e
		}
		if old != nil {
			c.ManagementKeyCiphertext = old.ManagementKeyCiphertext
		}
	}
	old, e := s.repo.GetConnection(ctx, c.ID)
	if e != nil {
		return e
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
		return errors.New("必须设置 vm2api 管理密钥")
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
	client, err := newVM2APIClient(c, s.encryptor)
	if err != nil {
		return err
	}
	return client.validateTenant(ctx, c.TenantUserID)
}

func (s *VM2APIService) ListAccountBindings(ctx context.Context) ([]VM2APIAccountBinding, error) {
	return s.repo.ListAccountBindings(ctx)
}
func (s *VM2APIService) ReconcileAccount(ctx context.Context, id int64) error {
	return s.repo.ReconcileAccount(ctx, id)
}

func (s *VM2APIService) ResolveAccount(ctx context.Context, a *Account) (*VM2APIResolvedAccount, error) {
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

func (s *VM2APIService) run(ctx context.Context, done chan struct{}) {
	defer close(done)
	worker := uuid.NewString()
	tick := time.NewTicker(3 * time.Second)
	defer tick.Stop()
	for {
		if err := s.repo.DiscoverAccounts(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("VM 托管任务发现失败")
		}
		for i := 0; i < 20 && ctx.Err() == nil; i++ {
			work, err := s.repo.ClaimWork(ctx, worker, 2*time.Minute)
			if err != nil || work == nil {
				break
			}
			job, cancel := context.WithTimeout(ctx, 90*time.Second)
			err = s.processWork(job, work)
			cancel()
			delay := 30 * time.Second
			msg := ""
			if err != nil {
				msg = err.Error()
				delay = time.Duration(min(work.Binding.Attempts+1, 20)) * 15 * time.Second
			}
			if err := s.repo.FinishWork(ctx, work.Lease, delay, msg); err != nil && ctx.Err() == nil {
				slog.Warn("VM 托管任务结果保存失败")
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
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
	desired := VM2APIEffectiveDesiredState(state, connection)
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
	client, err := newVM2APIClient(c, s.encryptor)
	if err != nil {
		return err
	}
	if w.Binding.DesiredState != "ready" {
		return s.stopRemote(ctx, w, client, w.Binding.DesiredState == "deleted")
	}
	if !c.Enabled {
		return errors.New("vm2api 连接已停用")
	}
	if err = client.validateTenant(ctx, c.TenantUserID); err != nil {
		return err
	}
	if err = s.prepareHandoff(ctx, w, state.Account); err != nil {
		return err
	}
	return s.provision(ctx, w, state.Account, c, client)
}

func vm2apiExport(a *Account) ([]byte, error) {
	return json.Marshal(map[string]any{"name": a.Name, "platform": a.Platform, "type": a.Type, "credentials": a.Credentials})
}
