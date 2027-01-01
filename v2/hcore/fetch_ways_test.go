package hcore

import (
	"context"
	"net"
	"testing"

	"github.com/stretchr/testify/require"
)

// A failed download of an encrypted subscription link named its server in the error the app shows and
// logs. The kind of failure stays, for the app to say what to do.
func TestFailedDownloadOfAnEncryptedLinkHidesItsServer(t *testing.T) {
	closed, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	address := closed.Addr().String()
	closed.Close()
	useFetchDNS(t) // the device's DNS alone
	for _, tc := range []struct {
		name, server string
		want         FetchUrlError
	}{
		{"refused", address, FetchUrlError_FETCH_URL_ERROR_REFUSED},
		{"dns", "panel.no-such-host.invalid", FetchUrlError_FETCH_URL_ERROR_DNS},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fetch := func(encrypted bool) *FetchUrlResponse {
				request, err := newFetchURLRequest(context.Background(), "https://"+tc.server+"/sub", "", nil)
				require.NoError(t, err)
				// with a proxy that is not there either, so more than one way's error is told
				response, err := runFetchWays(context.Background(), request, encrypted, "", connectionRoute{proxy: "socks5://" + address}, true, fetchURLWith)
				require.NoError(t, err)
				require.Equal(t, tc.want, response.Error)
				return response
			}
			hidden := fetch(true)
			require.NotContains(t, hidden.ErrorDetail, tc.server)
			require.Contains(t, hidden.ErrorDetail, encryptedLinkDetail)
			require.Contains(t, fetch(false).ErrorDetail, tc.server, "any other link's error tells all")
		})
	}
}
