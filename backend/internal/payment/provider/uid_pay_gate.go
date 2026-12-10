package provider

import "context"

// 查询缓存的并发等待服从当前请求，避免被其他慢请求拖过截止时间。
type uidReceiptGate chan struct{}

func (g uidReceiptGate) acquire(ctx context.Context) error {
	select {
	case g <- struct{}{}:
		if err := ctx.Err(); err != nil {
			<-g
			return err
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (g uidReceiptGate) release() { <-g }
