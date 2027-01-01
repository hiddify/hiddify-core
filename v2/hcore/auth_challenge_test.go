package hcore

import (
	"testing"

	"github.com/hiddify/hiddify-core/v2/hcommon"
	"github.com/sagernet/sing-box/adapter"
	"github.com/stretchr/testify/require"
)

type askingEndpoint struct {
	adapter.VPNAuthResponder
	challenge *adapter.VPNAuthChallenge
	answered  map[string]string
	browser   *adapter.VPNBrowserResult
}

func (e *askingEndpoint) VPNStatus() adapter.VPNStatus {
	return adapter.VPNStatus{AuthChallenge: e.challenge}
}

func (e *askingEndpoint) CompleteAuthChallenge(id string, response adapter.VPNAuthResponse) error {
	if response.Form != nil {
		e.answered = response.Form.Values
	}
	e.browser = response.Browser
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

	require.ErrorIs(t, answerAuth(endpoint, &AnswerAuthChallengeRequest{Id: "6"}), adapter.ErrNoPendingVPNAuthChallenge, "an earlier form")
	require.NoError(t, answerAuth(endpoint, &AnswerAuthChallengeRequest{Id: "7", Values: map[string]string{"c": "123456", "g": "b"}}))
	require.Equal(t, map[string]string{"p": "secret", "c": "123456", "g": "b"}, endpoint.answered)
	require.Nil(t, authChallenge(endpoint))
	require.ErrorIs(t, answerAuth(endpoint, &AnswerAuthChallengeRequest{Id: "7"}), adapter.ErrNoPendingVPNAuthChallenge)

}

func TestAnswerAuthChallengeFailureReachesTheApp(t *testing.T) {
	response, err := (&CoreService{}).AnswerAuthChallenge(t.Context(), &AnswerAuthChallengeRequest{Tag: "vpn", Id: "1"})
	require.NoError(t, err, "gRPC drops the response of an error")
	require.Equal(t, hcommon.ResponseCode_FAILED, response.Code)
}

func TestAuthChallengeInABrowser(t *testing.T) {
	endpoint := &askingEndpoint{challenge: &adapter.VPNAuthChallenge{ID: "8", Browser: &adapter.VPNBrowserRequest{
		URL:     "https://vpn/saml",
		Cookies: &adapter.VPNBrowserCookies{FinalURL: "https://vpn/done", Names: []string{"token"}, EarlyNames: []string{"error"}},
	}}}
	browser := authChallenge(endpoint).Browser
	require.Equal(t, "https://vpn/saml", browser.Url)
	require.Equal(t, "https://vpn/done", browser.FinalUrl)
	require.Equal(t, []string{"token"}, browser.Cookies)
	require.Equal(t, []string{"error"}, browser.EarlyCookies)

	require.Error(t, answerAuth(endpoint, &AnswerAuthChallengeRequest{Id: "8"}), "a form does not answer it")
	require.NoError(t, answerAuth(endpoint, &AnswerAuthChallengeRequest{Id: "8", Browser: &AuthBrowserResult{
		FinalUrl: "https://vpn/done", Cookies: map[string]string{"token": "a=b=="},
	}}))
	require.Equal(t, &adapter.VPNBrowserResult{
		FinalURL: "https://vpn/done", Cookies: []adapter.VPNBrowserCookie{{Name: "token", Value: "a=b=="}},
	}, endpoint.browser)
}
