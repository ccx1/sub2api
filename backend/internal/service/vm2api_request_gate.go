package service

import (
	"context"
	"crypto/sha256"
	"fmt"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"
)

// vm2api 默认按管理凭证令牌桶限流（突发 60、每秒补 1）。本进程只用其中一部分并匀速发出，
// 给 vm2api 自身的回环探测、面板和其它实例留出余量，避免整批巡检把桶打空后连锁报 429。
const (
	vm2apiManagementBurst        = 20
	vm2apiManagementRefillPerSec = 0.5
	// 后台同步可以多等；界面请求（用量、额度、测试连接）只短暂排队，排不上就快速返回。
	vm2apiSyncPacingWait        = 60 * time.Second
	vm2apiInteractivePacingWait = 5 * time.Second
)

type vm2apiPacer struct {
	tokens  float64
	updated time.Time
}

type vm2apiRequestGate struct {
	mu     sync.Mutex
	until  map[string]time.Time
	pacers map[string]*vm2apiPacer
	// 零值使用默认速率；测试可以放宽。
	burst, refillPerSec float64
}

func (g *vm2apiRequestGate) check(key, stage string) error {
	if g == nil {
		return nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	remaining := time.Until(g.until[key])
	if remaining <= 0 {
		delete(g.until, key)
		return nil
	}
	return &vm2apiHTTPError{Status: http.StatusTooManyRequests, Stage: stage, Code: vm2apiLocalCooldownCode, RetryAfter: remaining}
}

func (g *vm2apiRequestGate) cooldown(key string, delay time.Duration) {
	if g == nil {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.until == nil {
		g.until = make(map[string]time.Time)
	}
	g.until[key] = maxTime(g.until[key], time.Now().Add(delay))
}

func (g *vm2apiRequestGate) cooldownRemaining(key string) time.Duration {
	if g == nil {
		return 0
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	remaining := time.Until(g.until[key])
	if remaining < 0 {
		return 0
	}
	return remaining
}

func (g *vm2apiRequestGate) limits() (float64, float64) {
	burst, refill := g.burst, g.refillPerSec
	if burst <= 0 {
		burst = vm2apiManagementBurst
	}
	if refill <= 0 {
		refill = vm2apiManagementRefillPerSec
	}
	return burst, refill
}

// reserve 预留一个令牌并返回需要等待的时长；等待超过 maxWait 时不预留。
// 令牌可以透支，后来者排在已预留者之后，等待时间按到达顺序递增。
func (g *vm2apiRequestGate) reserve(key string, maxWait time.Duration) (time.Duration, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	burst, refill := g.limits()
	now := time.Now()
	if g.pacers == nil {
		g.pacers = make(map[string]*vm2apiPacer)
	}
	pacer := g.pacers[key]
	if pacer == nil {
		pacer = &vm2apiPacer{tokens: burst, updated: now}
		g.pacers[key] = pacer
	}
	pacer.tokens = math.Min(burst, pacer.tokens+now.Sub(pacer.updated).Seconds()*refill)
	pacer.updated = now
	var wait time.Duration
	if pacer.tokens < 1 {
		wait = time.Duration((1 - pacer.tokens) / refill * float64(time.Second))
	}
	if wait > maxWait {
		return wait, false
	}
	pacer.tokens--
	return wait, true
}

func (g *vm2apiRequestGate) unreserve(key string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if pacer := g.pacers[key]; pacer != nil {
		burst, _ := g.limits()
		pacer.tokens = math.Min(burst, pacer.tokens+1)
	}
}

// acquire 在发出管理请求前排队取令牌：冷却期直接拒绝，排队超过 maxWait 或请求截止时间也直接拒绝，不发请求。
func (g *vm2apiRequestGate) acquire(ctx context.Context, key, stage string, maxWait time.Duration) error {
	if g == nil {
		return nil
	}
	if err := g.check(key, stage); err != nil {
		return err
	}
	if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) < maxWait {
		// 截止时间已过时不在本地判排队超时，交给请求本身返回超时。
		maxWait = time.Until(deadline)
		if maxWait < 0 {
			maxWait = 0
		}
	}
	wait, ok := g.reserve(key, maxWait)
	if !ok {
		return &vm2apiHTTPError{Status: http.StatusTooManyRequests, Stage: stage, Code: vm2apiLocalPacingCode, RetryAfter: wait}
	}
	if wait <= 0 {
		return nil
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-timer.C:
		// 排队期间可能收到了真实 429。
		return g.check(key, stage)
	case <-ctx.Done():
		g.unreserve(key)
		return &vm2apiTransportError{Stage: stage, Cause: ctx.Err(), Unsent: true}
	}
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func vm2apiManagementGateKey(baseURL, key string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(baseURL+"\x00"+key)))
}

func (s *VM2APIService) managementClient(connection *VM2APIConnection) (*vm2apiClient, error) {
	client, err := newVM2APIClient(connection, s.encryptor)
	if err != nil {
		return nil, err
	}
	client.gate = &s.managementGate
	client.gateKey = vm2apiManagementGateKey(client.baseURL, client.key)
	client.pacingWait = vm2apiSyncPacingWait
	client.cache = &s.managementCache
	if connection.ID != "" {
		s.connectionGateKeys.Store(connection.ID, client.gateKey)
	}
	return client, nil
}

// interactiveManagementClient 供界面触发的调用使用：限速排队最多等几秒，避免挤占后台同步。
func (s *VM2APIService) interactiveManagementClient(connection *VM2APIConnection) (*vm2apiClient, error) {
	client, err := s.managementClient(connection)
	if err == nil {
		client.pacingWait = vm2apiInteractivePacingWait
	}
	return client, err
}

// coolingConnectionIDs 列出本进程正处于 429 冷却的连接；后台同步不领取这些连接的任务，
// 冷却结束后再处理，不把限流记成账号同步失败。
func (s *VM2APIService) coolingConnectionIDs() []string {
	var ids []string
	s.connectionGateKeys.Range(func(id, key any) bool {
		if s.managementGate.cooldownRemaining(key.(string)) > 0 {
			ids = append(ids, id.(string))
		}
		return true
	})
	return ids
}

func vm2apiRequestStage(method, path string) string {
	path = strings.TrimPrefix(path, "/api/panel")
	switch {
	case path == "/users":
		return "validate_tenant"
	case strings.HasPrefix(path, "/admin/vms/"):
		return "verify_owner"
	case path == "/vms/create":
		return "create_vm"
	case path == "/vms/import":
		return "import_credentials"
	case strings.HasPrefix(path, "/api-keys"):
		if method == http.MethodPatch {
			return "set_key_status"
		}
		return "verify_key"
	case strings.Contains(path, "proxy") || strings.HasPrefix(path, "/proxies/"):
		return "configure_proxy"
	case strings.HasSuffix(path, "/owner"):
		return "isolate_owner"
	case strings.HasSuffix(path, "/start"):
		return "start_vm"
	case strings.HasSuffix(path, "/stop"):
		return "stop_vm"
	case strings.HasSuffix(path, "/schedulable"):
		return "set_schedule"
	case strings.HasSuffix(path, "/openai-quota/reset"):
		return "reset_openai_quota"
	case strings.HasPrefix(path, "/vms/"):
		switch method {
		case http.MethodDelete:
			return "delete_vm"
		case http.MethodPatch:
			return "set_schedule"
		}
		return "inspect_vm"
	default:
		return "reconcile"
	}
}
