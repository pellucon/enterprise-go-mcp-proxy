// Copyright (c) 2026 Enterprise Go MCP Proxy
// SPDX-License-Identifier: MIT

package main

import (
	"crypto/subtle"
	"embed"
	"io/fs"
	"net"
	"net/http"
)

//go:embed web
var webFS embed.FS

const (
	cookieName = "go_proxy_gui"
	// guiHeader must be on every /api/* request. A custom header can't be
	// sent cross-origin without a CORS preflight, which this server never
	// answers, so another web page can't call the API.
	guiHeader = "X-GUI-Request"
)

// server is the GUI's local HTTP server: the embedded web UI plus the JSON
// API in api.go, behind the checks in guard.
type server struct {
	sess  *session
	token string // the launch token, required (as a cookie) on every request
	// allowedHosts are the Host header values this server answers to: its
	// own loopback address, under the names a browser may use for it.
	allowedHosts map[string]bool
}

// newServer serves on addr, the listener's loopback host:port.
func newServer(sess *session, token, addr string) *server {
	_, p, _ := net.SplitHostPort(addr)
	return &server{
		sess:  sess,
		token: token,
		allowedHosts: map[string]bool{
			addr:                             true,
			net.JoinHostPort("127.0.0.1", p): true,
			net.JoinHostPort("localhost", p): true,
			net.JoinHostPort("::1", p):       true,
		},
	}
}

func (s *server) handler() http.Handler {
	mux := http.NewServeMux()
	s.registerAPI(mux)
	static, err := fs.Sub(webFS, "web")
	if err != nil {
		panic(err)
	}
	mux.Handle("GET /", http.FileServer(http.FS(static)))
	return s.guard(mux)
}

// guard enforces the local-server security model (docs/architecture/gui.md):
//   - the Host header must name this server's loopback address, so a
//     DNS-rebinding page can't reach it under another name;
//   - every request needs the launch-token cookie; the launch URL's
//     ?token= sets it and redirects to drop the token from the address bar;
//   - every /api/* request needs the X-GUI-Request header, and a
//     state-changing one an Origin naming this server.
func (s *server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; object-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")

		if !s.allowedHosts[r.Host] {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}

		if tok := r.URL.Query().Get("token"); tok != "" && r.Method == http.MethodGet {
			if !s.validToken(tok) {
				http.Error(w, "invalid launch token: open the URL go-proxy-gui printed", http.StatusUnauthorized)
				return
			}
			http.SetCookie(w, &http.Cookie{
				Name:     cookieName,
				Value:    s.token,
				Path:     "/",
				HttpOnly: true,
				// Lax, not Strict: the OAuth login ends with a redirect
				// chain that starts at the authorization server, and a
				// Strict cookie wouldn't be sent on it. Lax only adds
				// top-level GET navigations, and the API refuses those
				// (no X-GUI-Request header).
				SameSite: http.SameSiteLaxMode,
			})
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}

		c, err := r.Cookie(cookieName)
		if err != nil || !s.validToken(c.Value) {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte("Not authorized. Open the URL go-proxy-gui printed in its terminal (it carries a launch token).\n"))
			return
		}

		if len(r.URL.Path) >= 5 && r.URL.Path[:5] == "/api/" {
			if r.Header.Get(guiHeader) != "1" {
				http.Error(w, "missing "+guiHeader+" header", http.StatusForbidden)
				return
			}
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				if origin := r.Header.Get("Origin"); origin != "http://"+r.Host {
					http.Error(w, "cross-origin request refused", http.StatusForbidden)
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *server) validToken(tok string) bool {
	return subtle.ConstantTimeCompare([]byte(tok), []byte(s.token)) == 1
}
