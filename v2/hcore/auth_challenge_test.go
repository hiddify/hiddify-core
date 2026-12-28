package hcore

import (
	"testing"

	"github.com/hiddify/hiddify-core/v2/hcommon"
	"github.com/sagernet/sing-box/adapter"
	"github.com/stretchr/testify/require"
)

type askingEndpoint struct {
	adapter.VPNAuthEndpoint
	challenge *adapter.VPNAuthChallenge
	answered  map[string]string
}

func (e *askingEndpoint) VPNStatus() adapter.VPNStatus {
	return adapter.VPNStatus{AuthChallenge: e.challenge}
}

func (e *askingEndpoint) CompleteAuthChallenge(id string, response adapter.VPNAuthResponse) error {
	e.answered = response.Form.Values
	e.challenge = nil
	return nil
}

func TestAuthChallengeReachesTheAppAndItsAnswerTheServer(t *testing.T) {
	endpoint := &askingEndpoint{challenge: &adapter.VPNAuthChallenge{
		ID: "7", Message: "Enter the code", Error: "Wrong code",
		Form: &adapter.VPNAuthForm{Fields: []adapter.VPNAuthFormField{
			{SubmissionKey: "p", Name: "password", Kind: "password", Value: "secret"},
			{SubmissionKey: "c", Name: "secondary_password", Label: "Code:", Kind: "password"},
			{SubmissionKey: "g", Name: "group", Kind: "select", Value: "a", Options: []adapter.VPNAuthFormChoice{{Value: "a", Label: "A"}, {Value: "b"}}},
		}},
	}}
	challenge := authChallenge(endpoint)
	require.Equal(t, "7", challenge.Id)
	require.Equal(t, "Enter the code", challenge.Message)
	require.Equal(t, "Wrong code", challenge.Error)
	require.Len(t, challenge.Fields, 2)
	require.NotContains(t, challenge.String(), "secret", "the password stays in the core")
	require.Len(t, challenge.Fields[1].Options, 2)

	require.ErrorIs(t, answerAuth(endpoint, "6", nil), adapter.ErrNoPendingVPNAuthChallenge, "an earlier form")
	require.NoError(t, answerAuth(endpoint, "7", map[string]string{"c": "123456", "g": "b"}))
	require.Equal(t, map[string]string{"p": "secret", "c": "123456", "g": "b"}, endpoint.answered)
	require.Nil(t, authChallenge(endpoint))
	require.ErrorIs(t, answerAuth(endpoint, "7", nil), adapter.ErrNoPendingVPNAuthChallenge)

	browser := &askingEndpoint{challenge: &adapter.VPNAuthChallenge{ID: "8", Browser: &adapter.VPNBrowserRequest{URL: "https://sso"}}}
	require.Nil(t, authChallenge(browser), "no form answers a browser")
}

func TestAnswerAuthChallengeFailureReachesTheApp(t *testing.T) {
	response, err := (&CoreService{}).AnswerAuthChallenge(t.Context(), &AnswerAuthChallengeRequest{Tag: "vpn", Id: "1"})
	require.NoError(t, err, "gRPC drops the response of an error")
	require.Equal(t, hcommon.ResponseCode_FAILED, response.Code)
}
