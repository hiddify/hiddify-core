package hcore

import (
	"context"
	"maps"

	"github.com/hiddify/hiddify-core/v2/hcommon"
	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/common/monitoring"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/hiddify/redact"
	E "github.com/sagernet/sing/common/exceptions"
)

// authChallenge is what the VPN server of a proxy waits for from the user, for the app: nil when
// nothing.
func authChallenge(proxy adapter.Outbound) *AuthChallenge {
	pending := adapter.PendingAuthChallenge(proxy)
	if pending == nil || pending.Form == nil && pending.Browser == nil {
		return nil
	}
	text := pending.Message
	if text == "" {
		text = pending.Banner
	}
	challenge := &AuthChallenge{Id: pending.ID, Message: redact.String(text), Error: redact.String(pending.Error)}
	if pending.Browser != nil {
		challenge.Browser = authBrowser(pending.Browser)
		return challenge
	}
	for _, field := range pending.Form.Fields {
		if knownPassword(field) {
			continue
		}
		message := &AuthField{
			Key: field.SubmissionKey, Name: field.Name, Label: redact.String(field.Label), Kind: field.Kind, Value: field.Value,
		}
		for _, choice := range field.Options {
			message.Options = append(message.Options, &AuthChoice{Value: choice.Value, Label: choice.Label})
		}
		challenge.Fields = append(challenge.Fields, message)
	}
	return challenge
}

// authBrowser is the page the user signs in on, and what of it answers the server.
func authBrowser(request *adapter.VPNBrowserRequest) *AuthBrowser {
	browser := &AuthBrowser{Url: request.URL}
	switch {
	case request.Callback != nil:
		browser.CallbackPrefixes = request.Callback.Prefixes
	case request.Cookies != nil:
		browser.FinalUrl = request.Cookies.FinalURL
		browser.Cookies = request.Cookies.Names
		browser.EarlyCookies = request.Cookies.EarlyNames
	case request.Headers != nil:
		browser.Headers = request.Headers.Required
		browser.AlternativeHeaders = request.Headers.Alternatives
	}
	return browser
}

func browserResult(result *AuthBrowserResult) *adapter.VPNBrowserResult {
	answer := &adapter.VPNBrowserResult{FinalURL: result.FinalUrl}
	for name, value := range result.Cookies {
		answer.Cookies = append(answer.Cookies, adapter.VPNBrowserCookie{Name: name, Value: value})
	}
	for name, value := range result.Headers {
		answer.Headers = append(answer.Headers, adapter.VPNBrowserHeader{Name: name, Values: []string{value}})
	}
	return answer
}

// knownPassword is a password the client filled in from the config: it is neither sent to the app
// nor asked for again, and answerForm puts it back.
func knownPassword(field adapter.VPNAuthFormField) bool {
	return field.Kind == C.VPNFieldKindPassword && field.Value != ""
}

// answerForm is the whole answer to form: the user's values, and the password they were not asked for.
func answerForm(form *adapter.VPNAuthForm, values map[string]string) map[string]string {
	answer := maps.Clone(values)
	if answer == nil {
		answer = make(map[string]string)
	}
	for _, field := range form.Fields {
		if _, given := answer[field.SubmissionKey]; !given && knownPassword(field) {
			answer[field.SubmissionKey] = field.Value
		}
	}
	return answer
}

// AnswerAuthChallenge gives the user's answer to the login that waits for it. A failure is a response
// with code FAILED, not a gRPC error. The values are never logged.
func (s *CoreService) AnswerAuthChallenge(ctx context.Context, in *AnswerAuthChallengeRequest) (*hcommon.Response, error) {
	if err := static.answerAuthChallenge(in); err != nil {
		Log(LogLevel_WARNING, LogType_CORE, "answer to the server of ", in.Tag, ": ", err)
		return &hcommon.Response{Code: hcommon.ResponseCode_FAILED, Message: err.Error()}, nil
	}
	return &hcommon.Response{Code: hcommon.ResponseCode_OK}, nil
}

func (h *HiddifyInstance) answerAuthChallenge(in *AnswerAuthChallengeRequest) error {
	box, ctx := h.running()
	if box == nil {
		return E.New("service not started")
	}
	proxy, loaded := box.Outbound().Outbound(in.Tag) // an outbound, or an endpoint
	if !loaded {
		return E.New("proxy not found: ", in.Tag)
	}
	if err := answerAuth(proxy, in); err != nil {
		return err
	}
	// a client on demand connects only while something uses it: the test does, and gives its ping
	if monitor := monitoring.Get(ctx); monitor != nil {
		monitor.TestNow(in.Tag)
	}
	return nil
}

func answerAuth(proxy adapter.Outbound, in *AnswerAuthChallengeRequest) error {
	endpoint, release := adapter.HoldAuthEndpoint(proxy)
	defer release()
	if endpoint == nil {
		return adapter.ErrNoPendingVPNAuthChallenge
	}
	pending := endpoint.VPNStatus().AuthChallenge
	if pending == nil || pending.ID != in.Id {
		return adapter.ErrNoPendingVPNAuthChallenge
	}
	var response adapter.VPNAuthResponse
	switch {
	case pending.Browser != nil && in.Browser != nil:
		response.Browser = browserResult(in.Browser)
	case pending.Form != nil && in.Browser == nil:
		response.Form = &adapter.VPNAuthFormResponse{Values: answerForm(pending.Form, in.Values)}
	default:
		return adapter.ErrNoPendingVPNAuthChallenge
	}
	return endpoint.CompleteAuthChallenge(in.Id, response)
}
