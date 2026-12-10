package repository

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestHTTPUpstreamPreservesPayloadEncodingOnlyWhenRequested(t *testing.T) {
	body := []byte("data: {\"type\":\"message_stop\"}\r\n\r\n")
	var compressed bytes.Buffer
	writer := gzip.NewWriter(&compressed)
	_, err := writer.Write(body)
	require.NoError(t, err)
	require.NoError(t, writer.Close())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
		_, _ = w.Write(compressed.Bytes())
	}))
	defer server.Close()
	upstream := NewHTTPUpstream(nil)
	for _, preserve := range []bool{false, true} {
		ctx := t.Context()
		if preserve {
			ctx = service.WithHTTPUpstreamPayloadPreserved(ctx)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL, bytes.NewReader([]byte(`{}`)))
		require.NoError(t, err)
		req.Header.Set("Accept-Encoding", "identity")
		req.GetBody = nil
		response, err := upstream.Do(req, "", 701, 1)
		require.NoError(t, err)
		got, err := io.ReadAll(response.Body)
		require.NoError(t, err)
		require.NoError(t, response.Body.Close())
		if preserve {
			require.Equal(t, compressed.Bytes(), got)
			require.Equal(t, "gzip", response.Header.Get("Content-Encoding"))
		} else {
			require.Equal(t, body, got)
			require.Empty(t, response.Header.Get("Content-Encoding"))
		}
	}
}
