package hcore

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"testing"
	"time"

	box "github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/experimental/libbox"
	"github.com/sagernet/sing-box/option"
	sjson "github.com/sagernet/sing/common/json"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
	socks5 "github.com/sagernet/sing/protocol/socks"
	"github.com/sagernet/sing/service"
	"github.com/stretchr/testify/require"

	"github.com/hiddify/hiddify-core/v2/panel"
)

// People's UDP through every server with what counts and guards it in between. The guard hid how much room the protocol
// needs before a packet, and the first answer to somebody on Shadowsocks or VLESS ended the whole core.
func TestPeopleGetUDPAnswers(t *testing.T) {
	echo, err := net.ListenPacket("udp4", "127.0.0.1:0")
	require.NoError(t, err)
	defer echo.Close()
	go func() {
		p := make([]byte, 65535)
		for {
			n, from, err := echo.ReadFrom(p)
			if err != nil {
				return
			}
			_, _ = echo.WriteTo(p[:n], from)
		}
	}()
	port := func(network string) int {
		if network == "udp" {
			conn, err := net.ListenPacket("udp4", "127.0.0.1:0")
			require.NoError(t, err)
			defer conn.Close()
			return conn.LocalAddr().(*net.UDPAddr).Port
		}
		listener, err := net.Listen("tcp4", "127.0.0.1:0")
		require.NoError(t, err)
		defer listener.Close()
		return listener.Addr().(*net.TCPAddr).Port
	}
	start := func(config string, meter bool) {
		ctx := libbox.BaseContext(nil)
		options, err := sjson.UnmarshalExtendedContext[option.Options](ctx, []byte(config))
		require.NoError(t, err)
		instance, err := box.New(box.Options{Context: ctx, Options: options})
		require.NoError(t, err)
		t.Cleanup(func() { _ = instance.Close() })
		if meter {
			service.FromContext[adapter.Router](ctx).AppendTracker(panel.NewMeter(func() context.Context { return ctx }, nil))
		}
		require.NoError(t, instance.Start())
	}
	t.Chdir(t.TempDir())
	certs, err := panel.LoadCertificates([]string{"127.0.0.1"}, "", false)
	require.NoError(t, err)
	sara := panel.User{ID: "1", Name: "Sara", Password: "nine-Green-7-boats"}
	text := func(value any) string { content, _ := json.Marshal(value); return string(content) }
	// the echo is on this device, where a person may not go: the rules send 1.1.1.1 there
	route := fmt.Sprintf(`"route":{"rules":[{"action":"route-options","override_address":"127.0.0.1","override_port":%d}]}`, echo.LocalAddr().(*net.UDPAddr).Port)
	for name, server := range map[string]struct{ network, in, out string }{
		"shadowsocks": {"tcp",
			`"type":"shadowsocks","method":"` + panel.ShadowsocksMethod + `","password":"` + certs.ShadowsocksKey(panel.User{}) + `","users":[{"name":"Sara","password":"` + certs.ShadowsocksKey(sara) + `"}]`,
			`"type":"shadowsocks","method":"` + panel.ShadowsocksMethod + `","password":"` + certs.ShadowsocksKey(panel.User{}) + `:` + certs.ShadowsocksKey(sara) + `"`},
		"vless": {"tcp",
			`"type":"vless","decryption":"` + certs.VLESSDecryption() + `","users":[{"name":"Sara","uuid":"` + certs.UUID(sara) + `"}]`,
			`"type":"vless","encryption":"` + certs.VLESSEncryption() + `","uuid":"` + certs.UUID(sara) + `"`},
		"vless without xudp": {"tcp",
			`"type":"vless","users":[{"name":"Sara","uuid":"` + certs.UUID(sara) + `"}]`,
			`"type":"vless","packet_encoding":"","uuid":"` + certs.UUID(sara) + `"`},
		"hysteria2": {"udp",
			`"type":"hysteria2","users":[{"name":"Sara","password":"p"}],"tls":{"enabled":true,"alpn":["h3"],"certificate":[` + text(certs.Hysteria2Cert) + `],"key":[` + text(certs.Hysteria2Key) + `]}`,
			`"type":"hysteria2","password":"p","tls":{"enabled":true,"alpn":["h3"],"server_name":"hiddify.panel","insecure":true}`},
		"socks": {"tcp",
			`"type":"mixed","users":[{"username":"Sara","password":"p"}]`,
			`"type":"socks","username":"Sara","password":"p"`},
	} {
		t.Run(name, func(t *testing.T) {
			inPort, local := port(server.network), port("tcp")
			start(fmt.Sprintf(`{"log":{"disabled":true},"inbounds":[{"tag":"panel-x","listen":"127.0.0.1","listen_port":%d,%s}],"outbounds":[{"type":"direct","tag":"d"}],%s}`, inPort, server.in, route), true)
			start(fmt.Sprintf(`{"log":{"disabled":true},"inbounds":[{"type":"mixed","tag":"m","listen":"127.0.0.1","listen_port":%d}],"outbounds":[{"tag":"o","server":"127.0.0.1","server_port":%d,%s}]}`, local, inPort, server.out), false)
			client := socks5.NewClient(N.SystemDialer, M.ParseSocksaddrHostPort("127.0.0.1", uint16(local)), socks5.Version5, "", "")
			to := M.ParseSocksaddrHostPort("1.1.1.1", 53)
			conn, err := client.ListenPacket(t.Context(), to)
			require.NoError(t, err)
			defer conn.Close()
			for _, size := range []int{1, 100, 1200, 1400} {
				payload := bytes.Repeat([]byte{byte(size)}, size)
				_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
				_, err = conn.WriteTo(payload, to)
				require.NoError(t, err)
				answer := make([]byte, 2000)
				n, _, err := conn.ReadFrom(answer)
				require.NoError(t, err, size)
				require.Equal(t, payload, answer[:n])
			}
		})
	}
}
