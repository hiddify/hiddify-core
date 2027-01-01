package panel

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing/common/buf"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
	"github.com/stretchr/testify/require"
)

func inEmptyStore(t *testing.T) {
	old := path
	path = filepath.Join(t.TempDir(), "panel.db")
	t.Chdir(t.TempDir())
	t.Cleanup(func() { path = old })
}

const strong = "nine-Green-7-boats"

func TestCAIsGoodForThisDeviceOnly(t *testing.T) {
	inEmptyStore(t)
	signs := func(certs Certificates, host string) error {
		ca, err := parse(certs.CA)
		require.NoError(t, err)
		var stored string
		require.NoError(t, readKey("ca-key", &stored))
		signer, err := parseKey(stored)
		require.NoError(t, err)
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		require.NoError(t, err)
		leaf, _, err := issue(certificate{name: "x", hosts: []string{host}, years: 1, key: key, parent: ca, parentSigner: signer})
		require.NoError(t, err)
		parsed, err := parse(leaf)
		require.NoError(t, err)
		roots := x509.NewCertPool()
		roots.AddCert(ca)
		_, err = parsed.Verify(x509.VerifyOptions{DNSName: host, Roots: roots})
		return err
	}
	certs, err := LoadCertificates([]string{"192.168.1.5"}, "", true)
	require.NoError(t, err)
	require.NoError(t, signs(certs, "192.168.1.5"))
	require.Error(t, signs(certs, "www.google.com"))
	require.Error(t, signs(certs, "8.8.8.8"))

	named, err := LoadCertificates([]string{"192.168.1.5", "home.example.com"}, "home.example.com", true)
	require.NoError(t, err)
	require.NotEqual(t, certs.CA, named.CA)
	require.NoError(t, signs(named, "home.example.com"))
	require.Error(t, signs(named, "example.com"))
	again, err := LoadCertificates([]string{"192.168.1.5", "home.example.com"}, "home.example.com", true)
	require.NoError(t, err)
	require.Equal(t, named.CA, again.CA)
	require.Equal(t, named.IKEv2Cert, again.IKEv2Cert)
}

func TestNoCAWithoutIKEv2(t *testing.T) {
	inEmptyStore(t)
	certs, err := LoadCertificates([]string{"192.168.1.5"}, "", false)
	require.NoError(t, err)
	require.Empty(t, certs.CA)
	require.Empty(t, certs.IKEv2Key)
	require.NotEmpty(t, certs.PageKeyHash)
}

func TestSOCKSPasswordOpensNothingElse(t *testing.T) {
	certs := Certificates{Secret: "s"}
	user := User{ID: "1", Name: "Sara", Password: strong}
	socks := certs.SOCKSPassword(user)
	require.NotContains(t, socks, strong)
	require.Len(t, socks, 20)
	require.NotEqual(t, socks, certs.SOCKSPassword(User{ID: "2", Name: "Sara", Password: strong}))
	page := &Page{ProxyPort: 1, Hysteria2Port: 2, Certificates: certs, Address: func() string { return "" }}
	v := &visit{page: page, user: user, host: "192.168.1.5", local: true}
	for _, link := range v.links() {
		if link[:6] == "socks5" {
			require.Contains(t, link, socks)
			require.NotContains(t, link, strong)
		}
	}
}

func TestShortNamesAreNoWeakPassword(t *testing.T) {
	require.NoError(t, Validate([]User{{ID: "1", Name: "A", Password: "a-good-Password-1"}}))
	require.Error(t, Validate([]User{{ID: "1", Name: "Sara", Password: "sara-sara-123456"}}))
}

func TestDeletedUserStaysAway(t *testing.T) {
	inEmptyStore(t)
	users, err := Save(User{Name: "Sara", Password: strong})
	require.NoError(t, err)
	SetUsers(users)
	counterOf("Sara").up.Add(700)
	require.NoError(t, Flush())
	_, err = Delete(users[0].ID)
	require.NoError(t, err)
	counterOf("Sara").up.Add(700) // a connection that is still open
	require.NoError(t, Flush())
	traffic, err := TrafficByID()
	require.NoError(t, err)
	require.Empty(t, traffic)
}

func TestLookingWritesNothing(t *testing.T) {
	inEmptyStore(t)
	traffic, err := TrafficByID()
	require.NoError(t, err)
	require.Empty(t, traffic)
	_, err = os.Stat(path)
	require.ErrorIs(t, err, os.ErrNotExist)
	_, err = Save(User{Name: "Sara", Password: strong})
	require.NoError(t, err)
	before, err := os.ReadFile(path)
	require.NoError(t, err)
	_, err = TrafficByID()
	require.NoError(t, err)
	_, err = Users()
	require.NoError(t, err)
	after, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, before, after)
}

type packetsTo struct {
	N.PacketConn
	to []string
}

func (p *packetsTo) ReadPacket(buffer *buf.Buffer) (M.Socksaddr, error) {
	if len(p.to) == 0 {
		return M.Socksaddr{}, net.ErrClosed
	}
	to := p.to[0]
	p.to = p.to[1:]
	_, err := buffer.WriteString(to)
	return M.ParseSocksaddr(to), err
}

// The router checks the first packet of a UDP session: the others went anywhere, to this device's own services too.
func TestEachPacketIsGuarded(t *testing.T) {
	all := []string{"1.1.1.1:53", "127.0.0.1:9", "[::1]:9", "[::ffff:127.0.0.1]:9", "0.0.0.0:9", "192.168.1.7:9", "other.example.com:9", "8.8.8.8:53"}
	var through adapter.Outbound
	passed := func(inbound, source string, open bool) (got []string) {
		SetInternet(open)
		defer SetInternet(false)
		conn := guardPackets(&packetsTo{to: all}, adapter.InboundContext{Inbound: inbound, Source: M.ParseSocksaddr(source), Destination: M.ParseSocksaddr(all[0])}, through)
		for {
			buffer := buf.NewPacket()
			to, err := conn.ReadPacket(buffer)
			if err != nil {
				buffer.Release()
				return
			}
			require.Equal(t, to, M.ParseSocksaddr(string(buffer.Bytes())))
			buffer.Release()
			got = append(got, to.String())
		}
	}
	home := []string{"1.1.1.1:53", "192.168.1.7:9", "8.8.8.8:53"}
	away := []string{"1.1.1.1:53", "8.8.8.8:53"}
	require.Equal(t, home, passed(InboundPrefix+"vless", "192.168.1.9:1", false))
	require.Equal(t, home, passed(InboundPrefix+"vless", "192.168.1.9:1", true))
	require.Equal(t, away, passed(InboundPrefix+"vless", "203.0.113.9:1", true))
	require.Equal(t, home, passed(IKEv2Inbound+" §hide§", "10.79.47.2:1", false))
	require.Equal(t, away, passed(IKEv2Inbound+" §hide§", "10.79.47.2:1", true))
	require.Equal(t, home, passed(SharedPrefix+"0.0.0.0", "192.168.1.9:1", false))
	require.Len(t, passed(SharedPrefix+"0.0.0.0", "127.0.0.1:1", false), len(all)) // this device itself
	require.Len(t, passed("tun-in", "172.19.0.1:1", false), len(all))
	through = outboundOf("vless") // a proxy looks the names up at its end
	require.Equal(t, []string{"1.1.1.1:53", "192.168.1.7:9", "other.example.com:9", "8.8.8.8:53"}, passed(InboundPrefix+"vless", "192.168.1.9:1", false))
	through = outboundOf("direct")
	require.Equal(t, home, passed(InboundPrefix+"vless", "192.168.1.9:1", false))
}

type typedOutbound struct {
	adapter.Outbound
	kind string
}

func (o typedOutbound) Type() string { return o.kind }

func outboundOf(kind string) adapter.Outbound { return typedOutbound{kind: kind} }

type strangersFirst struct {
	net.Listener
	from []net.Conn
}

func (l *strangersFirst) Accept() (net.Conn, error) {
	conn := l.from[0]
	l.from = l.from[1:]
	return conn, nil
}

type connFrom struct {
	net.Conn
	from   string
	closed bool
}

func (c *connFrom) RemoteAddr() net.Addr {
	return net.TCPAddrFromAddrPort(netip.MustParseAddrPort(c.from))
}
func (c *connFrom) Close() error { c.closed = true; return nil }

func TestStrangersSeeNoCertificate(t *testing.T) {
	stranger, guest := &connFrom{from: "198.51.100.7:1"}, &connFrom{from: "192.168.1.9:1"}
	serve := func(page *Page) {
		pages.Lock()
		pages.served = page
		pages.Unlock()
	}
	defer serve(nil)
	serve(&Page{})
	got, err := localListener{&strangersFirst{from: []net.Conn{stranger, guest}}}.Accept()
	require.NoError(t, err)
	require.Same(t, guest, got)
	require.True(t, stranger.closed)
	serve(&Page{Internet: true})
	got, err = localListener{&strangersFirst{from: []net.Conn{stranger}}}.Accept()
	require.NoError(t, err)
	require.Same(t, stranger, got)
}

// The page serves each user's own link, and nobody without one.
func TestPage(t *testing.T) {
	inEmptyStore(t)
	certs, err := LoadCertificates([]string{"127.0.0.1"}, "", false)
	require.NoError(t, err)
	port := func() uint16 {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		require.NoError(t, err)
		defer l.Close()
		return uint16(l.Addr().(*net.TCPAddr).Port)
	}()
	address := "127.0.0.1"
	Publish(&Page{Port: port, Users: []User{{ID: "1", Name: "Sara", Password: strong}}, Address: func() string { return address }, Certificates: certs})
	require.NoError(t, SyncPage())
	defer closePage()
	defer Publish(nil)
	link := PageLinks()["1"].Local
	require.Contains(t, link, "https://127.0.0.1:")
	address = "127.0.0.2" // another network
	require.Contains(t, PageLinks()["1"].Local, "https://127.0.0.2:")
	get := func(url string) int { return status(t, url) }
	require.Equal(t, 200, get(link))
	require.Equal(t, 404, get(link[:len(link)-1]+"."))
	require.Equal(t, 404, get(link+"/ca.crt")) // there is none
}

func status(t *testing.T, url string) int {
	client := clientWith(&tls.Config{InsecureSkipVerify: true})
	client.Timeout = 5 * time.Second
	response, err := client.Get(url)
	require.NoError(t, err)
	defer response.Body.Close()
	return response.StatusCode
}

// The VPN of a desktop runs in a service with a store of its own, the proxy mode in the app's core: what people were given
// has to work in both.
func TestEveryCoreServesTheSameLinks(t *testing.T) {
	user := User{ID: "1", Name: "Sara", Password: strong}
	hosts := []string{"192.168.1.5", "home.example.com"}
	type given struct{ page, pageKey, uuid, shadowsocks, socks, vless, hysteria2, ca string }
	of := func() given {
		certs, err := LoadCertificates(hosts, "home.example.com", true)
		require.NoError(t, err)
		leaf, err := parse(certs.IKEv2Cert)
		require.NoError(t, err)
		ca, err := parse(certs.CA)
		require.NoError(t, err)
		require.NoError(t, leaf.CheckSignatureFrom(ca))
		_, err = tls.X509KeyPair([]byte(certs.PageCert), []byte(certs.PageKey))
		require.NoError(t, err)
		return given{certs.token(user), certs.PageKeyHash, certs.UUID(user), certs.shadowsocksPassword(user), certs.SOCKSPassword(user), certs.VLESSEncryption(), certs.Hysteria2Pin, certs.CA}
	}
	old := path
	defer func() { path = old }()
	t.Chdir(t.TempDir())
	folder := t.TempDir()
	app, service := filepath.Join(folder, "app.db"), filepath.Join(folder, "service.db")

	path = app
	keys, err := Keys(true)
	require.NoError(t, err)
	inApp := of()
	again, err := Keys(true)
	require.NoError(t, err)
	require.Equal(t, keys, again)

	path = service
	require.NotEqual(t, inApp, of(), "a service that had keys of its own")
	require.NoError(t, UseKeys(keys))
	require.Equal(t, inApp, of())
	before, err := os.ReadFile(path)
	require.NoError(t, err)
	require.NoError(t, UseKeys(keys))
	after, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, before, after, "the same keys write nothing")

	for _, wrong := range []string{"?", "e30=", keys[:len(keys)/2]} {
		require.Error(t, UseKeys(wrong))
	}
	require.Equal(t, inApp, of(), "wrong ones change nothing")
}

func TestPageTellsThatItsPortIsTaken(t *testing.T) {
	inEmptyStore(t)
	certs, err := LoadCertificates([]string{"127.0.0.1"}, "", false)
	require.NoError(t, err)
	other, err := net.Listen("tcp", ":0")
	require.NoError(t, err)
	taken := uint16(other.Addr().(*net.TCPAddr).Port)
	Publish(&Page{Port: taken, VLESSPort: taken + 1, Address: func() string { return "127.0.0.1" }, Certificates: certs})
	defer closePage()
	defer Publish(nil)
	require.Error(t, SyncPage())
	reason, port, free := PageFailure()
	require.NotEmpty(t, reason)
	require.Equal(t, taken, port)
	require.Greater(t, free, taken+1)
	require.NoError(t, other.Close())
	require.NoError(t, SyncPage())
	reason, _, _ = PageFailure()
	require.Empty(t, reason)
}

// The VPN of a desktop counts in a store of its own: the app's has the whole count, in every mode.
func TestTrafficOfEveryCoreTogether(t *testing.T) {
	old := path
	defer func() { path = old }()
	t.Chdir(t.TempDir())
	folder := t.TempDir()
	app, service := filepath.Join(folder, "app.db"), filepath.Join(folder, "service.db")
	path = app
	users, err := Save(User{Name: "Sara", Password: strong})
	require.NoError(t, err)
	sara := users[0].ID
	in := func(store string, run func()) {
		path = store
		defer func() { path = app }()
		run()
	}
	count := func(store string, up, down int64) {
		in(store, func() { require.NoError(t, addTraffic(map[string]Traffic{sara: {up, down}, "deleted": {1, 1}})) })
	}
	merge := func() Traffic {
		var id string
		var counted map[string]Traffic
		in(service, func() {
			var err error
			id, err = StoreID()
			require.NoError(t, err)
			counted, err = WrittenTraffic()
			require.NoError(t, err)
		})
		require.NoError(t, MergeTraffic(id, counted))
		traffic, err := TrafficByID()
		require.NoError(t, err)
		return traffic[sara]
	}
	count(app, 1, 10)
	count(service, 100, 1000)
	require.Equal(t, Traffic{101, 1010}, merge())
	require.Equal(t, Traffic{101, 1010}, merge(), "nothing is counted twice")
	count(app, 1, 10) // proxy mode
	count(service, 100, 1000)
	require.Equal(t, Traffic{202, 2020}, merge())

	require.NoError(t, ResetTraffic(sara))
	require.Equal(t, Traffic{}, merge(), "a reset stays one")
	count(service, 5, 6)
	require.Equal(t, Traffic{5, 6}, merge())

	// the VPN ended without a word, and the count is set to zero before anybody looked at it
	count(service, 500, 5000)
	require.NoError(t, ResetTraffic(sara))
	require.Equal(t, Traffic{}, merge())
	count(service, 5, 6)
	require.Equal(t, Traffic{5, 6}, merge())

	own, err := StoreID()
	require.NoError(t, err)
	require.NoError(t, MergeTraffic(own, map[string]Traffic{sara: {1000, 1000}}))
	require.NoError(t, MergeTraffic("", map[string]Traffic{sara: {1000, 1000}}))
	require.Equal(t, Traffic{5, 6}, merge(), "the same store adds nothing")

	before, err := os.ReadFile(app)
	require.NoError(t, err)
	merge()
	after, err := os.ReadFile(app)
	require.NoError(t, err)
	require.Equal(t, before, after, "nothing new writes nothing")

	_, err = Delete(sara)
	require.NoError(t, err)
	require.Equal(t, Traffic{}, merge(), "a deleted user stays away")
}

// A start that was given up on ends some time after the one that took its place.
func TestTheEndOfAnotherCoreKeepsThePage(t *testing.T) {
	inEmptyStore(t)
	certs, err := LoadCertificates([]string{"127.0.0.1"}, "", false)
	require.NoError(t, err)
	free, err := net.Listen("tcp", ":0")
	require.NoError(t, err)
	port := uint16(free.Addr().(*net.TCPAddr).Port)
	require.NoError(t, free.Close())
	Publish(&Page{Port: port, Users: []User{{ID: "1", Name: "Sara", Password: strong}}, Address: func() string { return "127.0.0.1" }, Certificates: certs})
	defer closePage()
	defer Publish(nil)
	meter := func() *Meter {
		m := NewMeter(nil, func(err error) { t.Error(err) })
		m.stop, m.done = make(chan struct{}), make(chan struct{})
		close(m.done)
		return m
	}
	abandoned, runs := meter(), meter()
	require.NoError(t, runs.Start(adapter.StartStatePostStart, nil))
	link := PageLinks()["1"].Local
	require.Equal(t, 200, status(t, link))
	require.NoError(t, abandoned.Close())
	require.Equal(t, 200, status(t, link))

	// a certificate that can not be read, and then a good one
	Publish(&Page{Port: port, Address: func() string { return "" }})
	require.Error(t, SyncPage())
	Publish(&Page{Port: port, Address: func() string { return "" }, Certificates: certs})
	require.NoError(t, SyncPage())

	require.NoError(t, runs.Close())
	require.Empty(t, PageLinks())
}

func TestDamagedStoreIsPutAside(t *testing.T) {
	inEmptyStore(t)
	require.NoError(t, os.WriteFile(path, bytes.Repeat([]byte("no database "), 4096), 0o600))
	_, err := LoadCertificates([]string{"192.168.1.5"}, "", false)
	require.NoError(t, err)
	require.FileExists(t, path+".damaged")
	_, err = Save(User{Name: "Sara", Password: strong})
	require.NoError(t, err)
}

// Somebody new can get the name of somebody who was renamed, while connections of theirs are still open.
func TestTrafficIsThePersonsNotTheNames(t *testing.T) {
	inEmptyStore(t)
	users, err := Save(User{Name: "ali", Password: strong})
	require.NoError(t, err)
	first := users[0].ID
	SetUsers(users)
	open := counterOf("ali")
	open.up.Add(1000)
	_, err = Save(User{ID: first, Name: "reza", Password: strong})
	require.NoError(t, err)
	users, err = Save(User{Name: "ali", Password: "another-Green-8-boat"})
	require.NoError(t, err)
	SetUsers(users)
	open.up.Add(5000)
	counterOf("ali").up.Add(7)
	traffic, err := TrafficByID()
	require.NoError(t, err)
	require.Equal(t, int64(6000), traffic[first].Upload)
	require.Len(t, traffic, 2)
	require.NoError(t, Flush())
	stored, err := storedTraffic()
	require.NoError(t, err)
	require.Equal(t, traffic, stored)
}

// The host of the internet is taken away: the server's certificate must not go on naming it.
func TestIKEv2CertificateIsOneTheCAPermits(t *testing.T) {
	inEmptyStore(t)
	for _, public := range []string{"home.example.com", "", "203.0.113.5", ""} {
		hosts := []string{"192.168.1.5"}
		if public != "" {
			hosts = append(hosts, public)
		}
		certs, err := LoadCertificates(hosts, public, true)
		require.NoError(t, err)
		ca, err := parse(certs.CA)
		require.NoError(t, err)
		leaf, err := parse(certs.IKEv2Cert)
		require.NoError(t, err)
		roots := x509.NewCertPool()
		roots.AddCert(ca)
		for _, host := range hosts {
			_, err = leaf.Verify(x509.VerifyOptions{DNSName: host, Roots: roots})
			require.NoError(t, err, "host %q, with %q", host, public)
		}
	}
}
