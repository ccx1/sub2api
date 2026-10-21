package repository

import (
	"context"
	"sync"
)

// 通道锁让等待验证的请求可取消，不为每个等待者创建 goroutine。
type astraContextMutex struct {
	once  sync.Once
	token chan struct{}
}

func (m *astraContextMutex) init() { m.once.Do(func() { m.token = make(chan struct{}, 1) }) }

func (m *astraContextMutex) Lock() { _ = m.LockContext(context.Background()) }

func (m *astraContextMutex) LockContext(ctx context.Context) error {
	m.init()
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case m.token <- struct{}{}:
		if err := ctx.Err(); err != nil {
			m.Unlock()
			return err
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (m *astraContextMutex) Unlock() { <-m.token }
