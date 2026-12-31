package hcore

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// A panel that gives this app few proxies, none, or no answer it can use, is asked as other clients
// too, and the answer with the most usable proxies is taken (hiddify-app#3030).
func TestFetchUrlAsksAsOtherClients(t *testing.T) {
	servers := func(count int) string {
		var links strings.Builder
		for i := range count {
			fmt.Fprintf(&links, "trojan://p@203.0.113.%d:443?type=tcp#s%d\n", i+1, i)
		}
		return links.String()
	}
	const notSupported = "vless://b831381d-6324-4d53-ad4f-8cda48b30811@0.0.0.0:1?type=tcp#App%20not%20supported"
	type answer struct {
		status int
		body   string
	}
	others := []string{"Happ/1", "mihomo/1"}

	for name, tc := range map[string]struct {
		answers map[string]answer
		want    string // the user agent whose answer is taken
		asked   int
	}{
		"enough proxies":          {map[string]answer{"Hiddify": {200, servers(3)}, "Happ/1": {200, servers(9)}}, "Hiddify", 1},
		"few proxies":             {map[string]answer{"Hiddify": {200, servers(1)}, "Happ/1": {200, servers(4)}, "mihomo/1": {200, servers(6)}}, "mihomo/1", 3},
		"none":                    {map[string]answer{"Hiddify": {200, `{"outbounds":[]}`}, "Happ/1": {200, servers(1)}}, "Happ/1", 3},
		"a web page":              {map[string]answer{"Hiddify": {200, "<html></html>"}, "Happ/1": {200, servers(1)}}, "Happ/1", 3},
		"a message for a server":  {map[string]answer{"Hiddify": {200, notSupported}, "Happ/1": {200, servers(1)}}, "Happ/1", 3},
		"refused":                 {map[string]answer{"Hiddify": {403, ""}, "Happ/1": {200, servers(2)}}, "Happ/1", 3},
		"the same number":         {map[string]answer{"Hiddify": {200, servers(1)}, "Happ/1": {200, servers(1)}, "mihomo/1": {200, servers(1)}}, "Hiddify", 3},
		"the same ones twice":     {map[string]answer{"Hiddify": {200, servers(2)}, "Happ/1": {200, servers(2) + servers(2)}}, "Hiddify", 3},
		"more, some twice":        {map[string]answer{"Hiddify": {200, servers(2)}, "Happ/1": {200, servers(2) + servers(2)}, "mihomo/1": {200, servers(3)}}, "mihomo/1", 3},
		"refused to all":          {map[string]answer{"Hiddify": {404, ""}}, "Hiddify", 3},
		"others refused":          {map[string]answer{"Hiddify": {200, servers(1)}, "Happ/1": {403, servers(9)}}, "Hiddify", 3},
		"asks for a password":     {map[string]answer{"Hiddify": {401, ""}, "Happ/1": {200, servers(9)}}, "Hiddify", 1},
		"too many requests":       {map[string]answer{"Hiddify": {429, ""}, "Happ/1": {200, servers(9)}}, "Hiddify", 1},
		"a list of subscriptions": {map[string]answer{"Hiddify": {200, "https://203.0.113.1/sub/a"}, "Happ/1": {200, servers(9)}}, "Hiddify", 1},
	} {
		t.Run(name, func(t *testing.T) {
			var access sync.Mutex
			asked := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				access.Lock()
				asked++
				access.Unlock()
				if r.Header.Get("X-Hwid") != "id" {
					t.Error("asked without the device id")
				}
				got, ok := tc.answers[r.UserAgent()]
				if !ok {
					got.status = 404
				}
				w.Header().Set("X-Agent", r.UserAgent())
				if r.UserAgent() == "Hiddify" {
					w.Header().Set("Profile-Title", "mine")
				}
				w.WriteHeader(got.status)
				w.Write([]byte(got.body))
			}))
			defer server.Close()

			response, err := (&CoreService{}).FetchUrl(context.Background(), &FetchUrlRequest{
				Url: server.URL + "/sub", UserAgent: "Hiddify", OtherUserAgents: others,
				Headers: []*HttpHeader{{Name: "x-hwid", Value: "id"}},
			})
			require.NoError(t, err)
			headers := map[string][]string{}
			for _, header := range response.Headers {
				headers[header.Name] = append(headers[header.Name], header.Value)
			}
			require.Equal(t, []string{tc.want}, headers["x-agent"])
			require.Equal(t, tc.answers[tc.want].status, int(response.StatusCode))
			require.Equal(t, tc.answers[tc.want].body, string(response.Body))
			if tc.answers["Hiddify"].status == 200 {
				require.Equal(t, []string{"mine"}, headers["profile-title"], "the first answer's headers are kept")
			}
			require.Equal(t, tc.asked, asked)
		})
	}
}

// Without other clients to ask as, the answer is given as it came.
func TestFetchUrlAsksOnceWithoutOtherClients(t *testing.T) {
	asked := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { asked++ }))
	defer server.Close()
	_, err := (&CoreService{}).FetchUrl(context.Background(), &FetchUrlRequest{Url: server.URL + "/sub", UserAgent: "Hiddify"})
	require.NoError(t, err)
	require.Equal(t, 1, asked)
}

// One client the panel never answers does not hold back a subscription that is there already, and the
// answers to the others still count.
func TestFetchUrlDoesNotWaitForASilentAgent(t *testing.T) {
	const link = "trojan://p@203.0.113.%d:443?type=tcp#s\n"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.UserAgent() {
		case "Hiddify":
			fmt.Fprintf(w, link, 1)
		case "Happ/1":
			fmt.Fprintf(w, link+link, 1, 2)
		default:
			<-r.Context().Done()
		}
	}))
	defer server.Close()
	started := time.Now()
	response, err := (&CoreService{}).FetchUrl(context.Background(), &FetchUrlRequest{
		Url: server.URL + "/sub", UserAgent: "Hiddify", OtherUserAgents: []string{"Happ/1", "mihomo/1"},
	})
	require.NoError(t, err)
	require.Less(t, time.Since(started), 5*time.Second)
	require.Equal(t, 2, strings.Count(string(response.Body), "trojan://"))
}
