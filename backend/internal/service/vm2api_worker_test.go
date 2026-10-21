package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type vm2apiWorkerTestRepo struct {
	VM2APIRepository
	mu          sync.Mutex
	connections []VM2APIConnection
	queue       []*VM2APIWork
	leased      map[int64]bool
	finished    chan vm2apiWorkerTestResult
	discover    func(context.Context) error
	inspect     func(context.Context, int64) (*VM2APIAccountBinding, error)
}

type vm2apiWorkerTestResult struct {
	id      int64
	delay   time.Duration
	message string
}

func newVM2APIWorkerTestRepo(ids ...string) *vm2apiWorkerTestRepo {
	r := &vm2apiWorkerTestRepo{leased: map[int64]bool{}, finished: make(chan vm2apiWorkerTestResult, 32)}
	for i, conn := range ids {
		id := int64(i + 1)
		r.queue = append(r.queue, &VM2APIWork{Binding: &VM2APIAccountBinding{AccountID: id, ConnectionID: conn, DesiredState: "ready", Generation: 1}, Lease: VM2APILease{AccountID: id, Generation: 1}})
		if !slices.ContainsFunc(r.connections, func(c VM2APIConnection) bool { return c.ID == conn }) {
			r.connections = append(r.connections, VM2APIConnection{ID: conn, BaseURL: "http://" + conn + ".test", ManagementKeyCiphertext: "cipher:test"})
		}
	}
	return r
}

func (r *vm2apiWorkerTestRepo) ListConnections(context.Context) ([]VM2APIConnection, error) {
	return r.connections, nil
}
func (r *vm2apiWorkerTestRepo) DiscoverAccounts(ctx context.Context) error {
	if r.discover != nil {
		return r.discover(ctx)
	}
	return nil
}
func (r *vm2apiWorkerTestRepo) GetBinding(ctx context.Context, id int64) (*VM2APIAccountBinding, error) {
	return r.inspect(ctx, id)
}
func (r *vm2apiWorkerTestRepo) ClaimWork(_ context.Context, worker string, _ time.Duration, excluded []string) (*VM2APIWork, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, w := range r.queue {
		if r.leased[w.Binding.AccountID] || slices.Contains(excluded, w.Binding.ConnectionID) {
			continue
		}
		r.queue = append(r.queue[:i], r.queue[i+1:]...)
		r.leased[w.Binding.AccountID] = true
		w.Lease.WorkerID = worker
		return w, nil
	}
	return nil, nil
}
func (r *vm2apiWorkerTestRepo) FinishWork(ctx context.Context, lease VM2APILease, delay time.Duration, message string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	r.mu.Lock()
	delete(r.leased, lease.AccountID)
	r.mu.Unlock()
	r.finished <- vm2apiWorkerTestResult{lease.AccountID, delay, message}
	return nil
}

func runVM2APIWorkerTest(t *testing.T, repo *vm2apiWorkerTestRepo, process func(context.Context, *VM2APIWork) error) context.CancelFunc {
	t.Helper()
	s := NewVM2APIService(repo, vm2apiTestEncryptor{})
	p := s.workerPool()
	p.process, p.pollInterval = process, 5*time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); p.run(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Error("worker pool failed to stop")
		}
	})
	return cancel
}

func receiveVM2APIWorkerResult(t *testing.T, repo *vm2apiWorkerTestRepo) vm2apiWorkerTestResult {
	t.Helper()
	select {
	case result := <-repo.finished:
		return result
	case <-time.After(time.Second):
		t.Fatal("account did not complete independently")
		return vm2apiWorkerTestResult{}
	}
}

func TestVM2APIWorkersDoNotBlockOtherAccountsOnSameConnection(t *testing.T) {
	r := newVM2APIWorkerTestRepo("same", "same")
	blocked := make(chan struct{})
	runVM2APIWorkerTest(t, r, func(ctx context.Context, w *VM2APIWork) error {
		if w.Binding.AccountID == 1 {
			close(blocked)
			<-ctx.Done()
			return ctx.Err()
		}
		<-blocked
		return nil
	})
	require.Equal(t, int64(2), receiveVM2APIWorkerResult(t, r).id)
}

func TestVM2APIWorkersReserveCapacityAcrossManagementBuckets(t *testing.T) {
	r := newVM2APIWorkerTestRepo("alias-a", "alias-b", "alias-a", "alias-b", "healthy")
	for i := 0; i < 2; i++ {
		r.connections[i].BaseURL = "http://slow.test"
	}
	var mu sync.Mutex
	running, maximum := 0, 0
	runVM2APIWorkerTest(t, r, func(ctx context.Context, w *VM2APIWork) error {
		if w.Binding.ConnectionID == "healthy" {
			return nil
		}
		mu.Lock()
		running++
		maximum = max(maximum, running)
		mu.Unlock()
		<-ctx.Done()
		mu.Lock()
		running--
		mu.Unlock()
		return ctx.Err()
	})
	require.Equal(t, int64(5), receiveVM2APIWorkerResult(t, r).id)
	mu.Lock()
	defer mu.Unlock()
	require.LessOrEqual(t, maximum, 2)
}

func TestVM2APIWorkersDiscoveryDoesNotHoldDispatchAndStopWaits(t *testing.T) {
	r := newVM2APIWorkerTestRepo("a", "b")
	discoveryExited := make(chan struct{})
	r.discover = func(ctx context.Context) error { defer close(discoveryExited); <-ctx.Done(); return ctx.Err() }
	started, release := make(chan struct{}, 2), make(chan struct{})
	cancel := runVM2APIWorkerTest(t, r, func(ctx context.Context, _ *VM2APIWork) error {
		started <- struct{}{}
		<-ctx.Done()
		<-release
		return ctx.Err()
	})
	for i := 0; i < 2; i++ {
		select {
		case <-started:
		case <-time.After(time.Second):
			t.Fatal("blocked discovery stalled dispatch")
		}
	}
	cancel()
	select {
	case <-discoveryExited:
	case <-time.After(time.Second):
		t.Fatal("discovery was not canceled")
	}
	select {
	case <-r.finished:
		t.Fatal("job finished before cancellation cleanup completed")
	default:
	}
	close(release)
	for i := 0; i < 2; i++ {
		require.NotEmpty(t, receiveVM2APIWorkerResult(t, r).message)
	}
}

func TestVM2APIWorkersKeepFailureAndSuccessRetriesIndependent(t *testing.T) {
	r := newVM2APIWorkerTestRepo("same", "same")
	runVM2APIWorkerTest(t, r, func(_ context.Context, w *VM2APIWork) error {
		if w.Binding.AccountID == 1 {
			return errors.New("failed account")
		}
		w.Binding.ObservedState = "ready"
		return nil
	})
	results := map[int64]vm2apiWorkerTestResult{}
	for i := 0; i < 2; i++ {
		result := receiveVM2APIWorkerResult(t, r)
		results[result.id] = result
	}
	require.NotEmpty(t, results[1].message)
	require.Equal(t, 30*time.Second, results[1].delay)
	require.Empty(t, results[2].message)
	require.GreaterOrEqual(t, results[2].delay, 2*time.Minute)
}

func TestVM2APIWorkersNeverPreclaimBeyondAvailableCapacity(t *testing.T) {
	ids := make([]string, 12)
	for i := range ids {
		ids[i] = fmt.Sprintf("conn-%d", i)
	}
	r := newVM2APIWorkerTestRepo(ids...)
	started := make(chan struct{}, 12)
	runVM2APIWorkerTest(t, r, func(ctx context.Context, _ *VM2APIWork) error { started <- struct{}{}; <-ctx.Done(); return ctx.Err() })
	for i := 0; i < vm2apiWorkerCount; i++ {
		select {
		case <-started:
		case <-time.After(time.Second):
			t.Fatal("workers did not start")
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	require.Len(t, r.leased, vm2apiWorkerCount)
	require.Len(t, r.queue, len(ids)-vm2apiWorkerCount)
}
