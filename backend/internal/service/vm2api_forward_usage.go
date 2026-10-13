package service

import (
	"bytes"
	"io"
	"sync"

	"github.com/tidwall/gjson"
)

// 现有兼容转换器只保留缓存总量。额外观察原始 usage，保留 5m/1h 账单口径。
type vm2apiClaudeUsageReader struct {
	io.ReadCloser
	mu                       sync.Mutex
	pending                  []byte
	discardLine              bool
	cache5m, cache1h         int
	cache5mSeen, cache1hSeen bool
}

func (r *vm2apiClaudeUsageReader) Read(buffer []byte) (int, error) {
	n, err := r.ReadCloser.Read(buffer)
	remaining := buffer[:n]
	for len(remaining) > 0 {
		end := bytes.IndexByte(remaining, '\n')
		if end < 0 {
			r.appendLine(remaining)
			break
		}
		r.appendLine(remaining[:end])
		if !r.discardLine {
			r.observeUsage(r.pending)
		}
		r.pending = r.pending[:0]
		r.discardLine = false
		remaining = remaining[end+1:]
	}
	if err == io.EOF && !r.discardLine {
		r.observeUsage(r.pending)
		r.pending = nil
	}
	return n, err
}

func (r *vm2apiClaudeUsageReader) appendLine(fragment []byte) {
	if r.discardLine {
		return
	}
	// 非 usage 的长内容块不能让旁路观察器累积无界内存。
	if len(r.pending)+len(fragment) > 1024*1024 {
		r.pending = nil
		r.discardLine = true
		return
	}
	r.pending = append(r.pending, fragment...)
}

func (r *vm2apiClaudeUsageReader) observeUsage(line []byte) {
	if !bytes.HasPrefix(line, []byte("data:")) {
		return
	}
	data := bytes.TrimSpace(line[5:])
	usage := gjson.GetBytes(data, "usage")
	if !usage.Exists() {
		usage = gjson.GetBytes(data, "message.usage")
	}
	if !usage.Exists() {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if value := usage.Get("cache_creation.ephemeral_5m_input_tokens"); value.Exists() {
		r.cache5m = max(int(value.Int()), 0)
		r.cache5mSeen = true
	}
	if value := usage.Get("cache_creation.ephemeral_1h_input_tokens"); value.Exists() {
		r.cache1h = max(int(value.Int()), 0)
		r.cache1hSeen = true
	}
}

func (r *vm2apiClaudeUsageReader) cacheDurations() (int, int, bool, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.cache5m, r.cache1h, r.cache5mSeen, r.cache1hSeen
}
