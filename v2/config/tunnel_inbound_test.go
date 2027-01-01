package config

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/experimental/libbox"
	"github.com/sagernet/sing-box/option"
	sjson "github.com/sagernet/sing/common/json"
	M "github.com/sagernet/sing/common/metadata"
	"github.com/stretchr/testify/require"
)

// tunnelInboundTest runs the server of a tunnel and a client whose config the core built from a profile with it,
// and asks the web page of address through the tunnel, from the server's side. change is made to the client first.
func tunnelInboundTest(t *testing.T, amnezia string, change func(client *option.Options, web int)) (fetch func(address string) error) {
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") }))
	t.Cleanup(web.Close)
	port := web.Listener.Addr().(*net.TCPAddr).Port
	free, err := net.ListenPacket("udp", "127.0.0.1:0")
	require.NoError(t, err)
	listen := free.LocalAddr().(*net.UDPAddr).Port
	free.Close()
	serverPrivate, serverPublic := hopTestKey()
	clientPrivate, clientPublic := hopTestKey()
	kind := C.TypeWireGuard
	if amnezia != "" {
		kind = C.TypeAwg
	}
	server, err := sjson.UnmarshalExtendedContext[option.Options](libbox.BaseContext(nil), []byte(fmt.Sprintf(`{"log":{"disabled":true},
		"endpoints":[{"type":"%s","tag":"server","address":["172.16.9.1/32"],"private_key":"%s","listen_port":%d%s,"peers":[{"public_key":"%s","allowed_ips":["0.0.0.0/0"]}]}],
		"outbounds":[{"type":"direct","tag":"direct"}]}`, kind, serverPrivate, listen, amnezia, clientPublic)))
	require.NoError(t, err)
	server.Endpoints[0].Tag = "server"
	b := hopTestStart(t, &server)

	opt := DefaultHiddifyOptions()
	opt.BypassLAN = true
	client, err := BuildConfig(libbox.BaseContext(nil), opt, &ReadOptions{Content: fmt.Sprintf(`{"endpoints":[{"type":"%s","tag":"p","address":["172.16.9.2/32"],
		"private_key":"%s"%s,"peers":[{"address":"127.0.0.1","port":%d,"public_key":"%s","allowed_ips":["0.0.0.0/0"]%s}]}]}`,
		kind, clientPrivate, amnezia, listen, serverPublic, `,"persistent_keepalive_interval":1`)})
	require.NoError(t, err)
	client.Inbounds, client.Experimental = nil, nil
	client.Log = &option.LogOptions{Disabled: true}
	if change != nil {
		change(client, port)
	}
	c := hopTestStart(t, client)

	serverEnd, _ := b.Outbound().Outbound("server")
	clientEnd, _ := c.Outbound().Outbound("p")
	// the user's own connections go out as before; the first one also makes the handshake
	require.Eventually(t, func() bool {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		conn, err := clientEnd.DialContext(ctx, "tcp", M.ParseSocksaddrHostPort("172.16.9.1", uint16(port)))
		if err != nil {
			return false
		}
		defer conn.Close()
		return httpOver(conn) == nil
	}, 30*time.Second, 100*time.Millisecond, "the tunnel does not work")
	return func(address string) error {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		conn, err := serverEnd.DialContext(ctx, "tcp", M.ParseSocksaddr(strings.ReplaceAll(address, "WEB", fmt.Sprint(port))))
		if err != nil {
			return err
		}
		defer conn.Close()
		return httpOver(conn)
	}
}

func httpOver(conn net.Conn) error {
	conn.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.WriteString(conn, "GET / HTTP/1.0\r\n\r\n"); err != nil {
		return err
	}
	content, err := io.ReadAll(conn)
	if !strings.HasSuffix(string(content), "ok") {
		return fmt.Errorf("no answer: %q, %v", content, err)
	}
	return nil
}

// The server of a WireGuard profile read the page of a service that listens on this device alone: its connection
// to the device's address in the tunnel goes to 127.0.0.1, which "bypass LAN" sent on.
func TestTheServerOfATunnelReachesNothing(t *testing.T) {
	for name, amnezia := range map[string]string{"wireguard": "", "awg": `,"awg":{"jc":3,"jmin":10,"jmax":50,"s1":20,"s2":30,"h1":"5","h2":"6","h3":"7","h4":"8"}`} {
		t.Run(name, func(t *testing.T) {
			fetch := tunnelInboundTest(t, amnezia, nil)
			for _, address := range []string{"172.16.9.2:WEB", "127.0.0.1:WEB"} {
				require.Error(t, fetch(address), address)
			}
		})
	}
	t.Run("without the rule", func(t *testing.T) { // so that the others show something
		fetch := tunnelInboundTest(t, "", func(client *option.Options, _ int) { client.Route.Rules = client.Route.Rules[1:] })
		require.NoError(t, fetch("172.16.9.2:WEB"))
	})
}

// A Tailscale that offers itself as an exit node or for a network keeps that, and only that. The rules of one are
// put on a WireGuard here, as a tailnet needs its servers.
func TestWhatATailscaleAdvertisesStaysOpen(t *testing.T) {
	with := func(options *option.TailscaleEndpointOptions) func(client *option.Options, web int) {
		return func(client *option.Options, web int) {
			direct := option.RawDefaultRule{Inbound: []string{"p"}}
			client.Route.Rules = append(tunnelInboundRules([]option.Endpoint{{Type: C.TypeTailscale, Tag: "p", Options: options}}), option.Rule{
				Type: C.RuleTypeDefault, DefaultOptions: option.DefaultRule{RawDefaultRule: direct, RuleAction: option.RuleAction{
					Action: C.RuleActionTypeRoute, RouteOptions: option.RouteActionOptions{
						Outbound:                     option.OutboundReference{Tag: OutboundDirectTag},
						RawRouteOptionsActionOptions: option.RawRouteOptionsActionOptions{OverrideAddress: "127.0.0.1", OverridePort: uint16(web)},
					},
				}},
			})
		}
	}
	for name, test := range map[string]struct {
		options      option.TailscaleEndpointOptions
		open, closed []string
	}{
		"none":      {closed: []string{"172.16.9.2:80", "192.168.7.1:80", "203.0.113.1:80"}},
		"exit node": {options: option.TailscaleEndpointOptions{AdvertiseExitNode: true}, open: []string{"203.0.113.1:80"}, closed: []string{"172.16.9.2:80", "192.168.7.1:80"}},
		"network": {options: option.TailscaleEndpointOptions{AdvertiseRoutes: []netip.Prefix{netip.MustParsePrefix("192.168.7.0/24")}},
			open: []string{"192.168.7.1:80"}, closed: []string{"172.16.9.2:80", "192.168.8.1:80", "127.0.0.1:80"}},
	} {
		t.Run(name, func(t *testing.T) {
			fetch := tunnelInboundTest(t, "", with(&test.options))
			for _, address := range test.open {
				require.NoError(t, fetch(address), address)
			}
			for _, address := range test.closed {
				require.Error(t, fetch(address), address)
			}
		})
	}
}

// The rules name every tunnel of the config, the hop's too, and go before all others.
func TestTunnelInboundRulesComeFirst(t *testing.T) {
	built := buildChainConfig(t, `{"chain-status":"extra_security","extra-security":{"mode":"warp"}}`)
	require.Len(t, built.Endpoints, 1)
	first := built.Route.Rules[0].DefaultOptions
	require.Equal(t, C.RuleActionTypeReject, first.Action)
	require.Equal(t, []string{built.Endpoints[0].Tag}, []string(first.Inbound))
	require.Empty(t, tunnelInboundRules(nil))
}
