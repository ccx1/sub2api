package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestVM2APIClientRejectsRedirectAndRedactsErrors(t *testing.T) {
	reached := false
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { reached = true }))
	defer target.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/panel/secret" {
			w.WriteHeader(500)
			w.Write([]byte("source-access master-test"))
			return
		}
		http.Redirect(w, r, target.URL, 302)
	}))
	defer server.Close()
	c, err := newVM2APIClient(&VM2APIConnection{BaseURL: server.URL, ManagementKeyCiphertext: "cipher:master-test"}, vm2apiTestEncryptor{})
	require.NoError(t, err)
	require.Error(t, c.call(context.Background(), http.MethodGet, "/users", nil, nil))
	require.False(t, reached)
	err = c.call(context.Background(), http.MethodGet, "/secret", nil, nil)
	require.Error(t, err)
	require.NotContains(t, err.Error(), "source-access")
	require.NotContains(t, err.Error(), "master-test")
}
