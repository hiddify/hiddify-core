package hcore

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"time"

	"github.com/hiddify/hiddify-core/v2/config"
	"github.com/sagernet/sing-box/adapter"
	E "github.com/sagernet/sing/common/exceptions"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
	"google.golang.org/grpc"
)

// SignInProxy is the way out for the page a VPN server has the user sign in on (AuthChallenge.browser). That
// page cannot use the connection: the VPN it would go through is the one that waits for it. It goes as
// the login itself does, through the VPN's detour or directly, so the server also sees one address for both.
func (s *CoreService) SignInProxy(in *SignInProxyRequest, stream grpc.ServerStreamingServer[SignInProxyInfo]) error {
	box, boxCtx := static.running()
	if box == nil {
		return E.New("service not started")
	}
	proxy, loaded := box.Outbound().Outbound(in.Tag)
	if !loaded {
		return E.New("proxy not found: ", in.Tag)
	}
	pending := adapter.PendingAuthChallenge(proxy)
	if pending == nil || pending.ID != in.Id || pending.Browser == nil {
		return adapter.ErrNoPendingVPNAuthChallenge
	}
	way := config.OutboundDirectTag
	if detours := proxy.Dependencies(); len(detours) == 1 {
		way = detours[0]
	}
	dialer, loaded := box.Outbound().Outbound(way)
	if !loaded {
		return E.New("proxy not found: ", way)
	}
	// it ends with the connection too, not only with the call
	ctx, cancel := context.WithCancel(stream.Context())
	defer cancel()
	defer context.AfterFunc(boxCtx, cancel)()
	return serveSignInProxy(ctx, dialer, func(port int) error {
		return stream.Send(&SignInProxyInfo{Port: int32(port)})
	})
}

// serveSignInProxy runs the proxy until ctx ends, and closes what still goes through it then.
func serveSignInProxy(ctx context.Context, dialer N.Dialer, ready func(port int) error) error {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	dial := func(ctx context.Context, address string) (net.Conn, error) {
		return dialer.DialContext(ctx, N.NetworkTCP, M.ParseSocksaddr(address))
	}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, address string) (net.Conn, error) { return dial(ctx, address) },
	}
	defer transport.CloseIdleConnections()
	plain := &httputil.ReverseProxy{Transport: transport, Rewrite: func(*httputil.ProxyRequest) {}}
	server := &http.Server{
		ReadHeaderTimeout: 30 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodConnect:
				tunnel(ctx, w, r, dial)
			case r.URL.Scheme == "http" && r.URL.Host != "":
				plain.ServeHTTP(w, r)
			default:
				http.Error(w, "a proxy", http.StatusBadRequest)
			}
		}),
	}
	defer server.Close()
	served := make(chan error, 1)
	go func() { served <- server.Serve(listener) }()
	if err = ready(listener.Addr().(*net.TCPAddr).Port); err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return nil
	case err = <-served:
		return err
	}
}

// tunnel carries a CONNECT until either side closes or ctx ends.
func tunnel(ctx context.Context, w http.ResponseWriter, r *http.Request, dial func(context.Context, string) (net.Conn, error)) {
	remote, err := dial(ctx, r.Host)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer remote.Close()
	local, buffered, err := http.NewResponseController(w).Hijack()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer local.Close()
	defer context.AfterFunc(ctx, func() {
		_ = local.Close()
		_ = remote.Close()
	})()
	if _, err = io.WriteString(local, "HTTP/1.1 200 Connection established\r\n\r\n"); err != nil {
		return
	}
	go func() {
		_, _ = io.Copy(remote, buffered) // it may hold the start of the TLS handshake already
		_ = remote.Close()
	}()
	_, _ = io.Copy(local, remote)
}
