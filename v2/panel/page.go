package panel

import (
	"context"
	"crypto/hmac"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// DefaultPagePort is the port of the share pages.
const DefaultPagePort = 12342

// PagePath starts the path of a share page; the user's token follows. The app knows such a link by
// it, and only then offers to trust a certificate nobody signed.
const PagePath = "/share/"

// Page is what the share pages are made of: the servers that run. A user's page has one address,
// which a QR code carries: a browser gets the page, and the Hiddify app, asking the same address,
// gets a subscription with every server.
type Page struct {
	Port uint16
	// The ports of the servers, 0 for one that is off.
	ProxyPort, Hysteria2Port, VLESSPort, ShadowsocksPort uint16
	IKEv2                                                bool
	Users                                                []User
	// Address asks for this device's on the local network, empty for none: it changes with the network. Host is the one
	// for the internet when Internet.
	Address      func() string
	Host         string
	Internet     bool
	Certificates Certificates
}

var pages struct {
	sync.Mutex
	// wanted is the page of the config last built, served that of the server that runs
	wanted, served *Page
	certificate    *tls.Certificate
	server         *http.Server
	port           uint16 // of server
	// owner is the core that runs: one that was given up on ends later, and must not close the other's page
	owner *Meter
	// failure is why the published page is not served
	failure error
}

// Publish sets the page of the config being built; nil for none. SyncPage serves it.
func Publish(page *Page) {
	pages.Lock()
	defer pages.Unlock()
	pages.wanted = page
}

// SyncPage serves the published page, now that its config runs.
func SyncPage() (err error) {
	pages.Lock()
	defer pages.Unlock()
	defer func() { pages.failure = err }()
	page := pages.wanted
	if pages.server != nil && (page == nil || page.Port != pages.port) {
		closeLocked()
	}
	pages.served = nil
	if page == nil {
		return nil
	}
	certificate, err := tls.X509KeyPair([]byte(page.Certificates.PageCert), []byte(page.Certificates.PageKey))
	if err != nil {
		return fmt.Errorf("panel: the share page: %w", err)
	}
	pages.certificate = &certificate
	if pages.server != nil {
		pages.served = page
		return nil
	}
	listener, err := net.Listen("tcp", net.JoinHostPort("", strconv.Itoa(int(page.Port))))
	if err != nil {
		return fmt.Errorf("panel: the share page: %w", err)
	}
	listener = localListener{listener}
	pages.served = page
	server := &http.Server{
		Handler:           http.HandlerFunc(servePage),
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    8 << 10,
		// every scanner of the internet would fill the log with its failed handshakes
		ErrorLog: log.New(io.Discard, "", 0),
		TLSConfig: &tls.Config{
			MinVersion: tls.VersionTLS12,
			GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
				pages.Lock()
				defer pages.Unlock()
				return pages.certificate, nil
			},
		},
	}
	pages.server, pages.port = server, page.Port
	go func() { _ = server.ServeTLS(listener, "", "") }()
	return nil
}

// localListener closes the connections of strangers before the handshake, whose certificate would tell them what runs here.
type localListener struct{ net.Listener }

func (l localListener) Accept() (net.Conn, error) {
	for {
		conn, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		remote, _ := netip.ParseAddrPort(conn.RemoteAddr().String())
		if page := servedPage(); page != nil && (page.Internet || isLocal(remote.Addr())) {
			return conn, nil
		}
		_ = conn.Close()
	}
}

// PageFailure is why no page is served although there are users, with the port it was for and one that is free; an empty
// reason for none.
func PageFailure() (reason string, port, free uint16) {
	pages.Lock()
	page, failure := pages.wanted, pages.failure
	pages.Unlock()
	if page == nil || failure == nil {
		return "", 0, 0
	}
	own := []uint16{page.Port, page.ProxyPort, page.Hysteria2Port, page.VLESSPort, page.ShadowsocksPort}
	for next := page.Port + 1; next > page.Port && next < page.Port+100; next++ {
		if slices.Contains(own, next) {
			continue
		}
		if listener, err := net.Listen("tcp", net.JoinHostPort("", strconv.Itoa(int(next)))); err == nil {
			_ = listener.Close()
			return failure.Error(), page.Port, next
		}
	}
	return failure.Error(), page.Port, 0
}

func closeLocked() {
	if pages.server != nil {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		// the handlers and handshakes take the lock: they get it while this waits for them
		server := pages.server
		pages.server = nil
		pages.Unlock()
		if err := server.Shutdown(ctx); errors.Is(err, context.DeadlineExceeded) {
			_ = server.Close()
		}
		pages.Lock()
	}
}

// closePage stops the server of the share pages.
func closePage() {
	pages.Lock()
	defer pages.Unlock()
	closeLocked()
	pages.served, pages.failure = nil, nil
}

// PageLink is where a user's page is, on the local network and for the internet; empty for none.
type PageLink struct{ Local, Internet string }

// PageLinks are the links of the users' pages by user ID; none while no page is served.
func PageLinks() map[string]PageLink {
	links := make(map[string]PageLink)
	page := servedPage()
	if page == nil {
		return links
	}
	address := page.Address()
	for _, user := range page.Users {
		var link PageLink
		if address != "" {
			link.Local = page.link(address, user)
		}
		if page.Internet && page.Host != "" {
			link.Internet = page.link(page.Host, user)
		}
		links[user.ID] = link
	}
	return links
}

func (p *Page) link(host string, user User) string {
	return "https://" + net.JoinHostPort(host, strconv.Itoa(int(p.Port))) + PagePath + p.Certificates.token(user)
}

func servedPage() *Page {
	pages.Lock()
	defer pages.Unlock()
	return pages.served
}

func isLocal(address netip.Addr) bool {
	address = address.Unmap()
	return address.IsPrivate() || address.IsLoopback() || address.IsLinkLocalUnicast()
}

// isLocalHost says whether host is an address of the local network; a name is not.
func isLocalHost(host string) bool {
	address, err := netip.ParseAddr(host)
	return err == nil && isLocal(address)
}

var hostName = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]{0,251}[A-Za-z0-9])?$`)

// askedHost is the address the client reached this device by, which behind a router is not this
// device's own.
func askedHost(r *http.Request) string {
	host := r.Host
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	host = strings.Trim(host, "[]")
	if _, err := netip.ParseAddr(host); err == nil || hostName.MatchString(host) {
		return host
	}
	return ""
}

func servePage(w http.ResponseWriter, r *http.Request) {
	remote, err := netip.ParseAddrPort(r.RemoteAddr)
	page := servedPage()
	if err != nil || page == nil || !page.Internet && !isLocal(remote.Addr()) {
		http.Error(w, "", http.StatusForbidden)
		return
	}
	path, isCA := strings.CutSuffix(r.URL.Path, "/ca.crt")
	token, found := strings.CutPrefix(path, PagePath)
	var user *User
	for i := range page.Users {
		if found && hmac.Equal([]byte(token), []byte(page.Certificates.token(page.Users[i]))) {
			user = &page.Users[i]
		}
	}
	host := askedHost(r)
	if user == nil || host == "" || isCA && page.Certificates.CA == "" || r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.NotFound(w, r)
		return
	}
	header := w.Header()
	header.Set("Cache-Control", "no-store")
	header.Set("Referrer-Policy", "no-referrer")
	header.Set("X-Content-Type-Options", "nosniff")
	visit := visit{page: page, user: *user, host: host, path: path, local: isLocal(remote.Addr())}
	agent := r.UserAgent()
	switch {
	case isCA:
		header.Set("Content-Type", "application/x-x509-ca-cert")
		header.Set("Content-Disposition", `attachment; filename="hiddify-ca.crt"`)
		_, _ = w.Write([]byte(page.Certificates.CA))
	case strings.HasPrefix(agent, "Mozilla"):
		header.Set("Content-Type", "text/html; charset=utf-8")
		header.Set("Vary", "Accept-Language, User-Agent")
		header.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; base-uri 'none'; frame-ancestors 'none'")
		visit.persian = strings.HasPrefix(r.Header.Get("Accept-Language"), "fa")
		visit.agent = agent
		_, _ = w.Write([]byte(visit.html()))
	default:
		header.Set("Profile-Title", "base64:"+base64.StdEncoding.EncodeToString([]byte(user.Name)))
		header.Set("Profile-Update-Interval", "12")
		if strings.HasPrefix(agent, "Hiddify") {
			header.Set("Content-Type", "application/json; charset=utf-8")
			_, _ = w.Write(visit.config())
			return
		}
		header.Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte(strings.Join(visit.links(), "\n") + "\n"))
	}
}

// visit is one request of a user for its page.
type visit struct {
	page *Page
	user User
	// host is the address the user came by, path that of the page
	host, path string
	// local: the user is on the local network
	local   bool
	persian bool
	agent   string
}

// PageKeyHash is the SHA-256 (hex) of the key the pages are served with; empty while none is.
func PageKeyHash() string {
	if page := servedPage(); page != nil {
		return page.Certificates.PageKeyHash
	}
	return ""
}
