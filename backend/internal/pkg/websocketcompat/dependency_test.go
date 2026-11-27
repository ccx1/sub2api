package websocketcompat

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
)

// 使用真正的 CONNECT 隧道，不能用未劫持连接的普通 HTTP handler 代替代理。
func TestGorillaWebSocketConnectProxy(t *testing.T) {
	for _, authenticated := range []bool{false, true} {
		t.Run(fmt.Sprint(authenticated), func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
				if err != nil {
					return
				}
				defer conn.Close()
				kind, body, err := conn.ReadMessage()
				if err == nil {
					_ = conn.WriteMessage(kind, body)
				}
			}))
			defer upstream.Close()
			target := strings.TrimPrefix(upstream.URL, "http://")
			var calls atomic.Int32
			proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Method != http.MethodConnect || r.Host != target ||
					(authenticated && r.Header.Get("Proxy-Authorization") != "Basic dXNlcjpwYXNz") {
					http.Error(w, "unexpected proxy request", http.StatusBadRequest)
					return
				}
				remote, err := net.DialTimeout("tcp", target, time.Second)
				if err != nil {
					http.Error(w, "upstream unavailable", http.StatusBadGateway)
					return
				}
				defer remote.Close()
				client, reader, err := w.(http.Hijacker).Hijack()
				if err != nil {
					return
				}
				defer client.Close()
				_, _ = io.WriteString(client, "HTTP/1.1 200 Connection Established\r\n\r\n")
				go func() { _, _ = io.Copy(remote, reader) }()
				_, _ = io.Copy(client, remote)
			}))
			defer proxy.Close()
			proxyURL, err := url.Parse(proxy.URL)
			require.NoError(t, err)
			if authenticated {
				proxyURL.User = url.UserPassword("user", "pass")
			}
			dialer := websocket.Dialer{Proxy: http.ProxyURL(proxyURL), HandshakeTimeout: 2 * time.Second}
			conn, _, err := dialer.Dial("ws://"+target, nil)
			require.NoError(t, err)
			defer conn.Close()
			require.NoError(t, conn.SetReadDeadline(time.Now().Add(2*time.Second)))
			require.NoError(t, conn.WriteMessage(websocket.TextMessage, []byte("proxy-roundtrip")))
			kind, body, err := conn.ReadMessage()
			require.NoError(t, err)
			require.Equal(t, websocket.TextMessage, kind)
			require.Equal(t, "proxy-roundtrip", string(body))
			require.EqualValues(t, 1, calls.Load())
		})
	}
}

func TestGorillaSOCKSHandshakeHonorsCancellation(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer listener.Close()
	accepted := make(chan net.Conn, 1)
	hello := make(chan struct{})
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		accepted <- conn
		var greeting [3]byte
		if _, err := io.ReadFull(conn, greeting[:]); err == nil {
			close(hello)
		}
	}()
	proxyURL := &url.URL{Scheme: "socks5", Host: listener.Addr().String()}
	dialer := websocket.Dialer{Proxy: http.ProxyURL(proxyURL)}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		conn, _, err := dialer.DialContext(ctx, "ws://127.0.0.1:1/socket", nil)
		if conn != nil {
			_ = conn.Close()
		}
		result <- err
	}()
	select {
	case conn := <-accepted:
		defer conn.Close()
	case <-time.After(2 * time.Second):
		t.Fatal("SOCKS proxy did not receive the actual dial")
	}
	select {
	case <-hello:
	case <-time.After(2 * time.Second):
		t.Fatal("SOCKS handshake was not sent")
	}
	cancel()
	select {
	case err := <-result:
		require.Error(t, err)
		require.ErrorIs(t, ctx.Err(), context.Canceled)
	case <-time.After(time.Second):
		t.Fatal("cancelled SOCKS handshake stayed blocked without a deadline")
	}
}
