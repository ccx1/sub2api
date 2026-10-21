package service

import (
	"context"
	"io"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
)

func TestOpenAICPSHTTPPreservesSeparateTerminalTail(t *testing.T) {
	body := []byte(`{"model":"gpt-5.5","stream":true}`)
	s, u, a, c, w := cpsHTTPFixture(t, body, "")
	reader, writer := io.Pipe()
	u.resp.Body = reader
	tail := "data: [DONE]\r\n\r\n: final comment\r\n\r\n"
	written := make(chan error, 1)
	go func() {
		_, err := io.WriteString(writer, cpsHTTPStream)
		if err == nil {
			_, err = io.WriteString(writer, tail)
		}
		written <- err
		_ = writer.Close()
	}()
	_, err := s.Forward(context.Background(), c, a, body)
	require.NoError(t, err)
	require.NoError(t, <-written)
	require.Equal(t, cpsHTTPStream+tail, w.Body.String())
}

func TestOpenAICPSObserverHonorsTTFTMode(t *testing.T) {
	previous, _ := gatewayForwardingCache.Load().(*cachedGatewayForwardingSettings)
	if previous == nil {
		previous = &cachedGatewayForwardingSettings{}
	}
	t.Cleanup(func() { gatewayForwardingCache.Store(previous) })
	for _, mode := range []string{OpenAITTFTModeSemantic, OpenAITTFTModeVisible} {
		t.Run(mode, func(t *testing.T) {
			gatewayForwardingCache.Store(&cachedGatewayForwardingSettings{openAITTFTMode: mode})
			s, _, a, c, _ := cpsHTTPFixture(t, nil, "")
			result := &OpenAIForwardResult{}
			observer := newOpenAICPSResponseObserver(s, c, a, result, time.Now(), 1<<20)
			require.NoError(t, observer.push([]byte("data: {\"type\":\"response.output_item.added\",\"item\":{\"type\":\"reasoning\",\"summary\":[]}}\n\n")))
			if mode == OpenAITTFTModeVisible {
				require.Nil(t, result.FirstTokenMs)
			} else {
				require.NotNil(t, result.FirstTokenMs)
			}
			require.NoError(t, observer.push([]byte("data: {\"type\":\"response.output_text.delta\",\"delta\":\"hello\"}\n\n")))
			require.NotNil(t, result.FirstTokenMs)
		})
	}
}

func TestOpenAICPSHTTPHighEffortFirstOutputTimeout(t *testing.T) {
	prepareCPSTimeoutTest(t)
	synctest.Test(t, func(t *testing.T) {
		body := []byte(`{"model":"gpt-5.5","stream":true,"reasoning":{"effort":"high"}}`)
		s, u, a, c, w := cpsHTTPFixture(t, body, "")
		s.cfg.Gateway.OpenAIFirstOutputTimeoutSeconds = 1
		s.cfg.Gateway.OpenAIHighEffortFirstOutputTimeoutSeconds = 3
		reader, writer := io.Pipe()
		u.resp.Body = reader
		go func() {
			defer writer.Close()
			time.Sleep(2 * time.Second)
			_, _ = io.WriteString(writer, cpsHTTPStream)
		}()
		_, err := s.Forward(context.Background(), c, a, body)
		require.NoError(t, err)
		require.Equal(t, cpsHTTPStream, w.Body.String())
	})
}
