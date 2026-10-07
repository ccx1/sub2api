package repository

import (
	"context"
	"net/http"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestQualityAdmissionNativeTransportNeverBorrows(t *testing.T) {
	for _, target := range []int64{299, 300} {
		for _, wrapper := range []string{"dynamic", "legacy"} {
			t.Run(wrapper, func(t *testing.T) {
				r := pinRequest(t).WithContext(service.WithNativeQualityProbe(context.Background()))
				r.Header.Set("Cookie", "own_cookie=keep; __oailb=own-route")
				profile := &tlsfingerprint.Profile{Name: "native-fixture"}
				calls := 0
				delegate := gatewayPinDelegate{call: func(request *http.Request, proxy string, id int64, count int, f *tlsfingerprint.Profile) (*http.Response, error) {
					calls++
					require.Equal(t, "own_cookie=keep; __oailb=own-route", request.Header.Get("Cookie"))
					require.Equal(t, "http://own-proxy:8080", proxy)
					require.Equal(t, target, id)
					require.Same(t, profile, f)
					return pinResponse(""), nil
				}}
				var upstream service.HTTPUpstream = &codexGatewayPinUpstream{delegate: delegate, config: pinConfig()}
				if wrapper == "dynamic" {
					upstream = &astraRoutingUpstream{delegate: delegate, cfg: &config.Config{}}
				}
				resp, err := upstream.DoWithTLS(r, "http://own-proxy:8080", target, 2, profile)
				require.NoError(t, err)
				_ = resp.Body.Close()
				require.Equal(t, 1, calls)
			})
		}
	}
}
