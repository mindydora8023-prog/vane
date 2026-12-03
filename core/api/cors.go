package api

// Local-origin CORS. The desktop UI runs in a webview whose origin is a real
// origin (tauri.localhost in production, localhost:1420 in development), so its
// requests to 127.0.0.1:<port> are cross-origin and a preflight is required for
// every call that sets Authorization.
//
// The policy is deliberately narrow. It reflects a known local origin and refuses
// everything else: a page from the internet that reaches this port gets no
// Access-Control-Allow-Origin, so the browser will not hand its script an answer.
// It is not the security boundary (the token is), but it is the reason a stray
// page cannot even read a 401.

import (
	"net"
	"net/http"
	"strings"
)

// allowedOrigins are the origins the UI is served from. Tauri 2 serves the app
// from tauri.localhost on Windows; Vite serves it from localhost:1420 in
// development. Both a bare host and a host with a port are accepted, since the
// port is chosen by the dev server.
var allowedOrigins = []string{
	"http://localhost",
	"http://127.0.0.1",
	"http://tauri.localhost",
	"https://tauri.localhost",
	"http://ipc.localhost",
}

// IsAllowedOrigin reports whether an Origin header names a local page.
//
// A port is allowed and ignored: the dev server's port can change, and the origin
// is still this machine. A host that merely starts with "localhost" is not
// allowed, which is why the comparison is on the parsed host rather than on the
// string prefix.
func IsAllowedOrigin(origin string) bool {
	if origin == "" {
		return false
	}
	// "null" is what a sandboxed iframe sends; it is not a local page.
	lower := strings.ToLower(origin)
	for _, allowed := range allowedOrigins {
		if lower == allowed {
			return true
		}
		if !strings.HasPrefix(lower, allowed) {
			continue
		}
		rest := lower[len(allowed):]
		// Only a port may follow, and it must be a port.
		if !strings.HasPrefix(rest, ":") {
			continue
		}
		port := rest[1:]
		if port == "" {
			continue
		}
		if _, err := net.LookupPort("tcp", port); err != nil {
			// LookupPort accepts a service name too, which is not what an origin
			// carries; require digits.
			if !allDigits(port) {
				continue
			}
		}
		return true
	}
	return false
}

// allDigits reports whether s is a non-empty run of ASCII digits.
func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// cors answers preflights and sets the response headers for an allowed origin.
//
// It runs before auth, because a preflight carries no Authorization header by
// definition: the browser asks permission before it sends the real request. A 401
// on a preflight would make every call from the UI fail with a CORS error that
// says nothing about the real cause.
func (s *Server) cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		allowed := IsAllowedOrigin(origin)

		// Vary on both, so a cache cannot serve one origin's answer to another.
		w.Header().Add("Vary", "Origin")
		w.Header().Add("Vary", "Access-Control-Request-Method")
		w.Header().Add("Vary", "Access-Control-Request-Headers")

		if allowed {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
			w.Header().Set("Access-Control-Max-Age", "600")
			// A private network request is one from a less-private context to a
			// more-private one, which is exactly localhost from a webview. The
			// header is only echoed when the browser asked for it, and only for a
			// local origin.
			if strings.EqualFold(r.Header.Get("Access-Control-Request-Private-Network"), "true") {
				w.Header().Set("Access-Control-Allow-Private-Network", "true")
			}
		}

		if r.Method == http.MethodOptions {
			// A preflight is answered here and never reaches a handler, so it
			// cannot be refused for want of a token.
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
