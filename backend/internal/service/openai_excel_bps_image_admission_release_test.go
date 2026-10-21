//go:build unit

package service

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestExcelBPSImageAdmissionForwardReleasesAfterEveryExit(t *testing.T) {
	for _, variant := range []string{"success", "validation", "upstream_error", "client_cancel"} {
		t.Run(variant, func(t *testing.T) {
			wire := "event: response.completed\ndata: " + `{"type":"response.completed","response":{"id":"r","model":"gpt-6-astra","output":[],"usage":{"input_tokens":1,"output_tokens":1}}}` + "\n\n"
			upstream := &httpUpstreamRecorder{resp: &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(wire))}}
			svc := openAIClientToolsTestService(upstream)
			svc.settingService = NewSettingService(&excelBPSImageAdmissionSettingsRepo{values: map[string]string{SettingKeyExcelBPSImageRelayEnabled: "true", SettingKeyExcelBPSImageMaxRequests: "1"}}, svc.cfg)
			body := []byte(`{"model":"gpt-6-astra","input":"hello"}`)
			c := excelBPSImageAdmissionTestContext(true)
			ctx := context.Background()
			switch variant {
			case "validation":
				body = []byte(`{"model":"gpt-6-astra","input":[{"role":"user","content":[{"type":"encrypted_content","encrypted_content":"fixture"}]}]}`)
			case "upstream_error":
				upstream.resp.StatusCode = http.StatusBadRequest
				upstream.resp.Body = io.NopCloser(strings.NewReader(`{"error":{"message":"denied"}}`))
			case "client_cancel":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
				c.Request = c.Request.WithContext(ctx)
			}
			_, err := svc.Forward(ctx, c, excelAccount(), body)
			if variant == "success" {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
			}
			require.Zero(t, svc.excelBPSImageAdmission.requests)
			require.Zero(t, svc.excelBPSImageAdmission.bytes)
			release, ok := svc.excelBPSImageAdmission.acquire(0, 1, 8<<20)
			require.True(t, ok, "a finished or rejected forward must release capacity")
			release()
		})
	}
}
