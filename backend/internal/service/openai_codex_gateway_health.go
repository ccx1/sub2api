package service

import (
	"sync"
	"time"
)

// 进程内固定分钟桶，无请求正文、用户、账号或模型维度。只用于运维概览。
const codexGatewayMinutes = 15

var codexGatewayMonitor codexGatewayWindow

type codexGatewaySample struct {
	stream, interrupted, retried, failed bool
	ttft                                 *int
}
type codexMinute struct {
	minute                                                            int64
	requests, streams, interrupted, retried, failed, samples, totalMS int64
}
type codexGatewayWindow struct {
	mu      sync.Mutex
	buckets [codexGatewayMinutes]codexMinute
	check   *codexCompatibilityStatus
}
type codexCompatibilityStatus struct {
	Version   string    `json:"version"`
	Status    string    `json:"status"`
	Reason    string    `json:"reason,omitempty"`
	CheckedAt time.Time `json:"checked_at"`
}
type codexGatewayHealth struct {
	Minutes           int                       `json:"minutes"`
	Requests          int64                     `json:"requests"`
	Streams           int64                     `json:"streams"`
	Interrupted       int64                     `json:"interrupted"`
	Retried           int64                     `json:"retried"`
	TransformFailures int64                     `json:"transform_failures"`
	TTFTSamples       int64                     `json:"ttft_samples"`
	TTFTAvgMS         *float64                  `json:"ttft_avg_ms"`
	Compatibility     *codexCompatibilityStatus `json:"compatibility,omitempty"`
}

func (w *codexGatewayWindow) record(now time.Time, s codexGatewaySample) {
	nowMinute := now.Unix() / 60
	w.mu.Lock()
	defer w.mu.Unlock()
	bucket := &w.buckets[nowMinute%codexGatewayMinutes]
	if bucket.minute > nowMinute {
		return
	}
	if bucket.minute != nowMinute {
		*bucket = codexMinute{minute: nowMinute}
	}
	bucket.requests++
	if s.stream {
		bucket.streams++
	}
	if s.stream && s.interrupted {
		bucket.interrupted++
	}
	if s.retried {
		bucket.retried++
	}
	if s.failed {
		bucket.failed++
	}
	if s.ttft != nil && *s.ttft >= 0 {
		bucket.samples++
		bucket.totalMS += int64(*s.ttft)
	}
}

func (w *codexGatewayWindow) snapshot(now time.Time) *codexGatewayHealth {
	w.mu.Lock()
	buckets, check := w.buckets, w.check
	w.mu.Unlock()
	out := &codexGatewayHealth{Minutes: codexGatewayMinutes, Compatibility: check}
	var total int64
	for _, b := range buckets {
		age := now.Unix()/60 - b.minute
		if age < 0 || age >= codexGatewayMinutes {
			continue
		}
		out.Requests += b.requests
		out.Streams += b.streams
		out.Interrupted += b.interrupted
		out.Retried += b.retried
		out.TransformFailures += b.failed
		out.TTFTSamples += b.samples
		total += b.totalMS
	}
	if out.TTFTSamples > 0 {
		v := float64(total) / float64(out.TTFTSamples)
		out.TTFTAvgMS = &v
	}
	return out
}
