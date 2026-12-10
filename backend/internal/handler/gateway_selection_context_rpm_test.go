//go:build unit

package handler

import (
	"context"
	"net/http"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

type gatewaySelectionRPM struct {
	service.UserRPMCache
	users  int
	groups map[int64]int
}

func (r *gatewaySelectionRPM) IncrementUserRPM(context.Context, int64) (int, error) {
	r.users++
	return r.users, nil
}

func (r *gatewaySelectionRPM) IncrementUserGroupRPM(_ context.Context, _, groupID int64) (int, error) {
	r.groups[groupID]++
	return r.groups[groupID], nil
}

func TestGatewaySelectionContextReusesUserRPMAndChecksTargetGroup(t *testing.T) {
	for _, endpoint := range gatewaySelectionEndpoints() {
		for _, exhausted := range []bool{false, true} {
			t.Run(endpoint.name+map[bool]string{false: "/admitted", true: "/group_exhausted"}[exhausted], func(t *testing.T) {
				f := newGatewaySelectionFixture(t, endpoint)
				f.h.cfg.RunMode = config.RunModeStandard
				f.key.User.RPMLimit = 1
				f.fallback.RPMLimit = 1
				rpm := &gatewaySelectionRPM{groups: map[int64]int{}}
				if exhausted {
					rpm.groups[f.fallback.ID] = 1
				}
				f.h.billingCacheService = service.NewBillingCacheService(nil, &gatewaySelectionUsers{user: f.key.User}, nil, nil, rpm, nil, f.h.cfg, nil)
				t.Cleanup(f.h.billingCacheService.Stop)
				endpoint.run(f.h, f.c)
				if exhausted {
					require.Equal(t, http.StatusTooManyRequests, f.response.Code, f.response.Body.String())
					require.Zero(t, f.upstream.calls)
					require.Equal(t, 2, rpm.groups[f.fallback.ID])
				} else {
					require.Equal(t, http.StatusBadRequest, f.response.Code, f.response.Body.String())
					require.Equal(t, 1, f.upstream.calls, "the fixture upstream must receive the admitted request")
					require.Equal(t, 1, rpm.groups[f.fallback.ID])
				}
				require.Equal(t, 1, rpm.users, "fallback revalidation must not consume a second user RPM")
				assertGatewaySelectionSlotsReleased(t, f)
			})
		}
	}
}
