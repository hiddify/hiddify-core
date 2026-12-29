package hcore

import (
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sagernet/sing-box/adapter"
	"github.com/stretchr/testify/require"
)

// givenPorts are those freeTCPPort returned: the system may give one again, such as one of otherPorts, which
// the core listens on in every test.
var givenPorts sync.Map

// freeTCPPort is a port that was free, and that no other call returned. Other programs, and the other
// packages' tests, may take it since: do not test that nothing listens on it.
func freeTCPPort(t *testing.T) int {
	t.Helper()
	for {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		require.NoError(t, err)
		port := listener.Addr().(*net.TCPAddr).Port
		listener.Close()
		if _, given := givenPorts.LoadOrStore(port, true); !given {
			return port
		}
	}
}

var clashPort int

var otherPorts []int

func hotReloadSettings(t *testing.T, mixedPort int, logLevel string) string {
	if clashPort == 0 {
		clashPort = freeTCPPort(t)
		otherPorts = []int{freeTCPPort(t), freeTCPPort(t), freeTCPPort(t)}
	}
	return fmt.Sprintf(`{"mixed-port":%d,"tproxy-port":%d,"redirect-port":%d,"direct-port":%d,"clash-api-port":%d,"log-level":%q}`,
		mixedPort, otherPorts[0], otherPorts[1], otherPorts[2], clashPort, logLevel)
}

func listening(port int) bool {
	conn, err := net.DialTimeout("tcp", fmt.Sprint("127.0.0.1:", port), time.Second)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

func profile(outbounds ...string) string {
	return `{"outbounds":[` + strings.Join(outbounds, ",") + `]}`
}

// silentServer takes connections and never answers: a proxy on it is still being tested when a closed
// port has long failed.
func silentServer(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { listener.Close() })
	return listener.Addr().(*net.TCPAddr).Port
}

func socks(tag string, port int) string {
	return fmt.Sprintf(`{"type":"socks","tag":%q,"server":"127.0.0.1","server_port":%d}`, tag, port)
}

func runningOutbound(t *testing.T, name string) adapter.Outbound {
	t.Helper()
	for _, outbound := range static.startedService.Load().Instance().Box().Outbound().Outbounds() {
		if strings.HasPrefix(outbound.Tag(), name) {
			return outbound
		}
	}
	return nil
}
