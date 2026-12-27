package grpcweb

import (
	"net"
	"net/http"
	"net/url"
)

// ownPagesOnly refuses what another website asks: any page open in a browser on this machine can reach
// a port of it, also one on loopback alone, and this server starts the core, answers every RPC of it and
// reads and writes its files with no password. A page of this server, one on this machine (`flutter run`
// serves the app itself), and a program that is no browser are let through.
//
// listen is the address the server is on: on loopback the name asked for has to be this machine's too, or a
// site whose name was pointed here would count as its own page.
func ownPagesOnly(listen string, next http.Handler) http.Handler {
	host, _, _ := net.SplitHostPort(listen)
	onLoopback := isLoopback(host)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if onLoopback && !isLoopback(hostname(r.Host)) {
			http.Error(w, "not a name of this machine", http.StatusForbidden)
			return
		}
		origin := r.Header.Get("Origin")
		if origin != "" {
			from, err := url.Parse(origin)
			if err != nil || from.Host != r.Host && !isLoopback(from.Hostname()) {
				http.Error(w, "another website may not use this server", http.StatusForbidden)
				return
			}
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Add("Vary", "Origin")
		} else if r.Header.Get("Sec-Fetch-Site") == "cross-site" && r.Header.Get("Sec-Fetch-Mode") != "navigate" {
			http.Error(w, "another website may not use this server", http.StatusForbidden)
			return
		}
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		w.Header().Set("Access-Control-Allow-Methods", "GET,POST,OPTIONS")
		// Chrome / Cursor Simple Browser private-network access preflight
		w.Header().Set("Access-Control-Allow-Private-Network", "true")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func hostname(hostport string) string {
	return (&url.URL{Host: hostport}).Hostname()
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
