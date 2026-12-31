package config

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"testing"
	"time"

	box "github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/experimental/libbox"
	"github.com/sagernet/sing-box/option"
	M "github.com/sagernet/sing/common/metadata"
)

const fragmentUUID = "b831381d-6324-4d53-ad4f-8cda48b30811"

func buildFragmentConfig(t *testing.T, tricks string, outbounds ...string) *option.Options {
	t.Helper()
	profile := `{"outbounds":[`
	for i, out := range outbounds {
		if i > 0 {
			profile += ","
		}
		profile += out
	}
	settings := `{"tls-tricks":` + tricks + `}`
	options, err := BuildConfig(libbox.BaseContext(nil), chainTestOptions(t, settings), &ReadOptions{Content: profile + `]}`})
	if err != nil {
		t.Fatalf("BuildConfig: %v", err)
	}
	if err := libbox.CheckConfigOptions(options); err != nil {
		t.Fatalf("sing-box rejected the config: %v", err)
	}
	return options
}

func fragmentOf(t *testing.T, options *option.Options, tag string) (fragment option.TLSFragmentOptions, mixedCase bool) {
	t.Helper()
	for _, out := range options.Outbounds {
		if out.Tag != tag {
			continue
		}
		fragment = out.Options.(option.DialerOptionsWrapper).TakeDialerOptions().TLSFragment
		if wrapper, ok := out.Options.(option.OutboundTLSOptionsWrapper); ok {
			if tls := wrapper.TakeOutboundTLSOptions(); tls != nil && tls.TLSTricks != nil {
				mixedCase = tls.TLSTricks.MixedCaseSNI
			}
		}
		return fragment, mixedCase
	}
	t.Fatalf("no outbound %q", tag)
	return
}

func TestFragmentPackets(t *testing.T) {
	const proxy = `{"type":"trojan","tag":"p","server":"192.0.2.1","server_port":443,"password":"x","tls":{"enabled":true,"server_name":"example.com"},"transport":{"type":"ws"}}`
	for packets, want := range map[string]string{
		"": "", "tlshello": "", "TLSHello": "", "1-1": "1-1", "1-3": "1-3", " 2 - 5 ": "2-5", "3": "3-3",
		// sing-box refuses an outbound with these
		"0-3": "", "3-1": "", "1-": "", "-1": "", "junk": "", "1-2-3": "",
	} {
		value, _ := json.Marshal(packets)
		options := buildFragmentConfig(t, `{"enable-fragment":true,"fragment-size":"10-30","fragment-sleep":"2-8","fragment-packets":`+string(value)+`}`, proxy)
		method := ""
		if want != "" {
			method = "range"
		}
		expected := option.TLSFragmentOptions{Enabled: true, Size: "10-30", Sleep: "2-8", Method: method, Range: want}
		for _, tag := range []string{"p", OutboundDirectFragmentTag} {
			if got, _ := fragmentOf(t, options, tag); got != expected {
				t.Errorf("%q: %s: got %+v, want %+v", packets, tag, got, expected)
			}
		}
	}
}

func TestFragmentUpToTheServerName(t *testing.T) {
	const proxy = `{"type":"trojan","tag":"p","server":"192.0.2.1","server_port":443,"password":"x","tls":{"enabled":true,"server_name":"example.com"}`
	for delay, want := range map[string]int32{"0": 0, "100": 100, "-5": 0, "99999999999": 1<<31 - 1} {
		options := buildFragmentConfig(t, `{"enable-fragment":true,"fragment-size":"1-5","fragment-sleep":"2-8","fragment-packets":" SNI ","fragment-max-delay":`+delay+`}`, proxy+`}`)
		expected := option.TLSFragmentOptions{Enabled: true, Size: "1-5", Sleep: "2-8", Method: "sni", MaxDelay: want}
		for _, tag := range []string{"p", OutboundDirectFragmentTag} {
			if got, _ := fragmentOf(t, options, tag); got != expected {
				t.Errorf("%s: %s: got %+v, want %+v", delay, tag, got, expected)
			}
		}
	}
	// the other ways to fragment have no such limit, and sing-box refuses it with them
	options := buildFragmentConfig(t, `{"enable-fragment":true,"fragment-packets":"1-3","fragment-max-delay":100}`, proxy+`}`)
	if got, _ := fragmentOf(t, options, "p"); got.MaxDelay != 0 {
		t.Errorf("a range of packets with max_delay %d", got.MaxDelay)
	}
	// a link's own sni-fragment mask gets the ClientHello uncut
	options = buildFragmentConfig(t, `{"enable-fragment":true}`, proxy+`,"finalmask":{"tcp":[{"type":"sni-fragment"}]}}`)
	if got, _ := fragmentOf(t, options, "p"); got.Enabled {
		t.Error("the user's fragment cuts the ClientHello before the link's mask")
	}
}

func TestFragmentWithoutTransport(t *testing.T) {
	const tricks = `{"enable-fragment":true,"mixed-sni-case":true}`
	const server = `"server":"192.0.2.1","server_port":443`
	const tlsOn = `"tls":{"enabled":true,"server_name":"example.com"}`
	const reality = `"tls":{"enabled":true,"server_name":"example.com","utls":{"enabled":true,"fingerprint":"chrome"},"reality":{"enabled":true,"public_key":"jNXHt1yRo0vDuchQlIP6Z0ZvjT3KtzVI-T4E7RoLJS0","short_id":"0123456789abcdef"}}`
	for name, testCase := range map[string]struct {
		outbound string
		want     bool
	}{
		"vless":          {`{"type":"vless","tag":"p",` + server + `,"uuid":"` + fragmentUUID + `",` + tlsOn + `}`, true},
		"vless raw":      {`{"type":"vless","tag":"p",` + server + `,"uuid":"` + fragmentUUID + `","transport":{"type":"raw"},` + tlsOn + `}`, true},
		"vmess":          {`{"type":"vmess","tag":"p",` + server + `,"uuid":"` + fragmentUUID + `",` + tlsOn + `}`, true},
		"trojan":         {`{"type":"trojan","tag":"p",` + server + `,"password":"x",` + tlsOn + `}`, true},
		"anytls":         {`{"type":"anytls","tag":"p",` + server + `,"password":"x",` + tlsOn + `}`, true},
		"http":           {`{"type":"http","tag":"p",` + server + `,` + tlsOn + `}`, true},
		"no tls":         {`{"type":"vless","tag":"p",` + server + `,"uuid":"` + fragmentUUID + `"}`, false},
		"vless reality":  {`{"type":"vless","tag":"p",` + server + `,"uuid":"` + fragmentUUID + `",` + reality + `}`, false},
		"trojan reality": {`{"type":"trojan","tag":"p",` + server + `,"password":"x",` + reality + `}`, false},
		"quic transport": {`{"type":"trojan","tag":"p",` + server + `,"password":"x","transport":{"type":"quic"},` + tlsOn + `}`, false},
		"hysteria2":      {`{"type":"hysteria2","tag":"p",` + server + `,"password":"x",` + tlsOn + `}`, false},
	} {
		t.Run(name, func(t *testing.T) {
			fragment, mixedCase := fragmentOf(t, buildFragmentConfig(t, tricks, testCase.outbound), "p")
			if fragment.Enabled != testCase.want || mixedCase != testCase.want {
				t.Errorf("fragment %v, mixed-case SNI %v, want both %v", fragment.Enabled, mixedCase, testCase.want)
			}
		})
	}
}

// Vision writes to the connection under TLS once the inner TLS is up: it has to go on through the
// fragment, for the ClientHello alone and for a range of packets.
func TestFragmentVLESSVisionConnects(t *testing.T) {
	certificate, certPEM, keyPEM := fragmentCertificate(t)
	echo, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{certificate}, MinVersion: tls.VersionTLS13})
	if err != nil {
		t.Fatal(err)
	}
	defer echo.Close()
	go func() {
		for {
			conn, err := echo.Accept()
			if err != nil {
				return
			}
			go func() { defer conn.Close(); io.Copy(conn, conn) }()
		}
	}()

	for _, flow := range []string{"", "xtls-rprx-vision"} {
		for _, packets := range []string{"tlshello", "1-1", "1-5", "sni"} {
			t.Run(flow+" "+packets, func(t *testing.T) {
				listener, err := net.Listen("tcp", "127.0.0.1:0")
				if err != nil {
					t.Fatal(err)
				}
				port := listener.Addr().(*net.TCPAddr).Port
				listener.Close()

				built := buildFragmentConfig(t, `{"enable-fragment":true,"mixed-sni-case":true,"fragment-size":"50-100","fragment-sleep":"1-2","fragment-packets":"`+packets+`"}`,
					fmt.Sprintf(`{"type":"vless","tag":"p","server":"127.0.0.1","server_port":%d,"uuid":"%s","flow":"%s","tls":{"enabled":true,"server_name":"example.com","insecure":true}}`, port, fragmentUUID, flow))
				if fragment, _ := fragmentOf(t, built, "p"); !fragment.Enabled {
					t.Fatal("the proxy is not fragmented")
				}

				ctx := libbox.BaseContext(nil)
				cert, _ := json.Marshal(certPEM)
				key, _ := json.Marshal(keyPEM)
				var options option.Options
				if err := options.UnmarshalJSONContext(ctx, []byte(fmt.Sprintf(`{"log":{"disabled":true},"inbounds":[{"type":"vless","tag":"in","listen":"127.0.0.1","listen_port":%d,"users":[{"uuid":"%s","flow":"%s"}],"tls":{"enabled":true,"server_name":"example.com","certificate":%s,"key":%s}}],"outbounds":[{"type":"direct","tag":"direct"}],"route":{"final":"direct"},"experimental":{"monitoring":{"urls":["http://127.0.0.1:1/"]}}}`, port, fragmentUUID, flow, cert, key))); err != nil {
					t.Fatal(err)
				}
				for _, out := range built.Outbounds {
					if out.Tag == "p" {
						options.Outbounds = append(options.Outbounds, out)
					}
				}
				instance, err := box.New(box.Options{Context: ctx, Options: options})
				if err != nil {
					t.Fatal(err)
				}
				defer instance.Close()
				if err := instance.Start(); err != nil {
					t.Fatal(err)
				}
				proxy, _ := instance.Outbound().Outbound("p")
				dialCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
				defer cancel()
				raw, err := proxy.DialContext(dialCtx, "tcp", M.ParseSocksaddr(echo.Addr().String()))
				if err != nil {
					t.Fatalf("dial: %v", err)
				}
				defer raw.Close()
				raw.SetDeadline(time.Now().Add(20 * time.Second))
				conn := tls.Client(raw, &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS13})
				for round := 0; round < 12; round++ {
					sent, got := make([]byte, 3000), make([]byte, 3000)
					rand.Read(sent)
					if _, err := conn.Write(sent); err != nil {
						t.Fatalf("write %d: %v", round, err)
					}
					if _, err := io.ReadFull(conn, got); err != nil {
						t.Fatalf("read %d: %v", round, err)
					}
					if string(sent) != string(got) {
						t.Fatalf("round %d: other bytes came back", round)
					}
				}
			})
		}
	}
}

func fragmentCertificate(t *testing.T) (tls.Certificate, string, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "example.com"}, DNSNames: []string{"example.com"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	certificate, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	return certificate, string(certPEM), string(keyPEM)
}

// A link's Decoy222 needs the ClientHello in one piece: the user's fragment is left out for it alone.
func TestFragmentLeavesADecoyLinkAlone(t *testing.T) {
	options := buildFragmentConfig(t, `{"enable-fragment":true,"fragment-size":"1-10","fragment-sleep":"0"}`,
		`{"type":"vless","tag":"decoy","server":"192.0.2.1","server_port":443,"uuid":"`+fragmentUUID+`","tls":{"enabled":true,"server_name":"real.example"},"finalmask":{"tcp":[{"type":"decoy222","settings":{"mode":"auto.chatgpt.com"}}]}}`,
		`{"type":"vless","tag":"plain","server":"192.0.2.2","server_port":443,"uuid":"`+fragmentUUID+`","tls":{"enabled":true,"server_name":"real.example"}}`)
	if fragment, _ := fragmentOf(t, options, "decoy"); fragment.Enabled {
		t.Error("the fragment splits the ClientHello of the decoy")
	}
	if fragment, _ := fragmentOf(t, options, "plain"); !fragment.Enabled {
		t.Error("the other proxy has no fragment")
	}
}
