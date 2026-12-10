package adminaccess

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestPaymentRatesRequireExplicitWritePermission(t *testing.T) {
	for _, scope := range []string{"uid-rates", "chain-rates"} {
		path := "/api/v1/admin/payment/" + scope
		read := Policy{GlobalPermissions: []string{"payment.read"}}
		write := Policy{GlobalPermissions: []string{"payment.rates.write"}}
		require.True(t, RouteAllowed(read, "GET", path))
		require.False(t, RouteAllowed(read, "PUT", path))
		require.False(t, RouteAllowed(read, "POST", path+"/sync"))
		require.False(t, RouteAllowed(Policy{}, "GET", path))
		require.True(t, RouteAllowed(write, "PUT", path))
		require.True(t, RouteAllowed(write, "POST", path+"/sync"))
	}
}
