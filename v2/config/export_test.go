package config

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/hiddify/hiddify-core/v2/confenc"
	"github.com/sagernet/sing-box/include"
	"github.com/stretchr/testify/require"
)

const exportTestLinks = `vless://b831381d-6324-4d53-ad4f-8cda48b30811@example.com:443?security=reality&pbk=SbVKOEMjK0sIlbwg4akyBg5mL5KZwwB-ed4eEE7YnRc&sid=ab&sni=a.example&fp=chrome&flow=xtls-rprx-vision#one
trojan://p@192.0.2.1:443?security=tls&sni=a.example&type=ws&path=/p&host=h.example#two -> ss://YWVzLTI1Ni1nY206cGFzcw@192.0.2.2:8388#hop
hysteria2://pw@192.0.2.1:443?sni=a.example&obfs=salamander&obfs-password=x#three`

func marshalProfile(t *testing.T, ctx context.Context, content string) string {
	options, err := ParseConfig(ctx, &ReadOptions{Content: content}, false, nil, false)
	require.NoError(t, err)
	stored, err := options.MarshalJSONContext(ctx)
	require.NoError(t, err)
	return string(stored)
}

// A stored profile is written as links that give the same profile.
func TestExportLinksBothWays(t *testing.T) {
	ctx := include.Context(context.Background())
	profile := marshalProfile(t, ctx, exportTestLinks)
	exported, err := ExportLinks(ctx, &ReadOptions{Content: profile})
	require.NoError(t, err)
	require.Zero(t, exported.Skipped.Count, exported.Skipped)
	require.Len(t, exported.Links, 3)
	for _, link := range exported.Links {
		require.Empty(t, link.Lost, link.Name)
	}
	require.JSONEq(t, profile, marshalProfile(t, ctx, exported.String()))
}

// So is it as an Xray config, which is read back as the same servers.
func TestExportXrayBothWays(t *testing.T) {
	ctx := include.Context(context.Background())
	xray, err := ExportXray(ctx, &ReadOptions{Content: marshalProfile(t, ctx, exportTestLinks)})
	require.NoError(t, err)
	require.Zero(t, xray.Skipped.Count, xray.Skipped)
	require.Empty(t, xray.Lost)
	require.True(t, json.Valid(xray.Config))

	links, err := ExportLinks(ctx, &ReadOptions{Content: string(xray.Config)})
	require.NoError(t, err)
	var names []string
	for _, link := range links.Links {
		names = append(names, link.Name)
	}
	require.Equal(t, []string{"one", "two", "hop", "three"}, names, "an Xray hop is a proxy of its own too")
}

func TestExportRefusesEncryptedProfile(t *testing.T) {
	ctx := include.Context(context.Background())
	input := &ReadOptions{Content: confenc.FullPrefix + "AAAA"}
	_, err := ExportLinks(ctx, input)
	require.ErrorIs(t, err, ErrProtected)
	_, err = ExportXray(ctx, input)
	require.ErrorIs(t, err, ErrProtected)
}
