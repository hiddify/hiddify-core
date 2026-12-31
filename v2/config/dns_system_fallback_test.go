package config

import (
	"context"
	"net"
	"net/netip"
	"slices"
	"testing"
	"time"

	mDNS "github.com/miekg/dns"
	box "github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/adapter"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/experimental/libbox"
	"github.com/sagernet/sing-box/include"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/service"
)

func TestAsksSystemDNSLast(t *testing.T) {
	cases := []struct {
		direct       string
		tun          bool
		desktopLinux bool
		want         bool
	}{
		{"1.1.1.1", true, false, true}, // Android, Windows, macOS
		{"https://dns.example.com/dns-query", true, false, true},
		{"1.1.1.1", false, true, true},
		{"1.1.1.1", true, true, false}, // systemd-resolved would send it into our own TUN
		{"local", true, false, false},  // the first one already
	}
	for _, c := range cases {
		opts := DefaultHiddifyOptions()
		opts.DirectDnsAddress = c.direct
		opts.EnableTun = c.tun
		if got := asksSystemDNSLast(opts, c.desktopLinux); got != c.want {
			t.Errorf("%+v: got %v", c, got)
		}
	}
}

// The system resolver is the last member of the direct group, once, and no member of the test group,
// which asks all its servers at once.
func TestBuildConfigSystemDNSLast(t *testing.T) {
	for _, direct := range []string{"1.1.1.1", "https://dns.example.com/dns-query", "local"} {
		opts := DefaultHiddifyOptions()
		opts.DirectDnsAddress = direct
		options, err := BuildConfig(libbox.BaseContext(nil), opts, &ReadOptions{Content: chainTestProfile})
		if err != nil {
			t.Fatalf("%s: BuildConfig: %v", direct, err)
		}
		group := dnsServerByTag(t, options, DNSMultiDirectTag).Options.(*option.GroupDNSServerOptions)
		members := group.Servers
		if last := direct != "local"; slices.Contains(group.LastResort, DNSLocalTag) != last {
			t.Errorf("%s: last resort %v", direct, group.LastResort)
		}
		if members[0] != DNSDirectTag {
			t.Errorf("%s: direct group %v does not start with the user's server", direct, members)
		}
		if direct == "local" {
			if slices.Contains(members, DNSLocalTag) {
				t.Errorf("%s: direct group %v has the system resolver twice", direct, members)
			}
		} else if slices.Index(members, DNSLocalTag) != len(members)-1 {
			t.Errorf("%s: direct group %v does not end with the system resolver", direct, members)
		}
		test := dnsServerByTag(t, options, DNSTestTag).Options.(*option.GroupDNSServerOptions).Servers
		if slices.Contains(test, DNSLocalTag) {
			t.Errorf("%s: test group %v asks the system resolver", direct, test)
		}
	}
}

// On a network that drops every query to the public servers, a proxy's name is still found, within the
// five seconds a test of the proxy has (hiddify-app#3081).
func TestDirectDNSBlockedNetworkUsesSystemDNS(t *testing.T) {
	// takes queries and connections and never answers, over UDP and TCP
	var silentUDP net.PacketConn
	var silentTCP net.Listener
	var err error
	for range 20 { // a port free over UDP may be in use over TCP
		if silentUDP, err = net.ListenPacket("udp", "127.0.0.1:0"); err != nil {
			t.Fatal(err)
		}
		if silentTCP, err = net.Listen("tcp", silentUDP.LocalAddr().String()); err == nil {
			break
		}
		silentUDP.Close()
	}
	if err != nil {
		t.Fatal(err)
	}
	defer silentUDP.Close()
	silentPort := uint16(silentUDP.LocalAddr().(*net.UDPAddr).Port)
	defer silentTCP.Close()

	systemUDP, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	system := &mDNS.Server{PacketConn: systemUDP, Handler: mDNS.HandlerFunc(func(w mDNS.ResponseWriter, request *mDNS.Msg) {
		response := new(mDNS.Msg).SetReply(request)
		if request.Question[0].Qtype == mDNS.TypeA {
			record, _ := mDNS.NewRR(request.Question[0].Name + " 60 IN A 203.0.113.7")
			response.Answer = append(response.Answer, record)
		}
		_ = w.WriteMsg(response)
	})}
	go system.ActivateAndServe()
	defer system.Shutdown()

	options := buildDNSStartupConfig(t, "1.1.1.1", false)
	members := dnsServerByTag(t, options, DNSMultiDirectTag).Options.(*option.GroupDNSServerOptions).Servers
	for _, tag := range members {
		server := dnsServerByTag(t, options, tag)
		switch o := server.Options.(type) {
		case *option.RemoteDNSServerOptions:
			o.Server, o.ServerPort = "127.0.0.1", silentPort
		case *option.RemoteTLSDNSServerOptions:
			o.Server, o.ServerPort = "127.0.0.1", silentPort
		}
	}
	// the network's own server, in place of the one of the machine the test runs on
	local := dnsServerByTag(t, options, DNSLocalTag)
	local.Type = C.DNSTypeUDP
	local.Options = &option.RemoteDNSServerOptions{DNSServerAddressOptions: option.DNSServerAddressOptions{
		Server: "127.0.0.1", ServerPort: uint16(systemUDP.LocalAddr().(*net.UDPAddr).Port),
	}}

	ctx, cancel := context.WithCancel(include.Context(context.Background()))
	defer cancel()
	instance, err := box.New(box.Options{Context: ctx, Options: *options})
	if err != nil {
		t.Fatal(err)
	}
	defer instance.Close()
	if err = instance.Start(); err != nil {
		t.Fatal(err)
	}
	transport, loaded := service.FromContext[adapter.DNSTransportManager](ctx).Transport(DNSMultiDirectTag)
	if !loaded {
		t.Fatal("no direct group")
	}
	lookupCtx, cancelLookup := context.WithTimeout(ctx, 5*time.Second)
	defer cancelLookup()
	started := time.Now()
	addresses, err := service.FromContext[adapter.DNSRouter](ctx).Lookup(lookupCtx, "proxy.example.com", adapter.DNSQueryOptions{Transport: transport})
	if err != nil {
		t.Fatalf("lookup after %s: %v", time.Since(started), err)
	}
	if !slices.Contains(addresses, netip.MustParseAddr("203.0.113.7")) {
		t.Fatalf("addresses %v", addresses)
	}
	t.Logf("found after %s", time.Since(started))
}
