package repository

import (
	"context"
	"errors"
	"io"
	"net/http"
	"sync"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func (s *httpUpstreamService) trackOpenAIHTTP2ReadFailures(resp *http.Response, req *http.Request, profile service.HTTPUpstreamProfile, entry *upstreamClientEntry) {
	if s == nil || resp == nil || req == nil || entry == nil || profile != service.HTTPUpstreamProfileOpenAI || entry.protocolMode != upstreamProtocolModeOpenAIH2 {
		return
	}
	if openAIHTTP2ResponseBodyIsEmpty(resp, req) {
		if req.Context().Err() == nil {
			s.recordOpenAIHTTP2Success(profile, entry.protocolMode, entry.proxyKey)
		}
		return
	}
	if resp.Body == nil {
		return
	}
	ctx := req.Context()
	resp.Body = &openAIHTTP2FeedbackBody{ReadCloser: resp.Body, onReadDone: func(err error) {
		if ctx.Err() != nil {
			return
		}
		if errors.Is(err, io.EOF) {
			s.recordOpenAIHTTP2Success(profile, entry.protocolMode, entry.proxyKey)
		} else {
			s.recordOpenAIHTTP2Failure(profile, entry.protocolMode, entry.proxyKey, err)
		}
	}}
}

type upstreamResponseBodyStateKey struct{}

type upstreamBodyObservationTransport struct{ base http.RoundTripper }

func observeUpstreamResponseBodies(base http.RoundTripper) http.RoundTripper {
	return &upstreamBodyObservationTransport{base: base}
}

func (t *upstreamBodyObservationTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.base.RoundTrip(req)
	if err == nil {
		observeUpstreamResponseBody(req, resp)
	}
	return resp, err
}

type upstreamResponseBodyState struct {
	response *http.Response
	empty    bool
}

func ensureUpstreamResponseBodyState(req *http.Request) *http.Request {
	if req == nil {
		return nil
	}
	if _, ok := req.Context().Value(upstreamResponseBodyStateKey{}).(*upstreamResponseBodyState); ok {
		return req
	}
	return req.WithContext(context.WithValue(req.Context(), upstreamResponseBodyStateKey{}, &upstreamResponseBodyState{}))
}

// 在解压和连接跟踪包装之前记录真实的空正文，避免把未读完当成连接健康。
func observeUpstreamResponseBody(req *http.Request, resp *http.Response) {
	if req == nil || resp == nil {
		return
	}
	state, _ := req.Context().Value(upstreamResponseBodyStateKey{}).(*upstreamResponseBodyState)
	if state == nil || state.response == resp {
		return
	}
	state.empty = resp.Body == nil || resp.Body == http.NoBody
	state.response = resp
}

func openAIHTTP2ResponseBodyIsEmpty(resp *http.Response, req *http.Request) bool {
	if resp == nil {
		return false
	}
	if req != nil {
		if state, _ := req.Context().Value(upstreamResponseBodyStateKey{}).(*upstreamResponseBodyState); state != nil && state.response == resp {
			return state.empty
		}
	}
	if body, ok := resp.Body.(*cancelOnCloseBody); ok {
		return body.ReadCloser == nil || body.ReadCloser == http.NoBody
	}
	return resp.Body == nil || resp.Body == http.NoBody
}

type openAIHTTP2FeedbackBody struct {
	io.ReadCloser
	onReadDone func(error)
	once       sync.Once
}

func (b *openAIHTTP2FeedbackBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err != nil {
		b.once.Do(func() { b.onReadDone(err) })
	}
	return n, err
}
