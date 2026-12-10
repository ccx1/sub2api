package tlsfingerprint

import (
	"context"
	"errors"
	"net"
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSelectedProxySocketTimeoutIsMarkedBeforeNegotiation(t *testing.T) {
	for _, scheme := range []string{"http", "https", "socks5"} {
		t.Run(scheme, func(t *testing.T) {
			proxyURL, err := url.Parse(scheme + "://127.0.0.1:9876")
			require.NoError(t, err)
			calls := 0
			dial := proxyTCPDialer(func(ctx context.Context, network, addr string) (net.Conn, error) {
				calls++
				require.Equal(t, "tcp", network)
				require.Equal(t, "127.0.0.1:9876", addr)
				return nil, context.DeadlineExceeded
			})
			if scheme == "socks5" {
				d := NewSOCKS5ProxyDialer(nil, proxyURL)
				d.dialTCP = dial
				_, err = d.DialTLSContext(t.Context(), "tcp", "upstream.example:443")
			} else {
				d := NewHTTPProxyDialer(nil, proxyURL)
				d.dialTCP = dial
				_, err = d.DialTLSContext(t.Context(), "tcp", "upstream.example:443")
			}
			var op *net.OpError
			require.True(t, errors.As(err, &op))
			for op.Op != "proxyconnect" {
				err = op.Err
				require.True(t, errors.As(err, &op), "SOCKS 协商包装必须保留实际代理 socket 的错误链")
			}
			require.Equal(t, "proxyconnect", op.Op)
			require.True(t, op.Timeout())
			require.ErrorIs(t, err, context.DeadlineExceeded)
			require.Equal(t, 1, calls)
		})
	}
}
