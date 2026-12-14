// Copyright (c) 2026 Enterprise Go MCP Proxy
// SPDX-License-Identifier: MIT

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/pellucon/enterprise-go-mcp-proxy/proxyclient"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Request body limits. Event files can be large; everything else is small.
const (
	maxBody       = 8 << 20
	maxEventsBody = 256 << 20
)

// apiRoutes maps every CLI command to the API route that offers the same
// operation (TestAPIRoutesCoverCLI checks that each route is registered).
// export-<s>/update-<s> come from proxyclient.Sections.
var apiRoutes = map[string]string{
	"list-tools":          "GET /api/tools",
	"list-prompts":        "GET /api/prompts",
	"list-resources":      "GET /api/resources",
	"call-tool":           "POST /api/tools/call",
	"get-prompt":          "POST /api/prompts/get",
	"read-resource":       "POST /api/resources/read",
	"export-<section>":    "GET /api/config/{section}",
	"update-<section>":    "PUT /api/config/{section}",
	"export-full-config":  "GET /api/config/full",
	"find-relevant-tools": "POST /api/find-relevant-tools",
	"list-events":         "GET /api/events",
	"load-events":         "POST /api/events/load",
}

func (s *server) registerAPI(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/session", s.handleSession)
	mux.HandleFunc("POST /api/login", s.handleLogin)
	mux.HandleFunc("POST /api/logout", s.handleLogout)

	mux.HandleFunc(apiRoutes["list-tools"], s.withClient(s.listTools))
	mux.HandleFunc(apiRoutes["list-prompts"], s.withClient(s.listPrompts))
	mux.HandleFunc(apiRoutes["list-resources"], s.withClient(s.listResources))
	mux.HandleFunc(apiRoutes["call-tool"], s.withClient(s.callTool))
	mux.HandleFunc(apiRoutes["get-prompt"], s.withClient(s.getPrompt))
	mux.HandleFunc(apiRoutes["read-resource"], s.withClient(s.readResource))
	mux.HandleFunc("GET /api/config/sections", s.handleSections)
	mux.HandleFunc(apiRoutes["export-<section>"], s.withClient(s.exportSection))
	mux.HandleFunc(apiRoutes["update-<section>"], s.withClient(s.updateSection))
	mux.HandleFunc(apiRoutes["export-full-config"], s.withClient(s.exportFullConfig))
	mux.HandleFunc(apiRoutes["find-relevant-tools"], s.withClient(s.findRelevantTools))
	mux.HandleFunc(apiRoutes["list-events"], s.withClient(s.listEvents))
	mux.HandleFunc(apiRoutes["load-events"], s.withClient(s.loadEvents))
}

// apiError is every error response's body. ToolOutput carries a tool's own
// output when it reported an error (IsError) — the GUI shows it the way the
// CLI prints it before "(see output above)".
type apiError struct {
	Error      string `json:"error"`
	ToolOutput string `json:"toolOutput,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	// Indented, so the config views can show an export's JSON text as is
	// (a json.RawMessage keeps its numbers exactly as the proxy sent them).
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func writeErr(w http.ResponseWriter, status int, err error) {
	body := apiError{Error: err.Error()}
	var te *proxyclient.ToolError
	if errors.As(err, &te) {
		body.Error = te.Tool + " returned an error"
		body.ToolOutput = proxyclient.ContentText(te.Result.Content)
		status = http.StatusUnprocessableEntity
	}
	writeJSON(w, status, body)
}

func readJSON(r *http.Request, limit int64, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, limit))
	dec.UseNumber()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("invalid JSON body: %w", err)
	}
	return nil
}

type clientHandler func(w http.ResponseWriter, r *http.Request, c *proxyclient.Client) error

// withClient runs h with the logged-in client, answering 401 when there is
// none, and turns h's error into a JSON error response (502 for a failed
// proxy call, 422 for a tool-reported error).
func (s *server) withClient(h clientHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := s.sess.current()
		if err != nil {
			writeErr(w, http.StatusUnauthorized, err)
			return
		}
		if err := h(w, r, c); err != nil {
			var bad badRequest
			if errors.As(err, &bad) {
				writeErr(w, http.StatusBadRequest, err)
				return
			}
			s.sess.noteError(c, err)
			writeErr(w, http.StatusBadGateway, err)
		}
	}
}

// badRequest marks an error in the request itself (400), as opposed to a
// failed proxy call.
type badRequest struct{ error }

func badReq(format string, args ...any) error { return badRequest{fmt.Errorf(format, args...)} }

func (s *server) handleSession(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.sess.view())
}

type loginRequest struct {
	proxyclient.ConnectOptions
	Password string `json:"password"`
}

func (s *server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := readJSON(r, maxBody, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	o := req.ConnectOptions
	o.Password = req.Password
	if o.Endpoint == "" || o.AuthServer == "" {
		writeErr(w, http.StatusBadRequest, errors.New("endpoint and authServer are required"))
		return
	}
	o.ClientName = "gui"
	// Send the browser back to the GUI once the authorization server
	// redirects to the loopback callback. r.Host is one of allowedHosts
	// (guard checked it).
	o.SuccessRedirect = "http://" + r.Host + "/#/connection"
	s.sess.login(o)
	writeJSON(w, http.StatusAccepted, s.sess.view())
}

func (s *server) handleLogout(w http.ResponseWriter, r *http.Request) {
	s.sess.logout()
	writeJSON(w, http.StatusOK, s.sess.view())
}

func (s *server) listTools(w http.ResponseWriter, r *http.Request, c *proxyclient.Client) error {
	tools, err := c.ListTools(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, nonNil(tools))
	return nil
}

func (s *server) listPrompts(w http.ResponseWriter, r *http.Request, c *proxyclient.Client) error {
	prompts, err := c.ListPrompts(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, nonNil(prompts))
	return nil
}

func (s *server) listResources(w http.ResponseWriter, r *http.Request, c *proxyclient.Client) error {
	resources, err := c.ListResources(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, nonNil(resources))
	return nil
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// callTool returns the full CallToolResult, IsError included, as call-tool
// prints both content and structured content either way.
func (s *server) callTool(w http.ResponseWriter, r *http.Request, c *proxyclient.Client) error {
	var req struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := readJSON(r, maxBody, &req); err != nil {
		return badRequest{err}
	}
	if req.Name == "" {
		return badReq("name is required")
	}
	// Arguments go to the proxy byte for byte (not decoded into
	// map[string]any), so numbers reach the tool exactly as typed.
	var args any = map[string]any{}
	if len(req.Arguments) > 0 && string(req.Arguments) != "null" {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(req.Arguments, &obj); err != nil {
			return badReq("arguments must be a JSON object: %v", err)
		}
		args = req.Arguments
	}
	res, err := c.CallTool(r.Context(), req.Name, args)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, res)
	return nil
}

func (s *server) getPrompt(w http.ResponseWriter, r *http.Request, c *proxyclient.Client) error {
	var req struct {
		Name      string            `json:"name"`
		Arguments map[string]string `json:"arguments"`
	}
	if err := readJSON(r, maxBody, &req); err != nil {
		return badRequest{err}
	}
	if req.Name == "" {
		return badReq("name is required")
	}
	res, err := c.GetPrompt(r.Context(), req.Name, req.Arguments)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, res)
	return nil
}

func (s *server) readResource(w http.ResponseWriter, r *http.Request, c *proxyclient.Client) error {
	var req struct {
		URI string `json:"uri"`
	}
	if err := readJSON(r, maxBody, &req); err != nil {
		return badRequest{err}
	}
	if req.URI == "" {
		return badReq("uri is required")
	}
	res, err := c.ReadResource(r.Context(), req.URI)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, res)
	return nil
}

func (s *server) handleSections(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, proxyclient.Sections)
}

func sectionFromPath(r *http.Request) (proxyclient.Section, error) {
	sec, ok := proxyclient.SectionByName(r.PathValue("section"))
	if !ok {
		return sec, badReq("unknown config section %q", r.PathValue("section"))
	}
	return sec, nil
}

// jsonResult returns a tool's text output as a JSON document (the export
// tools' envelope, or the full config), or a *ToolError for IsError.
func jsonResult(tool string, res *mcp.CallToolResult) (json.RawMessage, error) {
	if err := proxyclient.CheckResult(tool, res); err != nil {
		return nil, err
	}
	text := proxyclient.ContentText(res.Content)
	if !json.Valid([]byte(text)) {
		return nil, fmt.Errorf("%s did not return JSON: %s", tool, text)
	}
	return json.RawMessage(text), nil
}

func (s *server) exportSection(w http.ResponseWriter, r *http.Request, c *proxyclient.Client) error {
	sec, err := sectionFromPath(r)
	if err != nil {
		return err
	}
	res, err := c.ExportSection(r.Context(), sec)
	if err != nil {
		return err
	}
	doc, err := jsonResult(sec.ExportTool, res)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, doc)
	return nil
}

func (s *server) updateSection(w http.ResponseWriter, r *http.Request, c *proxyclient.Client) error {
	sec, err := sectionFromPath(r)
	if err != nil {
		return err
	}
	// Decoded with UseNumber (readJSON), so numbers in the config are sent
	// on unchanged, as the CLI does with its -config/-file envelope.
	var envelope map[string]any
	if err := readJSON(r, maxBody, &envelope); err != nil {
		return badRequest{err}
	}
	if _, ok := envelope["version"]; !ok {
		return badReq(`the body must be a {"version":N,"config":{...}} envelope, as exported`)
	}
	res, err := c.UpdateSection(r.Context(), sec, envelope)
	if err != nil {
		return err
	}
	if err := proxyclient.CheckResult(sec.UpdateTool, res); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": proxyclient.ContentText(res.Content)})
	return nil
}

func (s *server) exportFullConfig(w http.ResponseWriter, r *http.Request, c *proxyclient.Client) error {
	res, err := c.ExportFullConfig(r.Context())
	if err != nil {
		return err
	}
	doc, err := jsonResult(proxyclient.FullConfigTool, res)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, doc)
	return nil
}

func (s *server) findRelevantTools(w http.ResponseWriter, r *http.Request, c *proxyclient.Client) error {
	var req struct {
		Task string `json:"task"`
	}
	if err := readJSON(r, maxBody, &req); err != nil {
		return badRequest{err}
	}
	if strings.TrimSpace(req.Task) == "" {
		return badReq("task is required")
	}
	tools, err := c.FindRelevantTools(r.Context(), req.Task)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, nonNil(tools))
	return nil
}

// listEvents returns one page; the UI follows nextCursor ("Load more" /
// "Load all") the way the CLI's list-events does.
func (s *server) listEvents(w http.ResponseWriter, r *http.Request, c *proxyclient.Client) error {
	q := r.URL.Query()
	f := proxyclient.EventFilter{
		Type:       q.Get("type"),
		Subtype:    q.Get("subtype"),
		User:       q.Get("user"),
		Tool:       q.Get("tool"),
		Reason:     q.Get("reason"),
		ToolCallID: q.Get("toolCallId"),
		Since:      q.Get("since"),
	}
	if roles := q.Get("roles"); roles != "" {
		for _, role := range strings.Split(roles, ",") {
			if role = strings.TrimSpace(role); role != "" {
				f.Roles = append(f.Roles, role)
			}
		}
	}
	if l := q.Get("limit"); l != "" {
		n, err := strconv.Atoi(l)
		if err != nil || n < 0 {
			return badReq("limit must be a non-negative integer")
		}
		f.Limit = n
	}
	page, err := c.ListEventsPage(r.Context(), f, q.Get("cursor"))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, page)
	return nil
}

func (s *server) loadEvents(w http.ResponseWriter, r *http.Request, c *proxyclient.Client) error {
	var events []map[string]any
	if err := readJSON(r, maxEventsBody, &events); err != nil {
		return badReq("the body must be a JSON array of events: %v", err)
	}
	res, err := c.LoadEvents(r.Context(), events)
	if err != nil {
		return err
	}
	if err := proxyclient.CheckResult(proxyclient.LoadEventsTool, res); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"loaded": len(events), "message": proxyclient.ContentText(res.Content)})
	return nil
}
