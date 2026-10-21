package service

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
)

const (
	vm2apiWorkerCount      = 4
	vm2apiWorkersPerBucket = 2
	vm2apiQueueTimeout     = 5 * time.Second
	vm2apiDiscoveryTimeout = 30 * time.Second
)

type vm2apiWorkerPool struct {
	service      *VM2APIService
	process      func(context.Context, *VM2APIWork) error
	pollInterval time.Duration
	jobTimeout   time.Duration
}

func (s *VM2APIService) workerPool() *vm2apiWorkerPool {
	return &vm2apiWorkerPool{service: s, process: s.processWork, pollInterval: 3 * time.Second, jobTimeout: vm2apiJobTimeout}
}

func (p *vm2apiWorkerPool) run(ctx context.Context) {
	var workers sync.WaitGroup
	workers.Add(1)
	go func() { defer workers.Done(); p.discover(ctx) }()
	defer workers.Wait()
	tick := time.NewTicker(p.pollInterval)
	defer tick.Stop()
	completed := make(chan string, vm2apiWorkerCount)
	active := make(map[string]int)
	for ctx.Err() == nil {
		p.dispatch(ctx, &workers, active, completed)
		select {
		case <-ctx.Done():
			return
		case bucket := <-completed:
			active[bucket]--
		case <-tick.C:
		}
	}
}

func (p *vm2apiWorkerPool) connectionBuckets(ctx context.Context) (map[string]string, error) {
	query, cancel := context.WithTimeout(ctx, vm2apiQueueTimeout)
	defer cancel()
	connections, err := p.service.repo.ListConnections(query)
	if err != nil {
		return nil, err
	}
	buckets := make(map[string]string, len(connections))
	for i := range connections {
		c := &connections[i]
		buckets[c.ID] = c.ID
		// 与请求限流完全使用同一个 URL+管理凭证键，连接别名也共享在途上限。
		if client, err := p.service.managementClient(c); err == nil {
			buckets[c.ID] = client.gateKey
		}
	}
	return buckets, nil
}

func (p *vm2apiWorkerPool) dispatch(ctx context.Context, workers *sync.WaitGroup, active map[string]int, completed chan<- string) {
	running := 0
	for _, count := range active {
		running += count
	}
	if running >= vm2apiWorkerCount {
		return
	}
	buckets, err := p.connectionBuckets(ctx)
	if err != nil {
		return
	}
	for running < vm2apiWorkerCount && ctx.Err() == nil {
		excluded := p.service.coolingConnectionIDs()
		for connection, bucket := range buckets {
			if active[bucket] >= vm2apiWorkersPerBucket {
				excluded = append(excluded, connection)
			}
		}
		query, cancel := context.WithTimeout(ctx, vm2apiQueueTimeout)
		work, err := p.service.repo.ClaimWork(query, uuid.NewString(), vm2apiWorkLease, excluded)
		cancel()
		if err != nil || work == nil {
			return
		}
		bucket, ok := buckets[work.Binding.ConnectionID]
		if !ok {
			bucket = work.Binding.ConnectionID
		}
		active[bucket]++
		running++
		// 仅有空闲执行位才领取；数据库租约继续保证跨进程、跨 generation 的同账号互斥。
		workers.Add(1)
		go func() {
			defer workers.Done()
			p.execute(ctx, work)
			completed <- bucket
		}()
	}
}

func (p *vm2apiWorkerPool) execute(ctx context.Context, work *VM2APIWork) {
	job, cancel := context.WithTimeout(ctx, p.jobTimeout)
	err := p.process(job, work)
	cancel()
	delay, message := vm2apiWorkResult(work, err, time.Now().UTC())
	if err == nil {
		delay = vm2apiJitter(delay)
	}
	// 停机也给已取消任务一个短预算释放租约，避免重启后整个账号再等 20 分钟。
	finish, finishCancel := context.WithTimeout(context.WithoutCancel(ctx), vm2apiQueueTimeout)
	defer finishCancel()
	if err := p.service.repo.FinishWork(finish, work.Lease, delay, message); err != nil && ctx.Err() == nil {
		slog.Warn("VM 托管任务结果保存失败")
	}
}

func (p *vm2apiWorkerPool) discover(ctx context.Context) {
	tick := time.NewTicker(p.pollInterval)
	defer tick.Stop()
	for ctx.Err() == nil {
		discovery, cancel := context.WithTimeout(ctx, vm2apiDiscoveryTimeout)
		err := p.service.repo.DiscoverAccounts(discovery)
		cancel()
		if err != nil && ctx.Err() == nil {
			slog.Warn("VM 托管任务发现失败")
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
