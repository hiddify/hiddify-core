package grpcweb

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// A page of any website could read and write the core's files through the browser of this machine.
func TestOnlyOwnPagesUseTheServer(t *testing.T) {
	files := coreFiles(t.TempDir())
	ask := func(listen, method, url string, headers map[string]string) *httptest.ResponseRecorder {
		if !strings.Contains(url[8:], "/") {
			url += "/_core/fs?op=write&path=x"
		}
		request := httptest.NewRequest(method, url, nil)
		for key, value := range headers {
			request.Header.Set(key, value)
		}
		answer := httptest.NewRecorder()
		ownPagesOnly(listen, files).ServeHTTP(answer, request)
		return answer
	}
	const local, all, evil = "127.0.0.1:18088", "0.0.0.0:18088", "https://evil.example"
	for name, test := range map[string]struct {
		listen, method, url string
		headers             map[string]string
		code                int
	}{
		"a program":            {local, "POST", "http://127.0.0.1:18088", nil, 204},
		"its own page":         {local, "POST", "http://localhost:18088", map[string]string{"Origin": "http://localhost:18088"}, 204},
		"behind a proxy":       {all, "POST", "http://19000.example.com", map[string]string{"Origin": "https://19000.example.com"}, 204},
		"flutter run":          {local, "POST", "http://127.0.0.1:18088", map[string]string{"Origin": "http://localhost:5000"}, 204},
		"a website":            {local, "POST", "http://127.0.0.1:18088", map[string]string{"Origin": evil}, 403},
		"its preflight":        {all, "OPTIONS", "http://127.0.0.1:18088", map[string]string{"Origin": evil}, 403},
		"a sandboxed page":     {all, "POST", "http://127.0.0.1:18088", map[string]string{"Origin": "null"}, 403},
		"its image":            {local, "GET", "http://127.0.0.1:18088", map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "no-cors"}, 403},
		"a link to a call":     {local, "GET", "http://127.0.0.1:18088/api/stop", map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "navigate"}, 403},
		"an old browser's":     {local, "GET", "http://127.0.0.1:18088/api/stop", nil, 405},
		"a name pointed at it": {local, "POST", "http://evil.example:18088", map[string]string{"Origin": "http://evil.example:18088"}, 403},
	} {
		answer := ask(test.listen, test.method, test.url, test.headers)
		require.Equal(t, test.code, answer.Code, name)
		require.NotEqual(t, "*", answer.Header().Get("Access-Control-Allow-Origin"), name)
	}
	require.True(t, isLoopback(hostname(DefaultListen)))
}
