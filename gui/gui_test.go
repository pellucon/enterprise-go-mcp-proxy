// Copyright (c) 2026 Enterprise Go MCP Proxy
// SPDX-License-Identifier: MIT

package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pellucon/enterprise-go-mcp-proxy/proxyclient"
)

const (
	testToken = "test-launch-token"
	testAddr  = "127.0.0.1:5555"
)

// fakeProxy is an in-memory stand-in for go-proxy's MCP endpoint. It
// records each tool call's raw arguments.
type fakeProxy struct {
	mu   sync.Mutex
	args map[string][]string
}

func (f *fakeProxy) lastArgs(tool string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	a := f.args[tool]
	if len(a) == 0 {
		return ""
	}
	return a[len(a)-1]
}

func textResult(s string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s}}}
}

func errResult(s string) *mcp.CallToolResult {
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: s}}}
}

func (f *fakeProxy) connect(ctx context.Context, o proxyclient.ConnectOptions) (*proxyclient.Client, error) {
	if o.Username == "bad" {
		return nil, fmt.Errorf("failed to log in: invalid credentials")
	}
	server := mcp.NewServer(&mcp.Implementation{Name: "fake-proxy", Version: "1"}, nil)
	add := func(name string, h func(raw string) *mcp.CallToolResult) {
		server.AddTool(&mcp.Tool{Name: name, InputSchema: map[string]any{"type": "object"}}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			raw := string(req.Params.Arguments)
			f.mu.Lock()
			f.args[name] = append(f.args[name], raw)
			f.mu.Unlock()
			return h(raw), nil
		})
	}
	add("garden.echo", func(raw string) *mcp.CallToolResult {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: raw}}, StructuredContent: map[string]any{"ok": true}}
	})
	for _, s := range proxyclient.Sections {
		s := s
		add(s.ExportTool, func(string) *mcp.CallToolResult {
			return textResult(fmt.Sprintf(`{"version":7,"config":{"name":%q,"big":12345678901234567891}}`, s.Name))
		})
		add(s.UpdateTool, func(raw string) *mcp.CallToolResult {
			if !strings.Contains(raw, `"version":7`) {
				return errResult("version mismatch: current version is 7")
			}
			return textResult(s.Label + " updated to version 8.")
		})
	}
	add(proxyclient.FullConfigTool, func(string) *mcp.CallToolResult { return textResult(`{"selfUrl":"http://x"}`) })
	add(proxyclient.FindRelevantToolsTool, func(string) *mcp.CallToolResult {
		return textResult(`{"tools":[{"name":"garden.echo","inputSchema":{"type":"object"}}]}`)
	})
	add(proxyclient.ListEventsTool, func(raw string) *mcp.CallToolResult {
		if strings.Contains(raw, `"cursor":"c2"`) {
			return textResult(`{"events":[{"type":"alert"}],"nextCursor":""}`)
		}
		return textResult(`{"events":[{"type":"alert"},{"type":"tool-request"}],"nextCursor":"c2"}`)
	})
	add(proxyclient.LoadEventsTool, func(raw string) *mcp.CallToolResult { return textResult("loaded") })

	ct, st := mcp.NewInMemoryTransports()
	if _, err := server.Connect(ctx, st, nil); err != nil {
		return nil, err
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "gui-test", Version: "1"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		return nil, err
	}
	return proxyclient.New(cs, o.Endpoint), nil
}

type testEnv struct {
	t    *testing.T
	h    http.Handler
	fake *fakeProxy
	sess *session
}

func newTestEnv(t *testing.T) *testEnv {
	fake := &fakeProxy{args: map[string][]string{}}
	sess := newSession(fake.connect, proxyclient.ConnectOptions{Endpoint: "mem://proxy", AuthServer: "mem://auth", Username: "admin", Password: "secret"})
	t.Cleanup(sess.logout)
	return &testEnv{t: t, h: newServer(sess, testToken, testAddr).handler(), fake: fake, sess: sess}
}

// do sends an authorized, same-origin request, as the UI does.
func (e *testEnv) do(method, path, body string) *httptest.ResponseRecorder {
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, "http://"+testAddr+path, r)
	req.AddCookie(&http.Cookie{Name: cookieName, Value: testToken})
	req.Header.Set(guiHeader, "1")
	if method != http.MethodGet {
		req.Header.Set("Origin", "http://"+testAddr)
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return rec
}

func (e *testEnv) login() {
	e.t.Helper()
	rec := e.do("POST", "/api/login", `{"endpoint":"mem://proxy","authServer":"mem://auth","username":"admin"}`)
	if rec.Code != http.StatusAccepted {
		e.t.Fatalf("login: %d %s", rec.Code, rec.Body)
	}
	e.waitStatus(statusLoggedIn)
}

func (e *testEnv) waitStatus(want string) sessionView {
	e.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		v := e.sess.view()
		if v.Status == want {
			return v
		}
		if time.Now().After(deadline) {
			e.t.Fatalf("session status %q, want %q (error %q)", v.Status, want, v.Error)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestGuard(t *testing.T) {
	e := newTestEnv(t)
	send := func(method, url string, mutate func(*http.Request)) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, url, nil)
		if mutate != nil {
			mutate(req)
		}
		rec := httptest.NewRecorder()
		e.h.ServeHTTP(rec, req)
		return rec
	}
	authed := func(r *http.Request) {
		r.AddCookie(&http.Cookie{Name: cookieName, Value: testToken})
		r.Header.Set(guiHeader, "1")
	}

	cases := []struct {
		name   string
		method string
		url    string
		mutate func(*http.Request)
		want   int
	}{
		{"foreign host (DNS rebinding)", "GET", "http://evil.example:5555/api/session", authed, http.StatusForbidden},
		{"no cookie, static", "GET", "http://" + testAddr + "/", nil, http.StatusUnauthorized},
		{"no cookie, api", "GET", "http://" + testAddr + "/api/session", func(r *http.Request) { r.Header.Set(guiHeader, "1") }, http.StatusUnauthorized},
		{"wrong cookie", "GET", "http://" + testAddr + "/api/session", func(r *http.Request) {
			r.AddCookie(&http.Cookie{Name: cookieName, Value: "nope"})
			r.Header.Set(guiHeader, "1")
		}, http.StatusUnauthorized},
		{"bad launch token", "GET", "http://" + testAddr + "/?token=nope", nil, http.StatusUnauthorized},
		{"api without X-GUI-Request", "GET", "http://" + testAddr + "/api/session", func(r *http.Request) {
			r.AddCookie(&http.Cookie{Name: cookieName, Value: testToken})
		}, http.StatusForbidden},
		{"post without Origin", "POST", "http://" + testAddr + "/api/logout", authed, http.StatusForbidden},
		{"post from another origin", "POST", "http://" + testAddr + "/api/logout", func(r *http.Request) {
			authed(r)
			r.Header.Set("Origin", "http://evil.example")
		}, http.StatusForbidden},
		{"authorized api", "GET", "http://" + testAddr + "/api/session", authed, http.StatusOK},
		{"authorized static", "GET", "http://" + testAddr + "/", authed, http.StatusOK},
		{"localhost alias", "GET", "http://localhost:5555/api/session", authed, http.StatusOK},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := send(c.method, c.url, c.mutate)
			if rec.Code != c.want {
				t.Fatalf("got %d, want %d: %s", rec.Code, c.want, rec.Body)
			}
			if rec.Header().Get("Content-Security-Policy") == "" || rec.Header().Get("X-Frame-Options") != "DENY" {
				t.Fatalf("missing security headers: %v", rec.Header())
			}
		})
	}

	t.Run("launch token sets the cookie and strips itself", func(t *testing.T) {
		rec := send("GET", "http://"+testAddr+"/?token="+testToken, nil)
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/" {
			t.Fatalf("got %d Location=%q", rec.Code, rec.Header().Get("Location"))
		}
		cookies := rec.Result().Cookies()
		if len(cookies) != 1 || cookies[0].Value != testToken || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteLaxMode {
			t.Fatalf("unexpected cookie %+v", cookies)
		}
	})
}

func TestSessionNeverExposesPassword(t *testing.T) {
	e := newTestEnv(t)
	rec := e.do("GET", "/api/session", "")
	if strings.Contains(rec.Body.String(), "secret") {
		t.Fatalf("session view leaks the password: %s", rec.Body)
	}
	var v sessionView
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil || !v.HasDefaultPassword || v.Status != statusLoggedOut {
		t.Fatalf("view = %+v, %v", v, err)
	}
}

func TestNotLoggedIn(t *testing.T) {
	e := newTestEnv(t)
	if rec := e.do("GET", "/api/tools", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("got %d", rec.Code)
	}
}

func TestLoginFailureAndLogout(t *testing.T) {
	e := newTestEnv(t)
	e.do("POST", "/api/login", `{"endpoint":"mem://proxy","authServer":"mem://auth","username":"bad"}`)
	v := e.waitStatus(statusError)
	if !strings.Contains(v.Error, "invalid credentials") {
		t.Fatalf("error = %q", v.Error)
	}
	e.login()
	if rec := e.do("POST", "/api/logout", "{}"); rec.Code != http.StatusOK {
		t.Fatalf("logout: %d", rec.Code)
	}
	if rec := e.do("GET", "/api/tools", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("after logout: %d", rec.Code)
	}
	if rec := e.do("POST", "/api/login", `{"endpoint":""}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("login without endpoint: %d", rec.Code)
	}
}

func TestAPI(t *testing.T) {
	e := newTestEnv(t)
	e.login()

	t.Run("list tools", func(t *testing.T) {
		rec := e.do("GET", "/api/tools", "")
		var tools []mcp.Tool
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &tools) != nil || len(tools) == 0 {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
	})
	t.Run("call tool forwards arguments byte for byte", func(t *testing.T) {
		rec := e.do("POST", "/api/tools/call", `{"name":"garden.echo","arguments":{"n":12345678901234567891}}`)
		if rec.Code != 200 {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		if got := e.fake.lastArgs("garden.echo"); !strings.Contains(got, "12345678901234567891") {
			t.Fatalf("backend got %s", got)
		}
		if !strings.Contains(rec.Body.String(), `"structuredContent"`) {
			t.Fatalf("no structured content: %s", rec.Body)
		}
	})
	t.Run("call tool rejects non-object arguments", func(t *testing.T) {
		if rec := e.do("POST", "/api/tools/call", `{"name":"garden.echo","arguments":[1]}`); rec.Code != http.StatusBadRequest {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
	})
	t.Run("sections", func(t *testing.T) {
		rec := e.do("GET", "/api/config/sections", "")
		var got []proxyclient.Section
		if json.Unmarshal(rec.Body.Bytes(), &got) != nil || len(got) != len(proxyclient.Sections) {
			t.Fatalf("%s", rec.Body)
		}
	})
	t.Run("export keeps numbers exact", func(t *testing.T) {
		rec := e.do("GET", "/api/config/log-level", "")
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), "12345678901234567891") || !strings.Contains(rec.Body.String(), `"version": 7`) {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
	})
	t.Run("update", func(t *testing.T) {
		rec := e.do("PUT", "/api/config/log-level", `{"version":7,"config":{"big":12345678901234567891}}`)
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), "updated to version 8") {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		if got := e.fake.lastArgs("_admin.update_log_level"); !strings.Contains(got, "12345678901234567891") {
			t.Fatalf("backend got %s", got)
		}
	})
	t.Run("stale update shows the tool's error", func(t *testing.T) {
		rec := e.do("PUT", "/api/config/log-level", `{"version":6,"config":{}}`)
		var body apiError
		if rec.Code != http.StatusUnprocessableEntity || json.Unmarshal(rec.Body.Bytes(), &body) != nil || !strings.Contains(body.ToolOutput, "version mismatch") {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
	})
	t.Run("update needs an envelope", func(t *testing.T) {
		if rec := e.do("PUT", "/api/config/log-level", `{"level":"debug"}`); rec.Code != http.StatusBadRequest {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
	})
	t.Run("unknown section", func(t *testing.T) {
		if rec := e.do("GET", "/api/config/nope", ""); rec.Code != http.StatusBadRequest {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
	})
	t.Run("full config", func(t *testing.T) {
		rec := e.do("GET", "/api/config/full", "")
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), "selfUrl") {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
	})
	t.Run("find relevant tools", func(t *testing.T) {
		rec := e.do("POST", "/api/find-relevant-tools", `{"task":"echo"}`)
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), "garden.echo") {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
	})
	t.Run("events: filters and paging", func(t *testing.T) {
		rec := e.do("GET", "/api/events?type=alert&roles=admin,%20ops&limit=2", "")
		var page proxyclient.EventPage
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &page) != nil || len(page.Events) != 2 || page.NextCursor != "c2" {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		if got := e.fake.lastArgs(proxyclient.ListEventsTool); !strings.Contains(got, `"roles":["admin","ops"]`) || !strings.Contains(got, `"limit":2`) {
			t.Fatalf("backend got %s", got)
		}
		rec = e.do("GET", "/api/events?cursor=c2", "")
		if json.Unmarshal(rec.Body.Bytes(), &page) != nil || len(page.Events) != 1 || page.NextCursor != "" {
			t.Fatalf("%s", rec.Body)
		}
		if rec := e.do("GET", "/api/events?limit=x", ""); rec.Code != http.StatusBadRequest {
			t.Fatalf("bad limit: %d", rec.Code)
		}
	})
	t.Run("load events", func(t *testing.T) {
		rec := e.do("POST", "/api/events/load", `[{"type":"alert"},{"type":"alert"}]`)
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"loaded": 2`) {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		if rec := e.do("POST", "/api/events/load", `{"not":"an array"}`); rec.Code != http.StatusBadRequest {
			t.Fatalf("non-array: %d", rec.Code)
		}
	})
}

// TestAPIRoutesCoverCLI checks that every command in the CLI's help text has
// a GUI API route, so a new CLI command can't be added without one.
func TestAPIRoutesCoverCLI(t *testing.T) {
	f, err := os.Open("../cli/main.go")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	sectionCmds := map[string]string{}
	for _, s := range proxyclient.Sections {
		sectionCmds["export-"+s.Name] = "export-<section>"
		sectionCmds["update-"+s.Name] = "update-<section>"
	}

	var commands []string
	inCommands := false
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		switch {
		case line == "Commands:":
			inCommands = true
		case inCommands && strings.TrimSpace(line) == "":
			inCommands = false
		case inCommands && strings.HasPrefix(line, "  ") && !strings.HasPrefix(line, "   "):
			commands = append(commands, strings.Fields(line)[0])
		}
	}
	if len(commands) < 10 {
		t.Fatalf("parsed only %d commands from cli/main.go's help text: %v", len(commands), commands)
	}

	mux := http.NewServeMux()
	(&server{sess: newSession(nil, proxyclient.ConnectOptions{})}).registerAPI(mux)
	for _, cmd := range commands {
		key := cmd
		if k, ok := sectionCmds[cmd]; ok {
			key = k
		}
		pattern, ok := apiRoutes[key]
		if !ok {
			t.Errorf("CLI command %q has no GUI API route in apiRoutes", cmd)
			continue
		}
		method, path, _ := strings.Cut(pattern, " ")
		path = strings.ReplaceAll(path, "{section}", "log-level")
		req := httptest.NewRequest(method, path, nil)
		if _, matched := mux.Handler(req); matched != pattern {
			t.Errorf("route %q for %q is not registered (matched %q)", pattern, cmd, matched)
		}
	}
}
