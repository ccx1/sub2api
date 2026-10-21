package service

import (
	"context"
	"errors"
	"fmt"
	"net"
	"syscall"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

type vm2apiCooldownRepo struct {
	AccountRepository
	calls  int
	until  time.Time
	reason string
}

func (r *vm2apiCooldownRepo) SetTempUnschedulable(_ context.Context, _ int64, until time.Time, reason string) error {
	r.calls++
	r.until, r.reason = until, reason
	return nil
}

func vm2apiRefusedAddress(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	address := "http://" + listener.Addr().String()
	require.NoError(t, listener.Close())
	return address
}

func TestVM2APITransportUnreachableClassification(t *testing.T) {
	require.True(t, vm2apiTransportUnreachable(&net.OpError{Op: "dial", Err: errors.New("i/o timeout")}))
	require.True(t, vm2apiTransportUnreachable(fmt.Errorf("wrapped: %w", syscall.ECONNREFUSED)))
	require.False(t, vm2apiTransportUnreachable(&net.OpError{Op: "read", Err: errors.New("connection reset by peer")}))
	require.False(t, vm2apiTransportUnreachable(errors.New("unexpected EOF")))
	require.False(t, vm2apiTransportUnreachable(nil))
	// 对外只暴露固定文案，不带内部地址。
	err := newVM2APIInferenceTransportError(errors.New("dial tcp 10.0.0.8:8787: connect: connection refused"))
	require.Equal(t, "VM 托管服务连接失败", err.Error())
	require.True(t, vm2apiInferenceUnreachable(err))
	require.False(t, vm2apiInferenceUnreachable(ErrVM2APINotReady))
}

func TestVM2APIUnreachableTransportCoolsDownBriefly(t *testing.T) {
	t.Run("claude", func(t *testing.T) {
		repo := &vm2apiCooldownRepo{}
		s := &GatewayService{vm2api: vm2apiForwardTestService(vm2apiRefusedAddress(t)), cfg: &config.Config{}, rateLimitService: &RateLimitService{}, accountRepo: repo}
		body := []byte(`{"model":"claude-sonnet-4-6","max_tokens":16,"messages":[{"role":"user","content":"ping"}]}`)
		parsed, err := ParseGatewayRequest(NewRequestBodyRef(body), PlatformAnthropic)
		require.NoError(t, err)
		c, _ := vm2apiForwardTestContext("/v1/messages")
		started := time.Now()
		_, err = s.Forward(context.Background(), c, vm2apiForwardTestAccount(PlatformAnthropic), parsed)
		var failover *UpstreamFailoverError
		require.ErrorAs(t, err, &failover, "连不上仍要切到其它账号")
		require.Equal(t, 1, repo.calls)
		require.WithinDuration(t, started.Add(vm2apiUnreachableTempUnschedDuration), repo.until, 5*time.Second)
		require.Contains(t, repo.reason, "VM")
	})
	t.Run("openai", func(t *testing.T) {
		repo := &vm2apiCooldownRepo{}
		s := &OpenAIGatewayService{vm2api: vm2apiForwardTestService(vm2apiRefusedAddress(t)), cfg: &config.Config{}, rateLimitService: &RateLimitService{}, accountRepo: repo}
		account := vm2apiForwardTestAccount(PlatformOpenAI)
		c, _ := vm2apiForwardTestContext("/v1/responses")
		_, err := s.forwardVM2APIResponses(context.Background(), c, account, []byte(`{"model":"gpt-5.2","input":"ping"}`))
		var failover *UpstreamFailoverError
		require.ErrorAs(t, err, &failover)
		require.Equal(t, 1, repo.calls)
		blocked, ok := s.openaiAccountRuntimeBlockUntil.Load(account.ID)
		require.True(t, ok, "本进程立即避让")
		require.WithinDuration(t, repo.until, blocked.(time.Time), time.Second)
	})
	t.Run("not_ready_is_not_transport", func(t *testing.T) {
		repo := &vm2apiCooldownRepo{}
		vm := &VM2APIService{resolveAccountOverride: func(context.Context, *Account) (*VM2APIResolvedAccount, error) {
			return nil, ErrVM2APINotReady
		}}
		s := &OpenAIGatewayService{vm2api: vm, cfg: &config.Config{}, rateLimitService: &RateLimitService{}, accountRepo: repo}
		c, _ := vm2apiForwardTestContext("/v1/responses")
		_, err := s.forwardVM2APIResponses(context.Background(), c, vm2apiForwardTestAccount(PlatformOpenAI), []byte(`{"model":"gpt-5.2","input":"ping"}`))
		require.Error(t, err)
		require.Zero(t, repo.calls, "未就绪由调度镜像处理，不按连接失败冷却")
	})
}

func TestVM2APIReadyCheckRestoresScheduleMirror(t *testing.T) {
	s, repo, _, work := vm2apiFixture(t)
	ctx := context.Background()
	require.NoError(t, s.processWork(ctx, work))
	require.True(t, repo.completed)
	repo.completed = false
	// 账号变化把绑定打回 pending（调度镜像同时被降级）；凭证已交接，只需只读巡检。
	repo.binding.ObservedState = "pending"
	repo.binding.Generation++
	require.NoError(t, s.processWork(ctx, vm2apiLifecycleWork(repo)))
	require.True(t, repo.completed, "巡检通过必须经 CompleteReady 恢复调度镜像")
	require.Equal(t, "ready", repo.binding.ObservedState)
}

func TestVM2APIRemovalRecordsStoppedBeforeDeletion(t *testing.T) {
	s, repo, remote, work := vm2apiFixture(t)
	ctx := context.Background()
	require.NoError(t, s.processWork(ctx, work))
	// 远端活动槽且没有替代槽时删除会长期重试；VM 已确认停止就要先记下，切回本地的账号据此放行。
	remote.vm.Active = true
	remote.deleteActiveConflict = true
	repo.account.Extra[AccountExecutionModeExtraKey] = AccountExecutionModeLocal
	repo.binding.DesiredState = "deleted"
	repo.binding.ObservedState = "pending"
	repo.binding.Generation++
	err := s.processWork(ctx, vm2apiLifecycleWork(repo))
	require.Error(t, err)
	require.Equal(t, "stopped", remote.vm.Status)
	require.Equal(t, "stopped", repo.binding.ObservedState)
	require.True(t, VM2APILocalExecutionAllowed(repo.binding.ObservedState))
}
