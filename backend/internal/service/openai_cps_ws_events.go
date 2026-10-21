package service

import (
	"context"
	"net/http"
	"slices"
	"sync"

	openaiwsv2 "github.com/Wei-Shaw/sub2api/internal/service/openai_ws_v2"
	coderws "github.com/coder/websocket"
	"github.com/tidwall/gjson"
)

type openAICPSResponseHeaderSource interface{ OpenAICPSResponseHeaders() http.Header }

type openAICPSObservedFrameConn struct {
	openaiwsv2.FrameConn
	state         *openAICPSResponseState
	headerSource  openAICPSResponseHeaderSource
	sourceMu      sync.Mutex
	sourceHeaders http.Header
}

func (f *openAICPSObservedFrameConn) WriteFrame(ctx context.Context, kind coderws.MessageType, payload []byte) error {
	if gjson.GetBytes(payload, "type").String() == "response.create" {
		f.sourceMu.Lock()
		f.sourceHeaders = nil
		f.sourceMu.Unlock()
	}
	return f.FrameConn.WriteFrame(ctx, kind, payload)
}

func (f *openAICPSObservedFrameConn) refreshResponseHeaders() {
	if f.headerSource == nil {
		return
	}
	latest := f.headerSource.OpenAICPSResponseHeaders()
	f.sourceMu.Lock()
	defer f.sourceMu.Unlock()
	changed := make(http.Header)
	for key, values := range latest {
		if !slices.Equal(values, f.sourceHeaders[key]) {
			changed[key] = values
		}
	}
	f.sourceHeaders = latest.Clone()
	// 静态握手头只合并一次，不能在下一业务帧覆盖流内更新的 turn state 或配额。
	f.state.Merge(changed)
}

func (f *openAICPSObservedFrameConn) OpenAICPSResponseHeaders() http.Header {
	return f.state.Headers()
}

func (f *openAICPSObservedFrameConn) ReadFrame(ctx context.Context) (coderws.MessageType, []byte, error) {
	for {
		kind, payload, err := f.FrameConn.ReadFrame(ctx)
		if err != nil {
			return kind, payload, err
		}
		f.refreshResponseHeaders()
		if !f.state.Observe(payload) {
			return kind, payload, nil
		}
	}
}

func (r *openAICPSWSTurnRuntime) responseHeaders() http.Header {
	if r.responseHeaderSource != nil {
		return r.responseHeaderSource.OpenAICPSResponseHeaders()
	}
	return r.headers.Clone()
}
