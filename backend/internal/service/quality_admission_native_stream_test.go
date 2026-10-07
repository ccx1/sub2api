package service

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestQualityAdmissionNativeStreamRequiresCompleteOwnModel(t *testing.T) {
	for _, tc := range []struct {
		name, stream, reason string
	}{
		{"complete", "data: {\"type\":\"response.completed\",\"response\":{\"model\":\"gpt-6-astra\",\"status\":\"completed\",\"output\":[{\"content\":[{\"type\":\"output_text\",\"text\":\"21\"}]}]}}\n\n", ""},
		{"different model", "data: {\"type\":\"response.completed\",\"response\":{\"model\":\"other-model\",\"status\":\"completed\"}}\n\n", "native_quality_model_mismatch"},
		{"truncated", "data: {\"type\":\"response.output_text.delta\",\"delta\":\"21\"}\n\n", "native_quality_response_incomplete"},
		{"incomplete", "data: {\"type\":\"response.completed\",\"response\":{\"status\":\"incomplete\"}}\n\n", "native_quality_response_incomplete"},
		{"empty", "data: {\"type\":\"response.completed\",\"response\":{\"model\":\"gpt-6-astra\",\"status\":\"completed\"}}\n\n", "native_quality_empty_output"},
		{"invalid", "data: nope\n\n", "native_quality_invalid_response"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
			err := (&AccountTestService{}).processNativeQualityStream(c, strings.NewReader(tc.stream), "gpt-6-astra")
			if tc.reason != "" {
				require.Error(t, err)
				require.Contains(t, w.Body.String(), tc.reason)
				require.NotContains(t, w.Body.String(), `"success":true`)
				return
			}
			require.NoError(t, err)
			require.Contains(t, w.Body.String(), `"text":"21"`)
			require.Contains(t, w.Body.String(), `"success":true`)
		})
	}
}

func TestQualityAdmissionNativeStreamStopsAtTerminalFrame(t *testing.T) {
	reader, writer := io.Pipe()
	t.Cleanup(func() { _ = reader.Close(); _ = writer.Close() })
	go func() {
		_, _ = io.WriteString(writer, "data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"output\":[{\"content\":[{\"type\":\"output_text\",\"text\":\"21\"}]}]}}\n\n")
	}()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	done := make(chan error, 1)
	go func() { done <- (&AccountTestService{}).processNativeQualityStream(c, reader, "gpt-6-astra") }()
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(3 * time.Second):
		t.Fatal("complete frame must finish without waiting for connection close")
	}
}

func TestQualityAdmissionNativeTransportBypassesPlugin(t *testing.T) {
	manager := &PluginManager{}
	manager.route.Store(&pluginRoute{pluginID: 1, rolloutPercent: 100, unavailable: "plugin must not answer native checks"})
	upstream := &pluginRoutingHTTPUpstream{}
	svc := &AccountTestService{pluginManager: manager, httpUpstream: upstream}
	account := &Account{ID: 10, Platform: PlatformOpenAI, Type: AccountTypeOAuth}
	request, err := http.NewRequestWithContext(WithNativeQualityProbe(context.Background()), http.MethodPost, "https://chatgpt.com/backend-api/codex/responses", nil)
	require.NoError(t, err)
	response, err := svc.doOpenAIAccountTestUpstream(request, "", account, false)
	require.NoError(t, err)
	defer response.Body.Close()
	require.Equal(t, 1, upstream.doCalls)
	_, err = svc.doOpenAIAccountTestUpstream(request.WithContext(context.Background()), "", account, false)
	require.Error(t, err, "ordinary account tests must keep their configured plugin path")
	require.Equal(t, 1, upstream.doCalls)
}
