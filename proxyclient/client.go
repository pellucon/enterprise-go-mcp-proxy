// Copyright (c) 2026 Enterprise Go MCP Proxy
// SPDX-License-Identifier: MIT

// Package proxyclient is the client side of go-proxy's management surface,
// shared by cli/ and gui/: logging in (via oauthclient), connecting to the
// proxy's MCP endpoint, and every operation the two front ends offer. It
// returns data and never prints; each front end renders results itself.
package proxyclient

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"

	"github.com/pellucon/enterprise-go-mcp-proxy/oauthclient"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// ConnectOptions says how to reach the proxy and how to log in against the
// OAuth authorization server (see oauthclient.LoginOptions).
type ConnectOptions struct {
	Endpoint     string `json:"endpoint"`
	AuthServer   string `json:"authServer"`
	AuthIssuer   string `json:"authIssuer"`
	ClientID     string `json:"clientId"`
	RedirectPort int    `json:"redirectPort"`
	Audience     string `json:"audience"`
	Scope        string `json:"scope"`
	Username     string `json:"username"`
	Password     string `json:"-"`

	// ClientName names the client in dynamic client registration and in
	// the MCP initialize handshake. Default "cli".
	ClientName string `json:"-"`
	// Output, OnAuthorizeURL and SuccessRedirect are passed to
	// oauthclient.LoginOptions as is.
	Output          io.Writer            `json:"-"`
	OnAuthorizeURL  func(authURL string) `json:"-"`
	SuccessRedirect string               `json:"-"`
}

// RegisterFlags registers the connection and login flags the CLI and GUI
// share on fs.
func RegisterFlags(fs *flag.FlagSet) *ConnectOptions {
	o := &ConnectOptions{}
	fs.StringVar(&o.Endpoint, "endpoint", "http://localhost/mcp",
		"Proxy MCP endpoint URL (default targets the k8s deployment's stable LoadBalancer port; "+
			"\":80\" is the default HTTP port so it's omitted from the URL — http://localhost/mcp "+
			"and http://localhost:80/mcp are identical)")
	fs.StringVar(&o.AuthServer, "auth-server", "http://localhost:8102", "Base URL of the OAuth authorization server to log in against")
	fs.StringVar(&o.AuthIssuer, "auth-issuer", "", "The issuer the authorization server's metadata must name, when it differs from -auth-server (a server reached at another address than its issuer). Default: -auth-server")
	fs.StringVar(&o.ClientID, "client-id", "", "Pre-registered OAuth client_id, skipping dynamic client registration")
	fs.IntVar(&o.RedirectPort, "redirect-port", 0, "Fixed local port to bind for the OAuth redirect_uri (0 = ephemeral); only meaningful together with -client-id")
	fs.StringVar(&o.Audience, "audience", "", "OAuth \"audience\" parameter to request (required by Auth0 and similar providers to receive a JWT access token instead of an opaque one; unused by demo-authorization-server)")
	fs.StringVar(&o.Scope, "scope", "", "Space-separated OAuth \"scope\" parameter to request (required by Okta custom authorization servers and similar providers that reject a scope-less request, e.g. \"openid mcp.access\"; empty sends none, which is all demo-authorization-server needs)")
	fs.StringVar(&o.Username, "username", "", "Username for a direct credential login, skipping the browser (must be paired with -password; demo-authorization-server only)")
	fs.StringVar(&o.Password, "password", "", "Password for a direct credential login (see -username)")
	return o
}

// Client is one logged-in MCP session with the proxy.
type Client struct {
	session  *mcp.ClientSession
	endpoint string
}

// New wraps an already-connected session (used by tests).
func New(session *mcp.ClientSession, endpoint string) *Client {
	return &Client{session: session, endpoint: endpoint}
}

// Connect logs in once (browser flow by default, or a direct credential POST
// if Username and Password are both set — see oauthclient.Login) and opens
// one MCP session that attaches the resulting access token as a Bearer
// Authorization header on every outgoing HTTP request.
func Connect(ctx context.Context, o ConnectOptions) (*Client, error) {
	name := o.ClientName
	if name == "" {
		name = "cli"
	}
	resp, err := oauthclient.Login(ctx, oauthclient.LoginOptions{
		AuthServerURL:   o.AuthServer,
		Issuer:          o.AuthIssuer,
		ClientID:        o.ClientID,
		ClientName:      name,
		RedirectPort:    o.RedirectPort,
		Audience:        o.Audience,
		Scope:           o.Scope,
		Username:        o.Username,
		Password:        o.Password,
		Output:          o.Output,
		OnAuthorizeURL:  o.OnAuthorizeURL,
		SuccessRedirect: o.SuccessRedirect,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to log in: %w", err)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: name, Version: "1.0.0"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:   o.Endpoint,
		HTTPClient: &http.Client{Transport: &authRoundTripper{token: resp.AccessToken}},
	}, nil)
	if err != nil {
		return nil, err
	}
	return New(session, o.Endpoint), nil
}

type authRoundTripper struct {
	token string
}

func (a *authRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	cloned := req.Clone(req.Context())
	cloned.Header.Set("Authorization", "Bearer "+a.token)
	return http.DefaultTransport.RoundTrip(cloned)
}

// Endpoint is the proxy MCP endpoint this client is connected to.
func (c *Client) Endpoint() string { return c.endpoint }

// Close closes the MCP session.
func (c *Client) Close() error { return c.session.Close() }
