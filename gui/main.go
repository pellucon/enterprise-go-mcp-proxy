// Copyright (c) 2026 Enterprise Go MCP Proxy
// SPDX-License-Identifier: MIT

// gui is a local web console for go-proxy with the same features as cli/:
// it serves an embedded single-page UI on a loopback address and drives the
// proxy over MCP through proxyclient, the package cli/ uses too. The OAuth
// login (oauthclient's loopback PKCE flow, the same as the CLI's) and the
// access token stay in this process; the browser only talks to this local
// server. See docs/architecture/gui.md.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"syscall"
	"time"

	"github.com/pellucon/enterprise-go-mcp-proxy/proxyclient"
)

const usage = `gui: a local web console for go-proxy, with the same features as cli.

Usage:
  gui [flags]

gui starts a web server on a loopback address, prints its URL and opens it in
your browser. Log in from the Connection page (the same OAuth login as cli;
with -username/-password it logs in at startup). The URL carries a launch
token: only a browser that opened it can use the console.

Flags:
  -listen string        Loopback address to serve on (default "127.0.0.1:0",
                         an ephemeral port). Must be a loopback IP.
  -no-open              Print the URL but don't open a browser.

Connection and login flags (the same as cli's; they prefill the Connection page):
  -endpoint, -auth-server, -auth-issuer, -client-id, -redirect-port,
  -audience, -scope, -username, -password
  Run "cli -h" for their full descriptions.

Examples:
  gui                                     # k8s deployment, browser login
  gui -username admin -password admin     # demo-authorization-server, logs in at startup
  gui -endpoint http://localhost:8081/mcp # a standalone ./go-proxy
  gui -endpoint https://mcp.acme.com/mcp -auth-server https://acme.okta.com/oauth2/default \
    -client-id 0oa1b2c3d4 -redirect-port 8765 -scope "openid mcp.access"
`

func main() {
	fs := flag.NewFlagSet("gui", flag.ExitOnError)
	fs.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	opts := proxyclient.RegisterFlags(fs)
	listen := fs.String("listen", "127.0.0.1:0", "Loopback address to serve the console on")
	noOpen := fs.Bool("no-open", false, "Print the console URL without opening a browser")
	_ = fs.Parse(os.Args[1:])
	if fs.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "gui takes no commands (got %q); run cli for one-shot commands\n", fs.Args())
		os.Exit(2)
	}

	if err := run(*opts, *listen, !*noOpen); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}

func run(opts proxyclient.ConnectOptions, listen string, openBrowser bool) error {
	ln, err := listenLoopback(listen)
	if err != nil {
		return err
	}
	addr := ln.Addr().String()

	token, err := randomToken()
	if err != nil {
		return err
	}
	sess := newSession(proxyclient.Connect, opts)
	srv := &http.Server{
		Handler:           newServer(sess, token, addr).handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	launchURL := fmt.Sprintf("http://%s/?token=%s", addr, token)
	fmt.Printf("go-proxy GUI is running. Open:\n\n  %s\n\nPress Ctrl-C to stop.\n", launchURL)
	if openBrowser {
		if err := openURL(launchURL); err != nil {
			fmt.Fprintf(os.Stderr, "Could not open a browser (%v); open the URL above yourself.\n", err)
		}
	}

	if opts.Username != "" && opts.Password != "" {
		opts.ClientName = "gui"
		sess.login(opts)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	errCh := make(chan error, 1)
	go func() { errCh <- srv.Serve(ln) }()
	select {
	case err := <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
	}
	sess.logout()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}

// listenLoopback listens on addr, refusing anything but a loopback IP: the
// console's only protection against other hosts is not being reachable.
func listenLoopback(addr string) (net.Listener, error) {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, fmt.Errorf("invalid -listen %q: %w", addr, err)
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return nil, fmt.Errorf("-listen %q: the host must be a loopback IP such as 127.0.0.1", addr)
	}
	return net.Listen("tcp", addr)
}

func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func openURL(u string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", u)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", u)
	default:
		cmd = exec.Command("xdg-open", u)
	}
	return cmd.Start()
}
