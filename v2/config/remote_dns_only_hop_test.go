package config

import (
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	box "github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/experimental/libbox"
	"github.com/sagernet/sing-box/option"
	sjson "github.com/sagernet/sing/common/json"
	M "github.com/sagernet/sing/common/metadata"

	mDNS "github.com/miekg/dns"
)

func hopTestKey() (string, string) {
	k, _ := ecdh.X25519().GenerateKey(rand.Reader)
	return base64.StdEncoding.EncodeToString(k.Bytes()), base64.StdEncoding.EncodeToString(k.PublicKey().Bytes())
}

func hopTestAnswer(r *mDNS.Msg) *mDNS.Msg {
	m := new(mDNS.Msg).SetReply(r)
	if q := r.Question[0]; q.Qtype == mDNS.TypeA {
		m.Answer = []mDNS.RR{&mDNS.A{Hdr: mDNS.RR_Header{Name: q.Name, Rrtype: 1, Class: 1, Ttl: 60}, A: net.ParseIP("10.5.5.5")}}
	}
	return m
}

func hopTestStart(t *testing.T, o *option.Options) *box.Box {
	t.Helper()
	b, err := box.New(box.Options{Context: libbox.BaseContext(nil), Options: *o})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Close() })
	if err = b.Start(); err != nil {
		t.Fatal(err)
	}
	return b
}

// extraSecurityByName connects through a WireGuard server and an extra security hop, a SOCKS server given by
// name. remote is the user's DNS server, which is reached through WireGuard and through the hop.
func extraSecurityByName(t *testing.T, remote string, only bool) error {
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") }))
	t.Cleanup(web.Close)
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), NotAfter: time.Now().Add(time.Hour)}
	der, _ := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	var dohAsked, tcpAsked atomic.Int32
	doh := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		q := new(mDNS.Msg)
		if q.Unpack(body) != nil {
			return
		}
		dohAsked.Add(1)
		p, _ := hopTestAnswer(q).Pack()
		w.Header().Set("Content-Type", "application/dns-message")
		w.Write(p)
	}))
	doh.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
	doh.EnableHTTP2 = true
	doh.StartTLS()
	t.Cleanup(doh.Close)
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	d := &mDNS.Server{Listener: l, Handler: mDNS.HandlerFunc(func(w mDNS.ResponseWriter, r *mDNS.Msg) { tcpAsked.Add(1); w.WriteMsg(hopTestAnswer(r)) })}
	go d.ActivateAndServe()
	t.Cleanup(func() { d.Shutdown() })
	port := func(a net.Addr) int { return a.(*net.TCPAddr).Port }
	free, _ := net.ListenPacket("udp", "127.0.0.1:0")
	wg := free.LocalAddr().(*net.UDPAddr).Port
	free.Close()
	hopL, _ := net.Listen("tcp", "127.0.0.1:0")
	hop := port(hopL.Addr())
	hopL.Close()
	sPriv, sPub := hopTestKey()
	cPriv, cPub := hopTestKey()
	over := func(in string, from, to int) string {
		return fmt.Sprintf(`{"inbound":["%s"],"port":%d,"action":"route-options","override_address":"127.0.0.1","override_port":%d}`, in, from, to)
	}
	server, err := sjson.UnmarshalExtendedContext[option.Options](libbox.BaseContext(nil), []byte(fmt.Sprintf(`{"log":{"disabled":true},
	 "endpoints":[{"type":"wireguard","tag":"wg","address":["172.16.9.1/32"],"private_key":"%s","listen_port":%d,"peers":[{"public_key":"%s","allowed_ips":["172.16.9.2/32"]}]}],
	 "inbounds":[{"type":"mixed","tag":"hop","listen":"127.0.0.1","listen_port":%d}],
	 "outbounds":[{"type":"direct","tag":"direct"}],
	 "route":{"rules":[%s],"final":"direct"}}`, sPriv, wg, cPub, hop, strings.Join([]string{
		over("wg", 443, port(doh.Listener.Addr())), over("wg", 1080, hop), over("wg", 53, port(l.Addr())), over("hop", 53, port(l.Addr())), over("hop", 80, port(web.Listener.Addr()))}, ","))))
	if err != nil {
		t.Fatal(err)
	}
	hopTestStart(t, &server)

	o := chainTestOptions(t, `{"chain-status":"`+ChainStatusExtraSecurity+`"}`)
	o.RemoteDnsAddress, o.RemoteDnsOnly = remote, only
	o.ExtraSecurity = ChainHopOptions{Mode: ChainModeProfile, Profile: ChainProfileOptions{Content: `{"outbounds":[{"type":"socks","tag":"hop","server":"hop.example.com","server_port":1080}]}`}}
	client, err := BuildConfig(libbox.BaseContext(nil), o, &ReadOptions{Content: fmt.Sprintf(`{"endpoints":[{"type":"wireguard","tag":"p","address":["172.16.9.2/32"],"private_key":"%s","peers":[{"address":"127.0.0.1","port":%d,"public_key":"%s","allowed_ips":["0.0.0.0/0"]}]}]}`, cPriv, wg, sPub)})
	if err != nil {
		t.Fatal(err)
	}
	client.Inbounds, client.Experimental = nil, nil
	client.Log = &option.LogOptions{Disabled: true}
	for _, s := range client.DNS.Servers { // the test's DoH server has no certificate of 8.8.8.8
		if h, ok := s.Options.(*option.RemoteHTTPSDNSServerOptions); ok && h.TLS != nil {
			h.TLS.Insecure = true
		}
	}
	b := hopTestStart(t, client)
	main, ok := b.Outbound().Outbound(client.Route.Final.Tag)
	if !ok {
		t.Fatal("no ", client.Route.Final.Tag)
	}
	var last error
	for end := time.Now().Add(25 * time.Second); time.Now().Before(end); {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		conn, err := main.DialContext(ctx, "tcp", M.ParseSocksaddr("10.6.6.6:80"))
		cancel()
		if err == nil {
			conn.Close()
			last = nil
			break
		}
		last = err
		time.Sleep(300 * time.Millisecond)
	}
	if only && strings.HasPrefix(remote, "tcp://") && dohAsked.Load() != 0 {
		t.Fatal("another server than the user's was asked")
	}
	if tcpAsked.Load()+dohAsked.Load() == 0 {
		t.Fatal("the hop's name was looked up nowhere")
	}
	return last
}

// With remote-dns-only, a hop given by name behind a WireGuard or OpenVPN proxy waited for itself: its name was
// asked of the only server left, which is reached through that hop.
func TestExtraSecurityHopByNameWithRemoteDNSOnly(t *testing.T) {
	for _, test := range []struct {
		remote string
		only   bool
	}{
		{"tcp://9.9.9.9", false},
		{"tcp://9.9.9.9", true},
		{"https://dns.example.com/id", true}, // by name itself
	} {
		if err := extraSecurityByName(t, test.remote, test.only); err != nil {
			t.Fatalf("%s, only %v: the hop never connects: %v", test.remote, test.only, err)
		}
	}
}
