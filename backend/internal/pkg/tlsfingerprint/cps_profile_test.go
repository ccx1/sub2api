package tlsfingerprint

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"io"
	"net"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	utls "github.com/refraction-networking/utls"
	"github.com/stretchr/testify/require"
)

type cpsCapturedHello struct {
	ciphers    []uint16
	extensions []uint16
	values     map[uint16][]byte
}

func TestCPSCompatibilityProfilesEmitReferenceClientHello(t *testing.T) {
	for _, transport := range []string{"http", "ws"} {
		t.Run(transport, func(t *testing.T) {
			profile := CPSCompatibilityProfile(transport)
			hello := captureCPSClientHello(t, profile)
			require.Equal(t, profile.CipherSuites, hello.ciphers)
			require.Equal(t, profile.Extensions, hello.extensions)
			require.Equal(t, profile.Curves, cpsReadU16s(cpsTakeVector(t, &hello.values, 10)))
			require.Equal(t, profile.SignatureAlgorithms, cpsReadU16s(cpsTakeVector(t, &hello.values, 13)))
			require.Equal(t, []byte{4, 3, 4, 3, 3}, hello.values[43])
			require.Equal(t, []byte{1, 0}, hello.values[11])
			require.Equal(t, []byte{1, 1}, hello.values[45])
			require.NotContains(t, hello.extensions, uint16(16), "reference HTTP/WS do not advertise ALPN")
			shares := cpsTakeVector(t, &hello.values, 51)
			for _, expected := range []struct {
				group uint16
				size  int
			}{{4588, 1216}, {29, 32}} {
				require.GreaterOrEqual(t, len(shares), 4)
				require.Equal(t, expected.group, binary.BigEndian.Uint16(shares))
				shares = shares[2:]
				value := cpsConsumeVector(t, &shares)
				require.Len(t, value, expected.size)
			}
			require.Empty(t, shares)
		})
	}
}

func TestCPSCompatibilityProfileNegotiatesMLKEMAndVerifiesCertificates(t *testing.T) {
	server := httptest.NewTLSServer(nil)
	defer server.Close()
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	for _, transport := range []string{"http", "ws"} {
		t.Run(transport, func(t *testing.T) {
			clientNet, serverNet := net.Pipe()
			defer clientNet.Close()
			defer serverNet.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			serverTLS := tls.Server(serverNet, &tls.Config{Certificates: server.TLS.Certificates,
				MinVersion: tls.VersionTLS13, CurvePreferences: []tls.CurveID{tls.X25519MLKEM768}})
			done := make(chan error, 1)
			go func() { done <- serverTLS.HandshakeContext(ctx) }()
			clientTLS := utls.UClient(clientNet, &utls.Config{ServerName: "example.com", RootCAs: roots}, utls.HelloCustom)
			require.NoError(t, clientTLS.ApplyPreset(buildClientHelloSpecFromProfile(CPSCompatibilityProfile(transport))))
			require.NoError(t, clientTLS.HandshakeContext(ctx))
			require.NoError(t, <-done)
			require.Equal(t, tls.X25519MLKEM768, serverTLS.ConnectionState().CurveID)
			require.NotEmpty(t, clientTLS.ConnectionState().VerifiedChains)
		})
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, err := NewDialer(CPSCompatibilityProfile("ws"), nil).DialTLSContext(ctx, "tcp", strings.TrimPrefix(server.URL, "https://"))
	var untrusted x509.UnknownAuthorityError
	require.ErrorAs(t, err, &untrusted, "runtime dialer must retain system-root certificate verification")
}

func TestCPSCompatibilityProfileIsFreshAndBoundedToKnownTransports(t *testing.T) {
	first := CPSCompatibilityProfile("ws")
	key := first.CacheKey()
	first.Curves[0] = 0
	require.Equal(t, key, CPSCompatibilityProfile("ws").CacheKey())
	require.Nil(t, CPSCompatibilityProfile("unknown"))
}

func captureCPSClientHello(t *testing.T, profile *Profile) cpsCapturedHello {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer listener.Close()
	done := make(chan []byte, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			done <- nil
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
		header := make([]byte, 5)
		if _, err = io.ReadFull(conn, header); err != nil {
			done <- nil
			return
		}
		if header[0] != 22 {
			done <- nil
			return
		}
		size := int(binary.BigEndian.Uint16(header[3:]))
		if size > 16384 {
			done <- nil
			return
		}
		payload := make([]byte, size)
		if _, err = io.ReadFull(conn, payload); err != nil {
			done <- nil
			return
		}
		_, _ = conn.Write([]byte{21, 3, 3, 0, 2, 2, 40})
		done <- payload
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, err = NewDialer(profile, nil).DialTLSContext(ctx, "tcp", "localhost:"+strings.Split(listener.Addr().String(), ":")[1])
	require.Error(t, err)
	hello := <-done
	require.GreaterOrEqual(t, len(hello), 39)
	require.Equal(t, byte(1), hello[0])
	require.Equal(t, uint16(771), binary.BigEndian.Uint16(hello[4:]))
	hello = hello[38:]
	size := int(hello[0])
	hello = hello[1:]
	require.GreaterOrEqual(t, len(hello), size)
	hello = hello[size:]
	result := cpsCapturedHello{ciphers: cpsReadU16s(cpsConsumeVector(t, &hello)), values: make(map[uint16][]byte)}
	size = int(hello[0])
	hello = hello[1:]
	require.GreaterOrEqual(t, len(hello), size)
	hello = hello[size:]
	extensions := cpsConsumeVector(t, &hello)
	for len(extensions) > 0 {
		require.GreaterOrEqual(t, len(extensions), 2)
		id := binary.BigEndian.Uint16(extensions)
		extensions = extensions[2:]
		require.False(t, slices.Contains(result.extensions, id))
		result.extensions = append(result.extensions, id)
		result.values[id] = cpsConsumeVector(t, &extensions)
	}
	return result
}

func cpsConsumeVector(t *testing.T, value *[]byte) []byte {
	t.Helper()
	require.GreaterOrEqual(t, len(*value), 2)
	size := int(binary.BigEndian.Uint16(*value))
	*value = (*value)[2:]
	require.GreaterOrEqual(t, len(*value), size)
	result := (*value)[:size]
	*value = (*value)[size:]
	return result
}

func cpsTakeVector(t *testing.T, values *map[uint16][]byte, id uint16) []byte {
	t.Helper()
	value, exists := (*values)[id]
	require.True(t, exists)
	return cpsConsumeVector(t, &value)
}

func cpsReadU16s(value []byte) []uint16 {
	result := make([]uint16, 0, len(value)/2)
	for len(value) >= 2 {
		result = append(result, binary.BigEndian.Uint16(value))
		value = value[2:]
	}
	return result
}
