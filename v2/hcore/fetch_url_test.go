package hcore

import (
	"compress/gzip"
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func fetchURLTestServer(t *testing.T, http2 bool) *httptest.Server {
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/redirect":
			http.Redirect(w, r, "/sub", http.StatusFound)
		case "/sub":
			w.Header().Set("Subscription-Userinfo", "upload=1; download=2")
			w.Header().Add("X-Proto", r.Proto)
			w.Header().Add("X-Ua", r.UserAgent())
			w.Header().Add("X-Hwid-Seen", r.Header.Get("X-Hwid"))
			if r.Header.Get("Accept-Encoding") == "gzip" {
				w.Header().Set("Content-Encoding", "gzip")
				zw := gzip.NewWriter(w)
				zw.Write([]byte("vless://a"))
				zw.Close()
				return
			}
			w.Write([]byte("vless://a"))
		default:
			http.NotFound(w, r)
		}
	}))
	server.EnableHTTP2 = http2
	server.StartTLS()
	t.Cleanup(server.Close)
	old := fetchURLTransport
	fetchURLTransport = chromeTransport{rootCAs: server.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs}
	t.Cleanup(func() { fetchURLTransport = old })
	return server
}

func TestFetchUrl(t *testing.T) {
	for _, tc := range []struct {
		name  string
		http2 bool
		proto string
	}{{"http2", true, "HTTP/2.0"}, {"http1", false, "HTTP/1.1"}} {
		t.Run(tc.name, func(t *testing.T) {
			server := fetchURLTestServer(t, tc.http2)
			response, err := (&CoreService{}).FetchUrl(context.Background(), &FetchUrlRequest{
				Url:       server.URL + "/redirect",
				UserAgent: "HiddifyNext/1",
				Headers:   []*HttpHeader{{Name: "x-hwid", Value: "UE42LJXu4DbiCaBv"}},
			})
			if err != nil {
				t.Fatal(err)
			}
			if response.StatusCode != 200 || string(response.Body) != "vless://a" {
				t.Fatalf("got %d %q", response.StatusCode, response.Body)
			}
			headers := map[string]string{}
			for _, h := range response.Headers {
				headers[h.Name] = h.Value
			}
			if headers["x-proto"] != tc.proto || headers["x-ua"] != "HiddifyNext/1" || headers["subscription-userinfo"] == "" ||
				headers["x-hwid-seen"] != "UE42LJXu4DbiCaBv" {
				t.Fatalf("headers %v", headers)
			}
			if _, ok := headers["content-encoding"]; ok {
				t.Fatalf("content-encoding left in %v", headers)
			}
		})
	}
}

// A header with a line break would split into one more header of the user's making.
func TestFetchUrlInvalidHeader(t *testing.T) {
	server := fetchURLTestServer(t, true)
	_, err := (&CoreService{}).FetchUrl(context.Background(), &FetchUrlRequest{
		Url:     server.URL + "/sub",
		Headers: []*HttpHeader{{Name: "x-hwid", Value: "a\r\nx-other: b"}},
	})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("got %v", err)
	}
}

func TestFetchUrlNotFound(t *testing.T) {
	server := fetchURLTestServer(t, true)
	response, err := (&CoreService{}).FetchUrl(context.Background(), &FetchUrlRequest{Url: server.URL + "/missing"})
	if err != nil || response.StatusCode != 404 {
		t.Fatalf("got %v %v", response, err)
	}
}

func TestFetchUrlBadScheme(t *testing.T) {
	if _, err := (&CoreService{}).FetchUrl(context.Background(), &FetchUrlRequest{Url: "ftp://x/y"}); err == nil {
		t.Fatal("no error")
	}
}

func TestFetchUrlErrors(t *testing.T) {
	// accepts, reads the ClientHello, then resets the connection, as a filter does
	resetter, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer resetter.Close()
	go func() {
		for {
			conn, err := resetter.Accept()
			if err != nil {
				return
			}
			conn.Read(make([]byte, 512))
			conn.(*net.TCPConn).SetLinger(0)
			conn.Close()
		}
	}()
	// accepts and never answers
	silent, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer silent.Close()
	var heldLock sync.Mutex
	var held []net.Conn
	defer func() {
		heldLock.Lock()
		defer heldLock.Unlock()
		for _, c := range held {
			c.Close()
		}
	}()
	go func() {
		for {
			conn, err := silent.Accept()
			if err != nil {
				return
			}
			heldLock.Lock()
			held = append(held, conn)
			heldLock.Unlock()
		}
	}()
	closed, _ := net.Listen("tcp", "127.0.0.1:0")
	closedAddr := closed.Addr().String()
	closed.Close()
	untrusted := httptest.NewTLSServer(http.NotFoundHandler())
	defer untrusted.Close()

	for _, tc := range []struct {
		name string
		url  string
		want FetchUrlError
	}{
		{"refused", "https://" + closedAddr + "/sub", FetchUrlError_FETCH_URL_ERROR_REFUSED},
		{"dns", "https://no-such-host.invalid/sub", FetchUrlError_FETCH_URL_ERROR_DNS},
		{"reset", "https://" + resetter.Addr().String() + "/sub", FetchUrlError_FETCH_URL_ERROR_RESET},
		{"timeout", "https://" + silent.Addr().String() + "/sub", FetchUrlError_FETCH_URL_ERROR_TIMEOUT},
		{"certificate", untrusted.URL + "/sub", FetchUrlError_FETCH_URL_ERROR_CERTIFICATE},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response, err := (&CoreService{}).FetchUrl(context.Background(), &FetchUrlRequest{Url: tc.url + "?token=secret", TimeoutMs: 2000})
			if err != nil {
				t.Fatal(err)
			}
			if response.Error != tc.want {
				t.Fatalf("got %v (%s), want %v", response.Error, response.ErrorDetail, tc.want)
			}
			if strings.Contains(response.ErrorDetail, "secret") {
				t.Fatalf("detail carries the URL: %s", response.ErrorDetail)
			}
		})
	}
}

func TestFetchUrlCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := (&CoreService{}).FetchUrl(ctx, &FetchUrlRequest{Url: "https://example.com/sub"}); status.Code(err) != codes.Canceled {
		t.Fatalf("got %v", err)
	}
}

// #2720: a name in another script is dialed and sent as SNI in its ASCII form, which its
// certificate is issued for; the app used to send it percent-encoded, which net/url decodes
func TestFetchUrlInternationalName(t *testing.T) {
	var lock sync.Mutex
	var serverNames []string
	server := httptest.NewUnstartedServer(http.NotFoundHandler())
	server.TLS = &tls.Config{GetConfigForClient: func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
		lock.Lock()
		serverNames = append(serverNames, hello.ServerName)
		lock.Unlock()
		return nil, nil
	}}
	server.StartTLS()
	defer server.Close()
	var dialed []string
	old := fetchURLTransport
	fetchURLTransport = chromeTransport{dial: func(ctx context.Context, address string) (net.Conn, error) {
		lock.Lock()
		dialed = append(dialed, address)
		lock.Unlock()
		return (&net.Dialer{}).DialContext(ctx, "tcp", server.Listener.Addr().String())
	}}
	defer func() { fetchURLTransport = old }()

	for _, url := range []string{"https://测试.com/sub", "https://%E6%B5%8B%E8%AF%95.com/sub", "https://xn--0zwm56d.com/sub"} {
		// the test server's certificate is not for this name: only what was sent counts
		if _, err := (&CoreService{}).FetchUrl(context.Background(), &FetchUrlRequest{Url: url, TimeoutMs: 2000}); err != nil {
			t.Fatal(err)
		}
	}
	lock.Lock()
	defer lock.Unlock()
	for i, address := range dialed {
		if address != "xn--0zwm56d.com:443" {
			t.Errorf("dial %d: %s", i, address)
		}
	}
	for i, name := range serverNames {
		if name != "xn--0zwm56d.com" {
			t.Errorf("SNI %d: %s", i, name)
		}
	}
	if len(dialed) != 3 || len(serverNames) != 3 {
		t.Fatalf("dialed %v, SNI %v", dialed, serverNames)
	}
}

func TestFetchUrlTimeoutAfterHandshake(t *testing.T) {
	for _, tc := range []struct {
		name  string
		http2 bool
	}{{"http1", false}, {"http2", true}} {
		t.Run(tc.name, func(t *testing.T) {
			received := make(chan string, 1)
			closed := make(chan string, 8)
			server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if (r.ProtoMajor == 2) != tc.http2 {
					t.Errorf("unexpected protocol %s", r.Proto)
				}
				received <- r.RemoteAddr
				select {
				case <-r.Context().Done():
				case <-time.After(3 * time.Second):
					t.Error("connection still open after cancellation")
				}
			}))
			server.Config.ConnState = func(c net.Conn, state http.ConnState) {
				if state == http.StateClosed {
					select {
					case closed <- c.RemoteAddr().String():
					default:
					}
				}
			}
			server.EnableHTTP2 = tc.http2
			server.StartTLS()
			defer server.Close()
			old := fetchURLTransport
			fetchURLTransport = chromeTransport{rootCAs: server.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs}
			defer func() { fetchURLTransport = old }()
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			response, err := (&CoreService{}).FetchUrl(ctx, &FetchUrlRequest{Url: server.URL})
			if len(received) == 0 {
				t.Fatal("deadline expired before the HTTPS request reached the server")
			}
			peer := <-received
			deadline := time.After(3 * time.Second)
			for peer != "" {
				select {
				case addr := <-closed:
					if addr == peer {
						peer = ""
					}
				case <-deadline:
					t.Fatal("request socket still open after timeout")
				}
			}
			if err != nil || response.GetError() != FetchUrlError_FETCH_URL_ERROR_TIMEOUT {
				t.Fatalf("got %v, %v", response.GetError(), err)
			}
		})
	}
}
