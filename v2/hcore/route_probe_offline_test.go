package hcore

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/hiddify/hiddify-core/v2/config"
	"github.com/sagernet/sing-box/common/srs"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
	"github.com/stretchr/testify/require"
)

// hiddify-app #3091: a route is tested before connecting, on the config a start would build
func TestRouteOffline(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "data"), 0o755))
	require.NoError(t, Setup(&SetupRequest{BasePath: dir, WorkingDir: dir, TempDir: dir, Mode: SetupMode_OLD}, nil))
	_, err := ChangeHiddifySettings(&ChangeHiddifySettingsRequest{}, false)
	require.NoError(t, err)
	before := *static.HiddifyOptions.Load()

	var content bytes.Buffer
	require.NoError(t, srs.Write(&content, option.PlainRuleSet{Rules: []option.HeadlessRule{{
		Type:           C.RuleTypeDefault,
		DefaultOptions: option.DefaultHeadlessRule{DomainSuffix: []string{"listed.example"}},
	}}}, C.RuleSetVersion1))
	var served atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/listed.srs" {
			w.Write([]byte("<html>filtered</html>"))
			return
		}
		served.Add(1)
		w.Write(content.Bytes())
	}))
	defer server.Close()

	path := filepath.Join(dir, "profile.json")
	// a proxy that must not be dialed, and one that would search for its endpoint
	require.NoError(t, os.WriteFile(path, []byte(profile(socks("proxy-a", 1080), socks("proxy-b", 1081))), 0o600))
	settings := fmt.Sprintf(`{"enable-tun":true,"mixed-port":%d,"block-quic":true,"resolve-destination":true,"route-rule":{"rules":[
		{"list_order":0,"enabled":true,"name":"site","outbound":"direct","domain_suffixes":["direct.example"]},
		{"list_order":1,"enabled":true,"name":"ip","outbound":"block","ip_cidrs":["203.0.113.0/24"]},
		{"list_order":2,"enabled":true,"name":"app","outbound":"direct","process_names":["chrome.exe"]},
		{"list_order":3,"enabled":true,"name":"list","outbound":"direct","rule_set":[%q]},
		{"list_order":4,"enabled":true,"name":"gone","outbound":"direct","rule_set":[%q]}
	]}}`, freeTCPPort(t), server.URL+"/listed.srs", server.URL+"/gone.srs")
	test := func(req *RouteTestRequest) *RouteTestResponse {
		req.ConfigPath, req.HiddifySettingsJson = path, settings
		response := static.TestRoute(t.Context(), req)
		t.Log(response)
		require.True(t, response.Offline)
		require.Len(t, response.MissingRuleSets, 1, "the one that answers with a page")
		return response
	}

	response := test(&RouteTestRequest{Target: "example.com"})
	require.Empty(t, response.Error)
	require.Equal(t, config.InboundTUNTag, response.Inbound)
	require.Equal(t, config.OutboundSelectTag, response.Outbound)
	require.Equal(t, config.OutboundSelectTag, response.Chain[0])
	require.Greater(t, len(response.Chain), 1, "what the selector selects")
	require.Empty(t, response.DnsServers)

	require.Equal(t, config.OutboundDirectTag, test(&RouteTestRequest{Target: "www.direct.example"}).Outbound)
	require.Equal(t, config.OutboundDirectTag, test(&RouteTestRequest{Target: "example.com", Process: "chrome.exe"}).Outbound)
	require.Equal(t, config.OutboundDirectTag, test(&RouteTestRequest{Target: "www.listed.example"}).Outbound)
	require.Equal(t, int32(1), served.Load(), "downloaded once, then kept")
	require.NotEmpty(t, test(&RouteTestRequest{Target: "example.com", Address: "203.0.113.7"}).Error, "blocked by the IP rule")
	require.NotEmpty(t, test(&RouteTestRequest{Target: "example.com", Network: "udp"}).Error, "Block QUIC")

	require.Equal(t, CoreStates_STOPPED, currentCoreState())
	require.Equal(t, before.EnableTun, static.HiddifyOptions.Load().EnableTun, "the test's settings are not kept")

	// it leaves the core as it was: a start follows, and the test then runs on it
	_, err = ChangeHiddifySettings(&ChangeHiddifySettingsRequest{HiddifySettingsJson: hotReloadSettings(t, freeTCPPort(t), "warn")}, false)
	require.NoError(t, err)
	t.Cleanup(func() { Stop() })
	_, err = StartService(static.BaseContext, &StartRequest{ConfigPath: path})
	require.NoError(t, err)
	response = static.TestRoute(t.Context(), &RouteTestRequest{Target: "example.com", ConfigPath: path})
	require.False(t, response.Offline)
	require.Empty(t, response.Error)
}

func TestRouteOfflineErrors(t *testing.T) {
	require.Equal(t, "service not started", (&HiddifyInstance{}).TestRoute(t.Context(), &RouteTestRequest{Target: "example.com"}).Error)
	static.lock.Lock()
	defer static.lock.Unlock()
	response := (&HiddifyInstance{}).TestRoute(t.Context(), &RouteTestRequest{Target: "example.com", ConfigPath: "nothing"})
	require.Equal(t, errCoreBusy.Error(), response.Error)
}
