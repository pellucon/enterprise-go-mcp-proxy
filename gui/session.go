// Copyright (c) 2026 Enterprise Go MCP Proxy
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"errors"
	"strings"
	"sync"

	"github.com/pellucon/enterprise-go-mcp-proxy/proxyclient"
)

// Login states reported by GET /api/session.
const (
	statusLoggedOut = "logged-out"
	statusLoggingIn = "logging-in"
	statusLoggedIn  = "logged-in"
	statusError     = "error"
)

// connectFunc logs in and opens the MCP session; proxyclient.Connect in
// production, an in-memory session in tests.
type connectFunc func(ctx context.Context, o proxyclient.ConnectOptions) (*proxyclient.Client, error)

// session holds the GUI's one logged-in proxy session. The access token
// lives only inside the *proxyclient.Client (its HTTP transport): it is
// never sent to the browser.
type session struct {
	connect  connectFunc
	defaults proxyclient.ConnectOptions // from the command-line flags

	mu       sync.Mutex
	status   string
	authURL  string
	errMsg   string
	client   *proxyclient.Client
	endpoint string
	cancel   context.CancelFunc // cancels an in-progress or finished login
	gen      int                // bumped by every login/logout, so a stale login can't overwrite a newer state
}

// sessionView is what GET /api/session returns. Defaults never include the
// password.
type sessionView struct {
	Status   string                     `json:"status"`
	AuthURL  string                     `json:"authUrl,omitempty"`
	Error    string                     `json:"error,omitempty"`
	Endpoint string                     `json:"endpoint,omitempty"`
	Defaults proxyclient.ConnectOptions `json:"defaults"`
	// HasDefaultPassword says a -password flag was given, so the login
	// form may leave the password empty for the default -username.
	HasDefaultPassword bool `json:"hasDefaultPassword"`
}

func newSession(connect connectFunc, defaults proxyclient.ConnectOptions) *session {
	return &session{connect: connect, defaults: defaults, status: statusLoggedOut}
}

func (s *session) view() sessionView {
	s.mu.Lock()
	defer s.mu.Unlock()
	return sessionView{
		Status:             s.status,
		AuthURL:            s.authURL,
		Error:              s.errMsg,
		Endpoint:           s.endpoint,
		Defaults:           s.defaults,
		HasDefaultPassword: s.defaults.Password != "",
	}
}

// login starts a login in the background, replacing any current session.
// The browser flow reports its authorization URL through the session view;
// the UI sends the user there and polls until the status changes.
func (s *session) login(o proxyclient.ConnectOptions) {
	if o.Password == "" && o.Username != "" && o.Username == s.defaults.Username {
		o.Password = s.defaults.Password
	}

	ctx, cancel := context.WithCancel(context.Background())
	s.mu.Lock()
	s.resetLocked()
	s.gen++
	gen := s.gen
	s.status = statusLoggingIn
	s.cancel = cancel
	s.endpoint = o.Endpoint
	s.mu.Unlock()

	o.OnAuthorizeURL = func(u string) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.gen == gen {
			s.authURL = u
		}
	}

	go func() {
		client, err := s.connect(ctx, o)
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.gen != gen {
			// A newer login or a logout replaced this one.
			if client != nil {
				_ = client.Close()
			}
			return
		}
		s.authURL = ""
		if err != nil {
			s.status = statusError
			s.errMsg = err.Error()
			return
		}
		s.status = statusLoggedIn
		s.client = client
	}()
}

// logout drops the current session (or cancels a login in progress).
func (s *session) logout() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.resetLocked()
	s.gen++
	s.status = statusLoggedOut
}

func (s *session) resetLocked() {
	if s.client != nil {
		_ = s.client.Close()
		s.client = nil
	}
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	s.authURL, s.errMsg, s.endpoint = "", "", ""
}

var errNotLoggedIn = errors.New("not logged in")

// current returns the logged-in client.
func (s *session) current() (*proxyclient.Client, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.client == nil {
		return nil, errNotLoggedIn
	}
	return s.client, nil
}

// noteError marks the session logged out when a call failed because the
// proxy no longer accepts its token (expired) or the MCP session ended, so the
// UI asks the user to log in again. Like the CLI, the GUI logs in once per
// session and doesn't refresh tokens.
func (s *session) noteError(c *proxyclient.Client, err error) {
	if err == nil || !sessionUnusable(err) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.client != c {
		return
	}
	s.resetLocked()
	s.gen++
	s.status = statusLoggedOut
	s.errMsg = "The proxy rejected the session (" + err.Error() + "). Log in again."
}

func sessionUnusable(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "401") || strings.Contains(msg, "Unauthorized") ||
		strings.Contains(msg, "connection closed") || strings.Contains(msg, "session not found")
}
