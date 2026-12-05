package hcore

import (
	"context"
	"testing"

	hcommon "github.com/hiddify/hiddify-core/v2/hcommon"
	"github.com/stretchr/testify/require"
)

// A profile that can not be read comes back over gRPC as a FAILED response with its reason, not as
// an error of the call, which drops the response: the app showed it as an unexpected error.
func TestParseOverGrpcTellsAnInvalidProfileInTheResponse(t *testing.T) {
	response, err := (&CoreService{}).Parse(context.Background(), &ParseRequest{Content: "<html><body>login</body></html>"})
	require.NoError(t, err)
	require.Equal(t, hcommon.ResponseCode_FAILED, response.ResponseCode)
	require.Contains(t, response.Message, "web page")
}
