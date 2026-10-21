package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

type openAICPSRead struct {
	data []byte
	err  error
}

const openAICPSFailureDrainTimeout = 2500 * time.Millisecond

func newOpenAICPSReadPump(body io.ReadCloser) (<-chan openAICPSRead, func()) {
	events, stop, done := make(chan openAICPSRead, 1), make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for {
			buffer := make([]byte, 32<<10)
			n, err := body.Read(buffer)
			if n > 0 || err != nil {
				select {
				case events <- openAICPSRead{data: buffer[:n], err: err}:
				case <-stop:
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()
	return events, func() { close(stop); body.Close(); <-done }
}

// SSE 按原块输出，独立观察器只解析副本；断连后仍读取终态用于计费。
func (s *OpenAIGatewayService) deliverOpenAICPS(ctx context.Context, c *gin.Context, account *Account, resp *http.Response, start time.Time, body []byte) (*OpenAIForwardResult, error) {
	stream := gjson.GetBytes(body, "stream").Bool()
	model := gjson.GetBytes(body, "model").String()
	result := &OpenAIForwardResult{Stream: stream, Model: model, UpstreamModel: model, UpstreamHeaders: resp.Header.Clone(), UsageUnavailable: true, ReasoningEffort: CanonicalRequestedReasoningEffort(body, model)}
	defer func() { result.Duration = time.Since(start) }()
	if !isEventStreamResponse(resp.Header) {
		return s.deliverOpenAICPSJSON(c, account, resp, result)
	}
	limit := defaultMaxLineSize
	idle := 5 * time.Minute
	if s.cfg != nil {
		if s.cfg.Gateway.MaxLineSize > 0 {
			limit = s.cfg.Gateway.MaxLineSize
		}
		if s.cfg.Gateway.StreamDataIntervalTimeout > 0 {
			idle = time.Duration(s.cfg.Gateway.StreamDataIntervalTimeout) * time.Second
		}
	}
	observer := newOpenAICPSResponseObserver(s, c, account, result, start, limit)
	defer observer.applyFailureSideEffects()
	events, closePump := newOpenAICPSReadPump(resp.Body)
	defer closePump()
	timer := time.NewTimer(idle)
	defer timer.Stop()
	var firstTimer *time.Timer
	var firstDeadline <-chan time.Time
	var failureTimer *time.Timer
	var failureDeadline <-chan time.Time
	defer func() {
		if failureTimer != nil {
			failureTimer.Stop()
		}
	}()
	if timeout := s.openAICPSFirstOutputTimeout(c, body); timeout > 0 {
		remaining := time.Until(start.Add(timeout))
		if remaining <= 0 {
			return result, errOpenAISSEFirstOutput
		}
		firstTimer = time.NewTimer(remaining)
		firstDeadline = firstTimer.C
		defer firstTimer.Stop()
	}
readLoop:
	for {
		select {
		case event := <-events:
			if source, ok := resp.Body.(openAICPSResponseHeaderSource); ok {
				if h := source.OpenAICPSResponseHeaders(); h != nil {
					observer.mergeTransportHeaders(h)
				}
			}
			if len(event.data) > 0 {
				if !timer.Stop() {
					select {
					case <-timer.C:
					default:
					}
				}
				timer.Reset(idle)
				if err := observer.push(event.data); err != nil {
					return result, err
				}
				resp.Header = observer.headers.Clone()
				result.UsageUnavailable = !observer.usageSeen
				// 给随后 response.failed 留短窗口补充详情，不让裸错误等待整个 idle timeout。
				if observer.failure != nil && failureTimer == nil {
					failureTimer = time.NewTimer(openAICPSFailureDrainTimeout)
					failureDeadline = failureTimer.C
				}
				if firstTimer != nil && (observer.outputSeen || observer.terminal) {
					firstTimer.Stop()
					firstDeadline = nil
				}
				if stream {
					s.writeOpenAICPSChunk(c, account, resp, result, event.data)
				}
			}
			if event.err != nil {
				observer.finish()
				if observer.failure != nil {
					break readLoop
				}
				if !errors.Is(event.err, io.EOF) {
					return result, fmt.Errorf("CPS stream read: %w", event.err)
				}
				if !observer.terminal {
					return result, errors.New("CPS stream ended before terminal event")
				}
				break readLoop
			}
		case <-timer.C:
			if observer.failure != nil {
				break readLoop
			}
			return result, errOpenAISSEIdle
		case <-firstDeadline:
			return result, errOpenAISSEFirstOutput
		case <-failureDeadline:
			observer.finish()
			break readLoop
		case <-ctx.Done():
			result.ClientDisconnect = true
			ctx = context.WithoutCancel(ctx)
		}
	}
	result.Duration = time.Since(start)
	result.UsageUnavailable = !observer.usageSeen
	if !stream {
		if len(observer.finalJSON) == 0 {
			return result, errors.New("CPS stream has no final response")
		}
		writeOpenAIPassthroughResponseHeaders(c.Writer.Header(), resp.Header, s.responseHeaderFilter)
		s.relayOpenAICodexTurnState(c, account, resp.Header)
		MarkResponseCommitted(c)
		c.Data(resp.StatusCode, "application/json", observer.finalJSON)
	}
	if observer.failure != nil {
		return result, observer.failure
	}
	return result, nil
}

func (s *OpenAIGatewayService) writeOpenAICPSChunk(c *gin.Context, account *Account, resp *http.Response, result *OpenAIForwardResult, data []byte) {
	if result.ClientDisconnect {
		return
	}
	if c.Request.Context().Err() != nil {
		result.ClientDisconnect = true
		return
	}
	writeOpenAIPassthroughResponseHeaders(c.Writer.Header(), resp.Header, s.responseHeaderFilter)
	s.relayOpenAICodexTurnState(c, account, resp.Header)
	if id := resp.Header.Get("x-request-id"); id != "" {
		c.Header("x-request-id", id)
	}
	c.Header("Content-Type", "text/event-stream")
	c.Header("X-Accel-Buffering", "no")
	c.Header("Cache-Control", "no-cache")
	MarkResponseCommitted(c)
	if _, err := c.Writer.Write(data); err != nil {
		result.ClientDisconnect = true
		return
	}
	c.Writer.Flush()
}

func (s *OpenAIGatewayService) deliverOpenAICPSJSON(c *gin.Context, account *Account, resp *http.Response, result *OpenAIForwardResult) (*OpenAIForwardResult, error) {
	body, err := ReadUpstreamResponseBody(resp.Body, s.cfg, c, openAITooLargeError)
	if err != nil {
		return result, err
	}
	usage, seen := extractOpenAICPSUsageFromJSONBytes(body)
	result.Usage = usage
	result.UsageUnavailable = !seen
	result.ResponseID = extractOpenAIResponseIDFromJSONBytes(body)
	if observer := upstreamResponseModelObserverFromContext(c); observer != nil {
		observer.ObserveOpenAI(body, "json")
	}
	images := newOpenAIImageOutputCounter()
	images.AddJSONResponse(body)
	result.ImageCount, result.ImageOutputSizes = images.Count(), images.Sizes()
	writeOpenAIPassthroughResponseHeaders(c.Writer.Header(), resp.Header, s.responseHeaderFilter)
	MarkResponseCommitted(c)
	c.Data(resp.StatusCode, resp.Header.Get("Content-Type"), body)
	event := effectiveOpenAISSEEventType(body, "")
	if event == "" && gjson.GetBytes(body, "error").IsObject() {
		event = "error"
	}
	if gjson.GetBytes(body, "status").String() == "failed" || gjson.GetBytes(body, "response.status").String() == "failed" {
		event = "response.failed"
	}
	if event == "error" || event == "response.failed" {
		observer := newOpenAICPSResponseObserver(s, c, account, result, time.Now(), defaultMaxLineSize)
		observer.data, observer.event = body, event
		observer.observeEvent()
		if observer.failure == nil {
			observer.setFailure(event)
		}
		observer.applyFailureSideEffects()
		return result, observer.failure
	}
	return result, nil
}
