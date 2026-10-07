package repository

import (
	"context"
	"fmt"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

type astraProxyCooldownCountHook struct {
	sourceKey   string
	borrowerKey string
	transport   atomic.Int64
	source      atomic.Int64
	borrower    atomic.Int64
}

func (h *astraProxyCooldownCountHook) DialHook(next redis.DialHook) redis.DialHook { return next }

func (h *astraProxyCooldownCountHook) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return next
}

func (h *astraProxyCooldownCountHook) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(ctx context.Context, cmd redis.Cmder) error {
		args := cmd.Args()
		if len(args) > 1 && cmd.Name() == "evalsha" && args[1] == proxyTransportCoolingScript.Hash() {
			h.transport.Add(1)
		}
		if len(args) > 1 && cmd.Name() == "zscore" {
			if args[1] == h.sourceKey {
				h.source.Add(1)
			}
			if args[1] == h.borrowerKey {
				h.borrower.Add(1)
			}
		}
		return next(ctx, cmd)
	}
}

func TestAstraSourceProxyValidationChecksOnlyPinnedProxyCooldown(t *testing.T) {
	for _, poolSize := range []int{1, 100} {
		t.Run(strconv.Itoa(poolSize), func(t *testing.T) {
			first := ipGuardCandidate(1, "203.0.113.1")
			f := newAstraSourceProxyTest(t, 0, first)
			lease := f.selectProxy(t, service.AstraSourceProxyRequest{})
			candidates := []proxyPoolCandidate{first}
			for i := 2; i <= poolSize; i++ {
				candidates = append(candidates, ipGuardCandidate(int64(i), fmt.Sprintf("proxy-%d.example", i)))
			}
			f.pool.loadCandidates = astraCandidatesLoader(candidates...)
			borrower := f.account(t)
			hook := &astraProxyCooldownCountHook{sourceKey: proxyPoolFailureKey(strconv.FormatInt(f.id, 10)), borrowerKey: proxyPoolFailureKey(strconv.FormatInt(borrower, 10))}
			f.pool.rdb.AddHook(hook)
			for _, actualAccount := range []int64{0, f.id, borrower} {
				hook.transport.Store(0)
				hook.source.Store(0)
				hook.borrower.Store(0)
				require.NoError(t, f.repo.ValidateAstraSourceProxy(t.Context(), lease, actualAccount))
				require.EqualValues(t, 1, hook.transport.Load(), "transport/IP checks must not scale with pool size")
				require.EqualValues(t, 1, hook.source.Load(), "source cooldown is checked once even when source is the borrower")
				if actualAccount == borrower {
					require.EqualValues(t, 1, hook.borrower.Load())
				} else {
					require.Zero(t, hook.borrower.Load())
				}
			}
		})
	}
}

func TestAstraSourceProxyValidationStillRejectsPinnedCooling(t *testing.T) {
	for _, reason := range []string{"transport", "ip", "source"} {
		t.Run(reason, func(t *testing.T) {
			candidate := ipGuardCandidate(1, "203.0.113.1")
			f := newAstraSourceProxyTest(t, 0, candidate)
			lease := f.selectProxy(t, service.AstraSourceProxyRequest{})
			switch reason {
			case "transport":
				require.NoError(t, f.pool.ReportTransportFailure(t.Context(), 0, candidate.proxy))
			case "ip":
				seedProxyIPGuard(t, f.pool, candidate.proxy.Host, true, 0)
			case "source":
				now, err := f.pool.rdb.Time(t.Context()).Result()
				require.NoError(t, err)
				require.NoError(t, f.pool.rdb.ZAdd(t.Context(), proxyPoolFailureKey(strconv.FormatInt(f.id, 10)), redis.Z{Score: float64(now.Add(time.Minute).Unix()), Member: "1"}).Err())
			}
			require.ErrorIs(t, f.repo.ValidateAstraSourceProxy(t.Context(), lease, 0), service.ErrAstraProxyLeaseChanged)
		})
	}
}
