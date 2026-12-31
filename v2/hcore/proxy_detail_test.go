package hcore

import (
	"context"
	"net"
	"os"
	"strings"
	"testing"

	"github.com/hiddify/hiddify-core/v2/config"
	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/adapter/outbound"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/experimental/libbox"
	"github.com/sagernet/sing-box/option"
	M "github.com/sagernet/sing/common/metadata"
	"github.com/stretchr/testify/require"
)

// The app shows a proxy's transport and security after its protocol, from the options of the
// config the engine runs; a proxy without them, or not in that config, keeps its display type.
func TestDisplayTypeWithDetail(t *testing.T) {
	t.Cleanup(func() { runningProxyDetails.Store(nil) })
	vless := &fakeProxy{outbound.NewAdapter(C.TypeVLESS, "v", nil, nil)}
	ss := &fakeProxy{outbound.NewAdapter(C.TypeShadowsocks, "s", nil, nil)}

	require.Equal(t, "VLESS", displayTypeWithDetail(vless), "before a config runs")
	rememberProxyDetails(&option.Options{Outbounds: []option.Outbound{
		{Type: C.TypeVLESS, Tag: "v", Options: &option.VLESSOutboundOptions{
			OutboundTLSOptionsContainer: option.OutboundTLSOptionsContainer{TLS: &option.OutboundTLSOptions{
				Enabled: true, Reality: &option.OutboundRealityOptions{Enabled: true},
			}},
			Transport: &option.V2RayTransportOptions{Type: C.V2RayTransportTypeXHTTP},
		}},
		{Type: C.TypeShadowsocks, Tag: "s", Options: &option.ShadowsocksOutboundOptions{}},
	}})
	require.Equal(t, "VLESS · XHTTP · REALITY", displayTypeWithDetail(vless))
	require.Equal(t, "Shadowsocks", displayTypeWithDetail(ss))
}

// The fields of a proxy's link that could not be read are told, also while it works (hiddify-app#3201).
func TestFieldErrorsAreTold(t *testing.T) {
	t.Cleanup(func() { runningFieldErrors.Store(nil) })
	require.Empty(t, fieldErrors("v"), "before a config runs")
	response, err := (&CoreService{}).Parse(context.Background(), &ParseRequest{
		Content: "vless://b831381d-6324-4d53-ad4f-8cda48b30811@203.0.113.1:80?type=ws&fm=https://t.me/x&dialMode=tfo#v",
	})
	require.NoError(t, err)
	require.Zero(t, response.SkippedLinks)
	// as the profile is stored and read again for a run
	built, err := config.BuildConfig(libbox.FromContext(context.Background(), nil), config.DefaultHiddifyOptions(), &config.ReadOptions{Content: response.Content})
	require.NoError(t, err)
	rememberProxyDetails(built)
	errors := config.ProxyFieldErrors(built)
	require.Len(t, errors, 1, "%v", built.Outbounds)
	var tag string
	for tag = range errors {
	}
	require.True(t, strings.HasPrefix(tag, "v"), tag)
	told := fieldErrors(tag)
	require.Len(t, told, 2)
	require.Equal(t, "fm", told[0].Name)
	require.Contains(t, told[0].Reason, "invalid character 'h'")
	require.Equal(t, "dialMode", told[1].Name)
	require.Empty(t, fieldErrors("other"))
}

type fakeProxy struct{ outbound.Adapter }

func (*fakeProxy) DialContext(context.Context, string, M.Socksaddr) (net.Conn, error) {
	return nil, os.ErrInvalid
}

func (*fakeProxy) ListenPacket(context.Context, M.Socksaddr) (net.PacketConn, error) {
	return nil, os.ErrInvalid
}

var _ adapter.Outbound = (*fakeProxy)(nil)
