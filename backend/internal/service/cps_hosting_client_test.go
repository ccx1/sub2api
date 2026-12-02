package service

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCPSHostingClientRejectsInvalidEnvelopesAndBodies(t *testing.T) {
	for _, body := range []string{
		`{"code":200}`, `{"code":200,"data":null}`, `{"code":200,"data":{}}`,
		`{"code":200,"data":{"items":[],"page":{"total":-1}}}`,
		`{"code":200,"data":{"page":{"total":0}}}`, `{"code":40101,"data":{}}`,
		strings.Repeat("x", (4<<20)+1),
	} {
		t.Run(fmt.Sprintf("length_%d_%s", len(body), body[:min(len(body), 15)]), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
				require.Equal(t, "master-cps-test", request.Header.Get("x-api-key"))
				_, _ = w.Write([]byte(body))
			}))
			defer server.Close()
			service := NewVM2APIService(nil, vm2apiTestEncryptor{})
			err := service.TestCPSHostingConnection(context.Background(), &VM2APIConnection{
				Provider: ExternalHostingProviderCPS, BaseURL: server.URL, ManagementKeyCiphertext: "cipher:master-cps-test"})
			require.Error(t, err)
		})
	}
}

func TestCPSHostingConnectionRequiresAllManagementCapabilities(t *testing.T) {
	for _, missing := range []string{"/api/admin/account-groups", "/api/admin/client-keys"} {
		t.Run(missing, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == missing {
					w.WriteHeader(http.StatusNotFound)
					return
				}
				cpsHostingTestReply(w, map[string]any{"items": []any{}, "page": map[string]any{"total": 0}, "total": 0})
			}))
			defer server.Close()
			service := NewVM2APIService(nil, vm2apiTestEncryptor{})
			err := service.TestCPSHostingConnection(context.Background(), &VM2APIConnection{
				Provider: ExternalHostingProviderCPS, BaseURL: server.URL, ManagementKeyCiphertext: "cipher:master-cps-test"})
			require.Error(t, err)
		})
	}
}

func TestCPSHostingClientNeverRedirectsManagementSecret(t *testing.T) {
	var destinationCalls atomic.Int32
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		destinationCalls.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer destination.Close()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		http.Redirect(w, request, destination.URL+"/api/admin/accounts", http.StatusTemporaryRedirect)
	}))
	defer source.Close()
	service := NewVM2APIService(nil, vm2apiTestEncryptor{})
	connection := &VM2APIConnection{Provider: ExternalHostingProviderCPS, BaseURL: source.URL, ManagementKeyCiphertext: "cipher:master-cps-test"}
	require.Error(t, service.TestCPSHostingConnection(context.Background(), connection))
	require.Zero(t, destinationCalls.Load())
	client, err := service.cpsHostingClient(connection)
	require.NoError(t, err)
	for _, path := range []string{destination.URL + "/api/admin/accounts", "//other.invalid/api/admin/accounts", "/api/panel/vms", "/api/admin/../secret"} {
		require.Error(t, client.call(context.Background(), http.MethodGet, path, nil, nil))
	}
	require.Zero(t, destinationCalls.Load())
}

func TestCPSHostingClientSanitizesRemoteAuthorizationFailures(t *testing.T) {
	service, repo, remote := newCPSHostingFixture(t)
	remote.status = http.StatusUnauthorized
	err := service.TestCPSHostingConnection(context.Background(), repo.connection)
	require.Error(t, err)
	require.NotContains(t, err.Error(), "secret-management-key-and-token")
	diagnostic := vm2apiDescribeError(err)
	require.Equal(t, http.StatusUnauthorized, diagnostic.HTTPStatus)
	require.Equal(t, "unauthorized", diagnostic.Code)
	require.NotContains(t, diagnostic.Message, "secret-management-key-and-token")
}

func TestCPSHostingClientRejectsMalformedConnectionWithoutNetwork(t *testing.T) {
	service := NewVM2APIService(nil, vm2apiTestEncryptor{})
	for _, raw := range []string{"https://user:password@host.invalid", "https://host.invalid/?key=secret", "file:///secret", "ftp://host.invalid"} {
		_, err := service.cpsHostingClient(&VM2APIConnection{Provider: ExternalHostingProviderCPS, BaseURL: raw,
			ManagementKeyCiphertext: "cipher:master-cps-test"})
		require.Error(t, err)
		require.NotContains(t, err.Error(), raw)
	}
}
