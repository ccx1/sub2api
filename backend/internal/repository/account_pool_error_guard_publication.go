package repository

import (
	"context"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/poolguard"
	"github.com/google/uuid"
)

type poolGuardSettlement struct {
	account int64
	event   string
	lost    bool
}

// Exclusions and caller cancellation settle without adding denominator events.
// A close, EOF and cancellation racing each other can complete only once.
func (g *accountPoolErrorGuard) observation(ctx context.Context, id int64, version, event string, known func(poolguard.Outcome)) func(poolguard.Outcome) {
	var once sync.Once
	var leaseMu sync.Mutex
	active := true
	var timer *time.Timer
	var renew func()
	renew = func() {
		leaseMu.Lock()
		defer leaseMu.Unlock()
		if !active {
			return
		}
		// Long-lived bodies renew before their one-hour lease ends. The
		// timer stops on EOF/Close/caller cancellation; crashes still expire.
		renewCtx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
		err := g.store.Admit(renewCtx, id, event)
		cancel()
		if err != nil {
			g.gap(id, "")
		}
		timer = time.AfterFunc(30*time.Minute, renew)
	}
	timer = time.AfterFunc(30*time.Minute, renew)
	complete := func(out poolguard.Outcome) {
		once.Do(func() {
			leaseMu.Lock()
			active = false
			timer.Stop()
			leaseMu.Unlock()
			if !out.Known {
				if out.Incomplete && ctx.Err() == nil {
					g.loseObservation(id, version, event)
					return
				}
				g.settleAdmission(id, event, false)
				return
			}
			known(out)
		})
	}
	stop := context.AfterFunc(ctx, func() { complete(poolguard.Outcome{}) })
	return func(out poolguard.Outcome) {
		stop()
		complete(out)
	}
}

func (g *accountPoolErrorGuard) settleAdmission(id int64, event string, lost bool) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	if err := g.store.SettleAdmission(ctx, id, event, lost); err != nil {
		// A failed release leaves the shared lease in place, and its local gap
		// is retried through the existing bounded publisher/recovery path.
		g.mu.Lock()
		if g.settlements == nil {
			g.settlements = map[string]poolGuardSettlement{}
		}
		if len(g.settlements) < 4096 {
			g.settlements[event] = poolGuardSettlement{account: id, event: event, lost: lost}
		} else {
			// Unretained releases stay fenced by their shared bounded leases.
			g.gapOverflow = true
		}
		g.mu.Unlock()
		g.gap(id, "")
		return false
	}
	return true
}
func (g *accountPoolErrorGuard) loseObservation(id int64, version, event string) {
	// Publish a scoped gap before releasing the shared admission. If publication
	// fails, the atomic account-wide loss marker still prevents a false pause.
	published := g.gap(id, version)
	g.settleAdmission(id, event, !published)
}

func (g *accountPoolErrorGuard) gap(id int64, version string) bool {
	g.mu.Lock()
	g.rememberGap(poolguard.Gap{Account: id, Version: version})
	g.mu.Unlock()
	// This path has its own bounded publisher: a saturated collector cannot
	// hide a gateway's gap until that account happens to receive another request.
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	return g.flushGaps(ctx)
}

// Caller holds mu. Never discard uncertainty when the bounded map fills.
func (g *accountPoolErrorGuard) rememberGap(gap poolguard.Gap) {
	if g.gaps == nil {
		g.gaps = map[poolguard.Gap]bool{}
	}
	if g.gaps[gap] || len(g.gaps) < 4096 {
		g.gaps[gap] = true
	} else {
		g.gapOverflow = true
	}
}

func (g *accountPoolErrorGuard) flushGaps(ctx context.Context) bool {
	g.mu.Lock()
	if g.publishing {
		g.mu.Unlock()
		return false
	}
	if len(g.gaps) == 0 && !g.gapOverflow && len(g.settlements) == 0 && g.publication == "" {
		g.mu.Unlock()
		return true
	}
	g.publishing = true
	if g.publication == "" {
		g.publication = uuid.NewString()
	}
	publication := g.publication
	g.mu.Unlock()
	err := g.store.BeginGapPublication(ctx, publication)
	g.mu.Lock()
	if err != nil {
		g.publishing = false
		g.mu.Unlock()
		return false
	}
	for {
		if len(g.settlements) > 0 {
			var pending poolGuardSettlement
			for _, pending = range g.settlements {
				break
			}
			g.mu.Unlock()
			err := g.store.SettleAdmission(ctx, pending.account, pending.event, pending.lost)
			g.mu.Lock()
			if err != nil {
				g.publishing = false
				g.mu.Unlock()
				return false
			}
			delete(g.settlements, pending.event)
			continue
		}
		if len(g.gaps) == 0 && !g.gapOverflow {
			// Keep mu until the fence is released: a new gap must either
			// join this publication or start a new fenced publication.
			err := g.store.EndGapPublication(ctx, publication)
			if err == nil {
				g.publication = ""
			}
			g.publishing = false
			g.mu.Unlock()
			return err == nil
		}
		pending, overflow := g.gaps, g.gapOverflow
		g.gaps, g.gapOverflow = map[poolguard.Gap]bool{}, false
		g.mu.Unlock()
		gaps := make([]poolguard.Gap, 0, len(pending))
		for gap := range pending {
			gaps = append(gaps, gap)
		}
		err := g.store.MarkGaps(ctx, gaps, overflow)
		g.mu.Lock()
		if err != nil {
			g.gapOverflow = g.gapOverflow || overflow
			for gap := range pending {
				g.rememberGap(gap)
			}
			g.publishing = false
			g.mu.Unlock()
			return false
		}
		// Drain gaps that arrived during publication too; gateways need no
		// subsequent response or background evaluator to publish that tail.
	}
}
