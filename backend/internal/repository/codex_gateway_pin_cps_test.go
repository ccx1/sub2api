package repository

import (
	"bytes"
	"net/http"
	"testing"

	"github.com/klauspost/compress/zstd"
	"github.com/stretchr/testify/require"
)

func TestCodexGatewayPinRecognizesCPSZstdBody(t *testing.T) {
	encoder, err := zstd.NewWriter(nil)
	require.NoError(t, err)
	defer encoder.Close()
	for _, model := range []string{"gpt-6-astra", "gpt-5.5"} {
		body := []byte(`{"model":"` + model + `","stream":true,"unknown":1}`)
		r, err := http.NewRequest("POST", "https://chatgpt.com/backend-api/codex/responses", bytes.NewReader(encoder.EncodeAll(body, nil)))
		require.NoError(t, err)
		r.Header.Set("Content-Encoding", "zstd")
		require.Equal(t, model == "gpt-6-astra", codexGatewayPinAstra(r))
	}
	r, err := http.NewRequest("POST", "https://chatgpt.com/backend-api/codex/responses", bytes.NewReader([]byte("bad compression")))
	require.NoError(t, err)
	r.Header.Set("Content-Encoding", "zstd")
	require.False(t, codexGatewayPinAstra(r))
}
