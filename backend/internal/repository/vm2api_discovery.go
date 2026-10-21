package repository

import (
	"context"
	"errors"
	"time"

	"github.com/lib/pq"
)

func (r *vm2apiRepository) refreshDiscoveredAccounts(ctx context.Context, ids []int64) error {
	var failures error
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return err
		}
		account, cancel := context.WithTimeout(ctx, time.Second)
		err := r.refreshAccount(account, id, false)
		cancel()
		var postgres *pq.Error
		if errors.As(err, &postgres) && postgres.Code == "55P03" {
			continue
		}
		// 慢账号和损坏账号只影响自己；后续发现周期会再次核对。
		if err != nil {
			failures = errors.Join(failures, err)
		}
	}
	return failures
}
