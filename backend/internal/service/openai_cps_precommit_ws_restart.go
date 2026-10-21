package service

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/requestcapture"
	openaiwsv2 "github.com/Wei-Shaw/sub2api/internal/service/openai_ws_v2"
	coderws "github.com/coder/websocket"
	"github.com/google/uuid"
	"github.com/tidwall/gjson"
)

type openAICPSReleasedFrameConn struct {
	openaiwsv2.FrameConn
	release   func()
	closeOnce sync.Once
	closeErr  error
}

func (f *openAICPSReleasedFrameConn) Close() error {
	f.closeOnce.Do(func() {
		f.closeErr = f.FrameConn.Close()
		if f.release != nil {
			f.release()
		}
	})
	return f.closeErr
}
func (f *openAICPSReleasedFrameConn) OpenAICPSResponseHeaders() http.Header {
	if source, ok := f.FrameConn.(openAICPSResponseHeaderSource); ok {
		return source.OpenAICPSResponseHeaders()
	}
	return nil
}

func (r *openAICPSWSTurnRuntime) restartBeforeCommit(ctx context.Context, body []byte, proof *openAICPSReplayProof) (openaiwsv2.FrameConn, error) {
	if r.completed.Load() != 0 || r.active.Load() > 1 || openAICPSCreateDependsOnServerState(body) {
		return nil, NewOpenAIWSClientCloseError(coderws.StatusGoingAway, "CPS recovery requires a fresh first turn; reconnect with complete context", nil)
	}
	r.service.expireOpenAICPSConnection(r.connectionID)
	r.connectionID, r.nativeWS = "", false
	if proof.Kind == "account" {
		if getAPIKeyFromContext(r.c) == nil {
			return nil, &openAICPSStreamError{Payload: proof.Payload, message: proof.Message}
		}
		r.service.handleOpenAICPSFailureAccountSideEffects(ctx, r.account, gjson.GetBytes(body, "model").String(), proof.Headers, proof.Payload)
		return nil, r.service.newOpenAIAccountFailoverError(r.account, proof.Status, proof.Headers, proof.Payload, proof.Message, true, false)
	}
	if err := r.checkBinding(gjson.GetBytes(body, "model").String(), body); err != nil {
		return nil, err
	}
	if err := r.service.waitOpenAICPSWSRetry(ctx, 0, time.Now(), &openAIWSDialError{ResponseHeaders: proof.Headers}); err != nil {
		return nil, err
	}
	frames, headers, receipt, anchor, release, err := r.service.openOpenAICPSIngressTransport(ctx, r.c, r.account, r.token, body)
	if err != nil {
		if release != nil {
			release()
		}
		return nil, err
	}
	if anchor != nil {
		frames.Close()
		if release != nil {
			release()
		}
		return nil, NewOpenAIWSClientCloseError(coderws.StatusGoingAway, "CPS replay requires the original account egress", nil)
	}
	if err = receipt.validate(time.Now()); err != nil {
		frames.Close()
		if release != nil {
			release()
		}
		return nil, err
	}
	_, httpTransport := frames.(*openAICPSHTTPFrameConn)
	observed := r.observeRestartedFrames(ctx, frames, headers, gjson.GetBytes(body, "model").String())
	if err = observed.WriteFrame(ctx, coderws.MessageText, body); err != nil {
		observed.Close()
		if release != nil {
			release()
		}
		return nil, err
	}
	r.nativeWS = !httpTransport
	if r.nativeWS {
		r.connectionID = "cps_ws_" + uuid.NewString()
	}
	r.headers = headers.Clone()
	connectionID := r.connectionID
	return &openAICPSReleasedFrameConn{FrameConn: observed, release: func() {
		r.service.expireOpenAICPSConnection(connectionID)
		if release != nil {
			release()
		}
	}}, nil
}

func (r *openAICPSWSTurnRuntime) observeRestartedFrames(ctx context.Context, frames openaiwsv2.FrameConn, headers http.Header, model string) *openAICPSObservedFrameConn {
	state := r.service.newOpenAICPSResponseState(ctx, r.account, headers, model)
	source, _ := frames.(openAICPSResponseHeaderSource)
	frames = &randomProxyObservedWSFrameConn{FrameConn: frames, account: r.account, source: r.service.accountRepo}
	if capture := requestcapture.FromContext(ctx); capture != nil {
		frames = &captureUpstreamFrameConn{FrameConn: frames, capture: capture, account: r.account.ID}
	}
	return &openAICPSObservedFrameConn{FrameConn: frames, state: state, headerSource: source}
}
