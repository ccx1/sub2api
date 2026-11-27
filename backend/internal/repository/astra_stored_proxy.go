package repository

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

var _ service.AstraStoredProxyResolver = (*accountRepository)(nil)

// 旧票只复用仍处于来源实时池内的原出口，不因库存命中扩大代理范围。
func (r *accountRepository) RestoreAstraSourceProxy(ctx context.Context, source, borrower, proxyID int64, egress string) (*service.Proxy, error) {
	state, err := r.astraSourceProxySnapshot(ctx, source)
	if err != nil {
		return nil, err
	}
	if proxyID == 0 {
		lease := state.lease(nil)
		if fmt.Sprintf("%x", sha256.Sum256(nil)) != egress {
			return nil, service.ErrAstraProxyLeaseChanged
		}
		return nil, r.ValidateAstraSourceProxy(ctx, lease, borrower)
	}
	for _, candidate := range state.eligible {
		if candidate.proxy.ID != proxyID {
			continue
		}
		actual := fmt.Sprintf("%x", sha256.Sum256([]byte(strings.TrimSpace(candidate.proxy.URL()))))
		if actual != egress {
			return nil, service.ErrAstraProxyLeaseChanged
		}
		lease := state.lease(candidate.proxy)
		if err := r.ValidateAstraSourceProxy(ctx, lease, borrower); err != nil {
			return nil, err
		}
		return lease.Proxy, nil
	}
	return nil, service.ErrAstraProxyLeaseChanged
}
