package service

import (
	"context"
	"errors"
	"net"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"go.uber.org/zap"
)

// vm2api 连不上时只短暂避让：平台重启通常一分钟内恢复，十分钟的通用传输冷却会把整批 VM 账号一起拖下线。
const vm2apiUnreachableTempUnschedDuration = time.Minute

// vm2apiInferenceTransportError 不携带地址或原始错误，只保留“是否属于连不上”的判断，避免把内部地址传给用户。
type vm2apiInferenceTransportError struct{ unreachable bool }

func (e *vm2apiInferenceTransportError) Error() string { return "VM 托管服务连接失败" }

func newVM2APIInferenceTransportError(cause error) error {
	return &vm2apiInferenceTransportError{unreachable: vm2apiTransportUnreachable(cause)}
}

// 只有建立连接阶段的失败算“连不上”（拒绝连接、路由/DNS 失败、建连超时）；
// 已连上后的超时或断流可能是上游慢，只切号不冷却。
func vm2apiTransportUnreachable(err error) bool {
	if err == nil {
		return false
	}
	if classifyUpstreamTransportError(err) != upstreamTransportTransient {
		return true
	}
	var opErr *net.OpError
	return errors.As(err, &opErr) && opErr.Op == "dial"
}

func vm2apiInferenceUnreachable(err error) bool {
	var transport *vm2apiInferenceTransportError
	return errors.As(err, &transport) && transport.unreachable
}

// tempUnscheduleVM2APIUnreachable 持久化一分钟的临时不可调度；返回冷却截止时间，失败时返回零值。
func tempUnscheduleVM2APIUnreachable(ctx context.Context, repo AccountRepository, account *Account) time.Time {
	if repo == nil || account == nil || account.ID <= 0 {
		return time.Time{}
	}
	until := time.Now().Add(vm2apiUnreachableTempUnschedDuration)
	reason := "VM 托管服务连接失败，短暂避让"
	bgCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), openAIAccountStateUpdateTimeout)
	defer cancel()
	log := logger.L().With(zap.String("component", "service.vm2api_forward"))
	if err := repo.SetTempUnschedulable(bgCtx, account.ID, until, reason); err != nil {
		log.Warn("vm2api.account_temp_unschedule_unreachable_failed", zap.Int64("account_id", account.ID), zap.Error(err))
		return time.Time{}
	}
	log.Warn("vm2api.account_temp_unscheduled_unreachable",
		zap.Int64("account_id", account.ID),
		zap.String("account_name", account.Name),
		zap.String("platform", account.Platform),
		zap.Time("until", until),
	)
	return until
}

func (s *GatewayService) coolDownVM2APIUnreachable(ctx context.Context, account *Account, err error) {
	if s == nil || !vm2apiInferenceUnreachable(err) {
		return
	}
	tempUnscheduleVM2APIUnreachable(ctx, s.accountRepo, account)
}

func (s *OpenAIGatewayService) coolDownVM2APIUnreachable(ctx context.Context, account *Account, err error) {
	if s == nil || !vm2apiInferenceUnreachable(err) {
		return
	}
	if until := tempUnscheduleVM2APIUnreachable(ctx, s.accountRepo, account); !until.IsZero() {
		// 本进程立即避让，不等账号快照传播。
		s.BlockAccountScheduling(account, until, "vm2api_unreachable")
	}
}
