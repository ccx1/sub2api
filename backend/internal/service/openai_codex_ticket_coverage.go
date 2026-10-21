package service

import (
	"sync"
	"time"
)

const codexTicketCoverageInterval = 5 * time.Second

type CodexTicketAccountCoverage struct {
	StartedAt      time.Time `json:"started_at"`
	UpdatedAt      time.Time `json:"updated_at"`
	ReadySeconds   float64   `json:"ready_seconds"`
	MissingSeconds float64   `json:"missing_seconds"`
	Percent        *float64  `json:"percent"`
}

type CodexTicketCoverage struct {
	Accounts              map[int64]CodexTicketAccountCoverage `json:"accounts"`
	StartedAt             *time.Time                           `json:"started_at,omitempty"`
	UpdatedAt             *time.Time                           `json:"updated_at,omitempty"`
	AccountCount          int                                  `json:"account_count"`
	AverageReadySeconds   float64                              `json:"average_ready_seconds"`
	AverageMissingSeconds float64                              `json:"average_missing_seconds"`
	AveragePercent        *float64                             `json:"average_percent"`
	SampleIntervalSeconds int                                  `json:"sample_interval_seconds"`
}

type codexTicketCoverageAccount struct {
	started, last, readyUntil time.Time
	ready, missing            time.Duration
}

type codexTicketCoverageTracker struct {
	mu               sync.Mutex
	signature        string
	started, updated time.Time
	accounts         map[int64]codexTicketCoverageAccount
}

func (t *codexTicketCoverageTracker) observe(now time.Time, signature string, readyUntil map[int64]time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.accounts == nil || signature != t.signature {
		t.accounts = make(map[int64]codexTicketCoverageAccount)
		t.signature, t.started = signature, now
	}
	for id := range t.accounts {
		if _, ok := readyUntil[id]; !ok {
			delete(t.accounts, id)
		}
	}
	for id, until := range readyUntil {
		row := t.accounts[id]
		if row.started.IsZero() {
			row.started = now
		}
		elapsed := now.Sub(row.last)
		if !row.last.IsZero() && elapsed > 0 && elapsed <= 3*codexTicketCoverageInterval {
			end := now
			if row.readyUntil.Before(end) {
				end = row.readyUntil
			}
			ready := end.Sub(row.last)
			if ready < 0 {
				ready = 0
			}
			row.ready += ready
			row.missing += elapsed - ready
		}
		row.last, row.readyUntil = now, until
		t.accounts[id] = row
	}
	t.updated = now
}

func (t *codexTicketCoverageTracker) interrupt() {
	t.mu.Lock()
	defer t.mu.Unlock()
	for id, row := range t.accounts {
		row.last = time.Time{}
		t.accounts[id] = row
	}
}

func (t *codexTicketCoverageTracker) snapshot() CodexTicketCoverage {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := CodexTicketCoverage{SampleIntervalSeconds: int(codexTicketCoverageInterval / time.Second), Accounts: make(map[int64]CodexTicketAccountCoverage)}
	if t.started.IsZero() {
		return out
	}
	start, updated := t.started, t.updated
	out.StartedAt, out.UpdatedAt = &start, &updated
	var totalPercent float64
	for id, row := range t.accounts {
		account := CodexTicketAccountCoverage{StartedAt: row.started, UpdatedAt: t.updated, ReadySeconds: row.ready.Seconds(), MissingSeconds: row.missing.Seconds()}
		if total := row.ready + row.missing; total > 0 {
			p := 100 * float64(row.ready) / float64(total)
			account.Percent = &p
			totalPercent += p
			out.AccountCount++
			out.AverageReadySeconds += row.ready.Seconds()
			out.AverageMissingSeconds += row.missing.Seconds()
		}
		out.Accounts[id] = account
	}
	if out.AccountCount > 0 {
		n := float64(out.AccountCount)
		out.AverageReadySeconds /= n
		out.AverageMissingSeconds /= n
		percent := totalPercent / n
		out.AveragePercent = &percent
	}
	return out
}

// 只读内存快照；读取页面不会查询账号、发模型请求或改变票据首次使用时间。
func (s *OpenAIGatewayService) CodexTicketCoverageSnapshot() CodexTicketCoverage {
	if s == nil {
		return (&codexTicketCoverageTracker{}).snapshot()
	}
	return s.openaiCodexTicketCoverage.snapshot()
}
