package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestVM2APIManagementPacingQueuesInsteadOfBursting(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"data":{"items":[{"id":"tenant","role":"user","enabled":true}]}}`))
	}))
	defer server.Close()
	s, repo, _, _ := vm2apiFixture(t)
	repo.connection.BaseURL = server.URL
	s.managementGate.burst, s.managementGate.refillPerSec = 2, 20
	client, err := s.managementClient(repo.connection)
	require.NoError(t, err)
	started := time.Now()
	for i := 0; i < 4; i++ {
		require.NoError(t, client.validateTenant(context.Background(), "tenant"))
	}
	// 突发 2 个之后按每秒 20 个放行：后两个请求排队约 100ms，而不是一次性打出去。
	require.GreaterOrEqual(t, time.Since(started), 80*time.Millisecond)
	require.EqualValues(t, 4, requests.Load())
}

func TestVM2APIInteractivePacingFailsFastWithoutCallingRemote(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"data":{"items":[{"id":"tenant","role":"user","enabled":true}]}}`))
	}))
	defer server.Close()
	s, repo, _, _ := vm2apiFixture(t)
	repo.connection.BaseURL = server.URL
	s.managementGate.burst, s.managementGate.refillPerSec = 1, 0.01
	client, err := s.interactiveManagementClient(repo.connection)
	require.NoError(t, err)
	require.NoError(t, client.validateTenant(context.Background(), "tenant"))
	started := time.Now()
	err = client.validateTenant(context.Background(), "tenant")
	require.Less(t, time.Since(started), time.Second, "界面请求排不上就立即返回")
	require.EqualValues(t, 1, requests.Load())
	d := vm2apiDescribeError(err)
	require.Equal(t, "rate_limited", d.Code)
	require.Equal(t, "validate_tenant", d.Stage)
	require.Zero(t, d.HTTPStatus, "本地排队不冒充远端 HTTP 429")
	require.Contains(t, d.Message, "排队")
	require.True(t, d.Retryable)
	// 请求截止时间早于排队时间时也不发请求。
	sync, err := s.managementClient(repo.connection)
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	require.Error(t, sync.validateTenant(ctx, "tenant"))
	require.EqualValues(t, 1, requests.Load())
}

func TestVM2APIRealRateLimitCoolsConnectionAndWorkerSkipsIt(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "45")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()
	s, repo, _, _ := vm2apiFixture(t)
	repo.connection.BaseURL = server.URL
	require.Empty(t, s.coolingConnectionIDs())
	client, err := s.managementClient(repo.connection)
	require.NoError(t, err)
	err = client.validateTenant(context.Background(), "tenant")
	require.True(t, vm2apiHasStatus(err, http.StatusTooManyRequests))
	require.Equal(t, http.StatusTooManyRequests, vm2apiDescribeError(err).HTTPStatus, "真实 429 保留远端状态")
	// 冷却期间后台同步不领取该连接的任务，避免整批账号都记成“验证技术租户”失败。
	require.Equal(t, []string{"conn"}, s.coolingConnectionIDs())
	err = client.validateTenant(context.Background(), "tenant")
	d := vm2apiDescribeError(err)
	require.Equal(t, "rate_limited", d.Code)
	require.Zero(t, d.HTTPStatus)
	require.Contains(t, d.Message, "冷却")
	delay, _ := vm2apiWorkResult(&VM2APIWork{Binding: &VM2APIAccountBinding{}}, err, time.Now())
	require.Greater(t, delay, 40*time.Second)
}

func TestVM2APITenantValidationIsCachedPerConnection(t *testing.T) {
	var users atomic.Int32
	valid := atomic.Bool{}
	valid.Store(true)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		users.Add(1)
		items := []map[string]any{}
		if valid.Load() {
			items = append(items, map[string]any{"id": "tenant", "role": "user", "enabled": true})
		}
		w.Header().Set("Content-Type", "application/json")
		require.NoError(t, json.NewEncoder(w).Encode(map[string]any{"ok": true, "data": map[string]any{"items": items}}))
	}))
	defer server.Close()
	s, repo, _, _ := vm2apiFixture(t)
	repo.connection.BaseURL = server.URL
	client, err := s.managementClient(repo.connection)
	require.NoError(t, err)
	require.NoError(t, client.ensureTenant(context.Background(), "tenant", false))
	require.NoError(t, client.ensureTenant(context.Background(), "tenant", false))
	require.EqualValues(t, 1, users.Load(), "同一连接的租户结论复用")
	// 测试连接总是实时确认；租户失效后清掉缓存，后台同步也会重新确认。
	valid.Store(false)
	require.Error(t, s.TestConnection(context.Background(), "conn"))
	require.EqualValues(t, 2, users.Load())
	require.Error(t, client.ensureTenant(context.Background(), "tenant", false))
	require.EqualValues(t, 3, users.Load())
}

func TestVM2APIKeyListCacheRereadsBeforeReportingMissingKey(t *testing.T) {
	s, repo, remote, work := vm2apiFixture(t)
	ctx := context.Background()
	require.NoError(t, s.processWork(ctx, work))
	client, err := s.managementClient(repo.connection)
	require.NoError(t, err)
	// 缓存里是一份不含该密钥的旧列表（例如其它实例刚创建了密钥）：不能据此判“密钥丢失”，要实时重读。
	s.managementCache.mu.Lock()
	if s.managementCache.keyLists == nil {
		s.managementCache.keyLists = map[string]vm2apiCachedKeys{}
	}
	s.managementCache.keyLists[client.gateKey] = vm2apiCachedKeys{keys: []vm2apiKey{}, fetchedAt: time.Now()}
	s.managementCache.mu.Unlock()
	remote.requests = nil
	work = vm2apiLifecycleWork(repo)
	require.NoError(t, s.processWork(ctx, work))
	require.False(t, work.ReadinessLost)
	require.Contains(t, remote.requests, "GET /api/panel/api-keys")
	// 缓存过期后远端密钥确实不存在：照常报告缺失。
	remote.key = nil
	s.managementCache.mu.Lock()
	entry := s.managementCache.keyLists[client.gateKey]
	entry.fetchedAt = time.Now().Add(-time.Hour)
	s.managementCache.keyLists[client.gateKey] = entry
	s.managementCache.mu.Unlock()
	err = s.processWork(ctx, vm2apiLifecycleWork(repo))
	require.Error(t, err)
	require.Equal(t, "credentials_missing", vm2apiDescribeError(err).Code)
}

func TestVM2APIReadOnlyQueriesReuseOwnerCheckButMutationsVerify(t *testing.T) {
	var ownerChecks atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/admin/vms/slot":
			ownerChecks.Add(1)
			fallthrough
		case "/api/panel/vms/slot":
			_, _ = w.Write([]byte(`{"ok":true,"data":{"vm":{"id":"slot","platform":"openai","owner_user_id":"tenant"}}}`))
		case "/api/panel/vms/slot/openai-quota/refresh":
			_, _ = w.Write([]byte(vm2apiQuotaReplyFixture))
		case "/api/panel/vms/slot/openai-quota/reset":
			_, _ = w.Write([]byte(`{"ok":true,"data":{"code":"ok","windows_reset":1}}`))
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	account := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive,
		Extra: map[string]any{AccountExecutionModeExtraKey: "vm2api", VM2APIConnectionIDExtraKey: "conn"}, Credentials: map[string]any{}}
	vm := NewVM2APIService(&vm2apiMemoryRepo{account: account,
		connection: &VM2APIConnection{ID: "conn", BaseURL: server.URL, TenantUserID: "tenant", Enabled: true, ManagementKeyCiphertext: "cipher:management-test"},
		binding:    &VM2APIAccountBinding{AccountID: 1, ConnectionID: "conn", VMID: "slot", DesiredState: "ready", ObservedState: "ready"}}, vm2apiTestEncryptor{})
	ctx := context.Background()
	_, err := vm.QueryOpenAIQuota(ctx, account)
	require.NoError(t, err)
	_, err = vm.QueryOpenAIQuota(ctx, account)
	require.NoError(t, err)
	require.EqualValues(t, 1, ownerChecks.Load(), "只读查询复用近期属主确认")
	_, err = vm.ResetOpenAIQuota(ctx, account)
	require.NoError(t, err)
	require.EqualValues(t, 2, ownerChecks.Load(), "重置额度前必须实时确认属主")
}

func TestVM2APIJitterSpreadsNextAttempt(t *testing.T) {
	for i := 0; i < 200; i++ {
		got := vm2apiJitter(2 * time.Minute)
		require.GreaterOrEqual(t, got, 2*time.Minute)
		require.LessOrEqual(t, got, 2*time.Minute+15*time.Second+1)
	}
	require.Zero(t, vm2apiJitter(0))
}

func TestVM2APIUsageDisplayReusesInspectedDetail(t *testing.T) {
	s, repo, remote, work := vm2apiFixture(t)
	ctx := context.Background()
	require.NoError(t, s.processWork(ctx, work))
	require.Equal(t, "ready", repo.binding.ObservedState)
	// 后台巡检刚读过 VM 详情并确认过属主：账号列表展示用量不再发管理请求。
	remote.requests = nil
	_, err := s.accountUsage(ctx, repo.account, false)
	require.NoError(t, err)
	require.Empty(t, remote.requests)
	// VM 状态变更（这里是启停）后丢弃详情缓存，下一次展示实时读取。
	client, err := s.managementClient(repo.connection)
	require.NoError(t, err)
	require.NoError(t, client.vmAction(ctx, "slot", "schedulable", map[string]any{"schedulable": true}))
	remote.requests = nil
	_, err = s.accountUsage(ctx, repo.account, false)
	require.NoError(t, err)
	require.Equal(t, []string{"GET /api/panel/vms/slot"}, remote.requests)
}

func TestVM2APIStoppedBindingRechecksRarely(t *testing.T) {
	s, repo, remote, work := vm2apiFixture(t)
	ctx := context.Background()
	require.NoError(t, s.processWork(ctx, work))
	// 账号暂停后 VM 停止：之后只需偶尔复核，原来每 30 秒一轮、每轮约 9 个管理请求。
	repo.account.Schedulable = false
	repo.binding.DesiredState, repo.binding.ObservedState = "stopped", "pending"
	repo.binding.Generation++
	work = vm2apiLifecycleWork(repo)
	remote.requests = nil
	require.NoError(t, s.processWork(ctx, work))
	require.Equal(t, "stopped", work.Binding.ObservedState)
	require.GreaterOrEqual(t, len(remote.requests), 8)
	delay, message := vm2apiWorkResult(work, nil, time.Now())
	require.Equal(t, vm2apiStoppedRecheckInterval, delay)
	require.Empty(t, message)
	// 仍在推进中的绑定保持短间隔。
	pending := &VM2APIWork{Binding: &VM2APIAccountBinding{DesiredState: "stopped", ObservedState: "pending"}}
	delay, _ = vm2apiWorkResult(pending, nil, time.Now())
	require.Equal(t, 30*time.Second, delay)
}
