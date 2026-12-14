// Copyright (c) 2026 Enterprise Go MCP Proxy
// SPDX-License-Identifier: MIT

package proxyclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// fakeProxy is an in-memory MCP server standing in for go-proxy: it records
// every tool call's arguments and answers with canned results.
type fakeProxy struct {
	mu    sync.Mutex
	calls map[string][]map[string]any
}

func (f *fakeProxy) record(name string, args map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls[name] = append(f.calls[name], args)
}

func (f *fakeProxy) callsTo(name string) []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[name]
}

func text(s string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s}}}
}

// handler registers a raw tool whose result is computed from its arguments.
func (f *fakeProxy) addTool(s *mcp.Server, name string, h func(args map[string]any) *mcp.CallToolResult) {
	s.AddTool(&mcp.Tool{Name: name, InputSchema: map[string]any{"type": "object"}}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var args map[string]any
		if len(req.Params.Arguments) > 0 {
			if err := json.Unmarshal(req.Params.Arguments, &args); err != nil {
				return nil, err
			}
		}
		f.record(name, args)
		return h(args), nil
	})
}

func newTestClient(t *testing.T) (*Client, *fakeProxy) {
	t.Helper()
	ctx := context.Background()
	fake := &fakeProxy{calls: map[string][]map[string]any{}}
	server := mcp.NewServer(&mcp.Implementation{Name: "fake-proxy", Version: "1"}, nil)

	for _, s := range Sections {
		s := s
		fake.addTool(server, s.ExportTool, func(map[string]any) *mcp.CallToolResult {
			return text(fmt.Sprintf(`{"version":3,"config":{"section":%q}}`, s.Name))
		})
		fake.addTool(server, s.UpdateTool, func(args map[string]any) *mcp.CallToolResult {
			if v, _ := args["version"].(float64); v != 3 {
				return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "version mismatch"}}}
			}
			return text("updated to version 4.")
		})
	}
	fake.addTool(server, FullConfigTool, func(map[string]any) *mcp.CallToolResult { return text(`{"selfUrl":"x"}`) })
	fake.addTool(server, FindRelevantToolsTool, func(args map[string]any) *mcp.CallToolResult {
		switch args["task"] {
		case "fail":
			return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "no LLM"}}}
		case "empty":
			return &mcp.CallToolResult{}
		}
		return text(`{"tools":[{"name":"a.b","description":"d","inputSchema":{"type":"object"}}]}`)
	})
	fake.addTool(server, ListEventsTool, func(args map[string]any) *mcp.CallToolResult {
		switch args["cursor"] {
		case nil:
			return text(`{"events":[{"id":1},{"id":2}],"nextCursor":"c2"}`)
		case "c2":
			return text(`{"events":[{"id":3}],"nextCursor":""}`)
		}
		return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "bad cursor"}}}
	})
	fake.addTool(server, LoadEventsTool, func(args map[string]any) *mcp.CallToolResult {
		return text(fmt.Sprintf("loaded %d", len(args["events"].([]any))))
	})

	ct, st := mcp.NewInMemoryTransports()
	ss, err := server.Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close(); ss.Wait() })
	return New(cs, "mem"), fake
}

func TestSectionsTable(t *testing.T) {
	seen := map[string]bool{}
	for _, s := range Sections {
		if seen[s.Name] {
			t.Errorf("duplicate section %q", s.Name)
		}
		seen[s.Name] = true
		tool := strings.ReplaceAll(s.Name, "-", "_")
		if s.ExportTool != "_admin.export_"+tool || s.UpdateTool != "_admin.update_"+tool {
			t.Errorf("section %q has tools %q/%q", s.Name, s.ExportTool, s.UpdateTool)
		}
		if got, ok := SectionByName(s.Name); !ok || got != s {
			t.Errorf("SectionByName(%q) = %v, %v", s.Name, got, ok)
		}
	}
	if _, ok := SectionByName("full-config"); ok {
		t.Error("full-config must not be an updatable section")
	}
}

func TestExportAndUpdateSection(t *testing.T) {
	c, fake := newTestClient(t)
	ctx := context.Background()
	sec, _ := SectionByName("log-level")

	res, err := c.ExportSection(ctx, sec)
	if err != nil || res.IsError {
		t.Fatalf("export: %v %v", err, res)
	}
	if got := ContentText(res.Content); got != `{"version":3,"config":{"section":"log-level"}}` {
		t.Fatalf("export content = %s", got)
	}

	res, err = c.UpdateSection(ctx, sec, map[string]any{"version": 3, "config": map[string]any{"level": "debug"}})
	if err != nil || CheckResult(sec.UpdateTool, res) != nil {
		t.Fatalf("update: %v %v", err, res)
	}
	got := fake.callsTo(sec.UpdateTool)[0]
	if got["config"].(map[string]any)["level"] != "debug" {
		t.Fatalf("update args = %v", got)
	}

	res, err = c.UpdateSection(ctx, sec, map[string]any{"version": 2, "config": map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	var te *ToolError
	if err := CheckResult(sec.UpdateTool, res); !errors.As(err, &te) || !strings.Contains(err.Error(), "version mismatch") {
		t.Fatalf("expected a ToolError for a stale version, got %v", err)
	}
}

func TestFindRelevantTools(t *testing.T) {
	c, _ := newTestClient(t)
	ctx := context.Background()
	tools, err := c.FindRelevantTools(ctx, "anything")
	if err != nil || len(tools) != 1 || tools[0].Name != "a.b" {
		t.Fatalf("got %v, %v", tools, err)
	}
	var te *ToolError
	if _, err := c.FindRelevantTools(ctx, "fail"); !errors.As(err, &te) {
		t.Fatalf("expected a ToolError, got %v", err)
	}
	if _, err := c.FindRelevantTools(ctx, "empty"); err == nil || !strings.Contains(err.Error(), "no content") {
		t.Fatalf("expected a no-content error, got %v", err)
	}
}

func TestListEvents(t *testing.T) {
	c, fake := newTestClient(t)
	ctx := context.Background()
	filter := EventFilter{Type: "alert", Roles: []string{"admin", "ops"}, Tool: "g.*", Limit: 2}

	var ids []string
	total, err := c.ListAllEvents(ctx, filter, func(events []json.RawMessage) {
		for _, e := range events {
			ids = append(ids, string(e))
		}
	})
	if err != nil || total != 3 || len(ids) != 3 {
		t.Fatalf("total=%d ids=%v err=%v", total, ids, err)
	}
	calls := fake.callsTo(ListEventsTool)
	if len(calls) != 2 {
		t.Fatalf("expected 2 pages, got %d", len(calls))
	}
	first := calls[0]
	if first["type"] != "alert" || first["tool"] != "g.*" || first["limit"] != float64(2) || first["cursor"] != nil {
		t.Fatalf("first page args = %v", first)
	}
	if roles := first["roles"].([]any); len(roles) != 2 || roles[0] != "admin" {
		t.Fatalf("roles = %v", roles)
	}
	for _, k := range []string{"subtype", "user", "reason", "toolCallId", "since"} {
		if _, ok := first[k]; ok {
			t.Errorf("empty filter %q was sent", k)
		}
	}
	if calls[1]["cursor"] != "c2" {
		t.Fatalf("second page args = %v", calls[1])
	}

	var te *ToolError
	if _, err := c.ListEventsPage(ctx, EventFilter{}, "bogus"); !errors.As(err, &te) {
		t.Fatalf("expected a ToolError, got %v", err)
	}
}

func TestLoadEventsAndFullConfig(t *testing.T) {
	c, _ := newTestClient(t)
	ctx := context.Background()
	res, err := c.LoadEvents(ctx, []map[string]any{{"id": 1}, {"id": 2}})
	if err != nil || ContentText(res.Content) != "loaded 2" {
		t.Fatalf("load: %v %v", res, err)
	}
	res, err = c.ExportFullConfig(ctx)
	if err != nil || ContentText(res.Content) != `{"selfUrl":"x"}` {
		t.Fatalf("full config: %v %v", res, err)
	}
	tools, err := c.ListTools(ctx)
	if err != nil || len(tools) != 2*len(Sections)+4 {
		t.Fatalf("list tools: %d %v", len(tools), err)
	}
}
