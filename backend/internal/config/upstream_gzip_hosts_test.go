package config

import (
	"github.com/stretchr/testify/require"
	"os"
	"path/filepath"
	"testing"
)

func TestLoadUpstreamGzipRequestHostAllowlist(t *testing.T) {
	for _, tt := range []struct {
		name, yaml, env string
		hosts           []string
	}{
		{name: "disabled by default", hosts: []string{}},
		{name: "yaml", yaml: "gateway:\n  upstream_gzip_request_hosts:\n    - api.example.test\n    - '*.example.test'\n", hosts: []string{"api.example.test", "*.example.test"}},
		{name: "environment", env: "relay.example.test,*.example.test", hosts: []string{"relay.example.test", "*.example.test"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			resetViperWithJWTSecret(t)
			path := filepath.Join(t.TempDir(), "config.yaml")
			require.NoError(t, os.WriteFile(path, []byte(tt.yaml), 0o600))
			t.Setenv("CONFIG_FILE", path)
			t.Setenv("GATEWAY_UPSTREAM_GZIP_REQUEST_HOSTS", tt.env)
			cfg, err := Load()
			require.NoError(t, err)
			require.Equal(t, tt.hosts, cfg.Gateway.UpstreamGzipRequestHosts)
		})
	}
}
