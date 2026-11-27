//go:build simulation

package service

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// 本测试经真实 HTTP 调用本地 Postman simulation；不替代公网地址与重定向安全回归。
func TestImageResultUploaderPostmanSimulation(t *testing.T) {
	baseURL := os.Getenv("SUB2API_IMAGE_SIMULATION_URL")
	require.NotEmpty(t, baseURL, "start postman simulation and set SUB2API_IMAGE_SIMULATION_URL")
	for _, tc := range []struct {
		path    string
		wantErr string
	}{
		{path: "/result.png"},
		{path: "/non-image", wantErr: "content is not an image"},
		{path: "/unavailable", wantErr: "503"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			storage := &fakeImageStorage{}
			uploader := NewImageResultUploader(storage, "images/", 1024, &http.Client{Timeout: 3 * time.Second})
			body, err := json.Marshal(map[string]any{"data": []map[string]string{{"url": baseURL + tc.path, "revised_prompt": "fixture"}}})
			require.NoError(t, err)
			result, err := uploader.Rewrite(context.Background(), "simulation", body)
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				require.Empty(t, storage.saved)
				return
			}
			require.NoError(t, err)
			require.Len(t, storage.saved, 1)
			require.Equal(t, "image/png", storage.saved[0].contentType)
			require.Contains(t, string(result), "https://cdn.test/images/simulation-0.png")
			require.Contains(t, string(result), `"revised_prompt":"fixture"`)
		})
	}
}
