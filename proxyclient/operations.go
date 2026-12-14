// Copyright (c) 2026 Enterprise Go MCP Proxy
// SPDX-License-Identifier: MIT

package proxyclient

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Tool names the shared operations call.
const (
	FindRelevantToolsTool = "proxy_utility.find_relevant_tools"
	ListEventsTool        = "event-aggregator.list_events"
	LoadEventsTool        = "event-aggregator.load_events"
)

// ToolError is returned when a tool call succeeded at the protocol level but
// the tool reported an error (CallToolResult.IsError). Result carries the
// tool's own output, which the caller shows to the user.
type ToolError struct {
	Tool   string
	Result *mcp.CallToolResult
}

func (e *ToolError) Error() string {
	return fmt.Sprintf("%s returned an error: %s", e.Tool, ContentText(e.Result.Content))
}

// CheckResult turns an IsError result into a *ToolError.
func CheckResult(tool string, res *mcp.CallToolResult) error {
	if res != nil && res.IsError {
		return &ToolError{Tool: tool, Result: res}
	}
	return nil
}

// ContentText joins a result's text content blocks with newlines; non-text
// blocks are rendered as JSON so nothing is silently dropped.
func ContentText(content []mcp.Content) string {
	var out string
	for i, c := range content {
		if i > 0 {
			out += "\n"
		}
		if tc, ok := c.(*mcp.TextContent); ok {
			out += tc.Text
			continue
		}
		raw, err := json.Marshal(c)
		if err != nil {
			out += fmt.Sprintf("%v", c)
			continue
		}
		out += string(raw)
	}
	return out
}

// firstText returns a result's first content block as text, for the tools
// whose output is a JSON document in their first text block.
func firstText(tool string, res *mcp.CallToolResult) (string, error) {
	if len(res.Content) == 0 {
		return "", fmt.Errorf("%s returned no content", tool)
	}
	tc, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		return "", fmt.Errorf("expected text content from %s, got %T", tool, res.Content[0])
	}
	return tc.Text, nil
}

// ListTools lists the tools visible to the logged-in user.
func (c *Client) ListTools(ctx context.Context) ([]*mcp.Tool, error) {
	res, err := c.session.ListTools(ctx, &mcp.ListToolsParams{})
	if err != nil {
		return nil, err
	}
	return res.Tools, nil
}

// ListPrompts lists the prompts visible to the logged-in user.
func (c *Client) ListPrompts(ctx context.Context) ([]*mcp.Prompt, error) {
	res, err := c.session.ListPrompts(ctx, &mcp.ListPromptsParams{})
	if err != nil {
		return nil, err
	}
	return res.Prompts, nil
}

// ListResources lists the resources visible to the logged-in user.
func (c *Client) ListResources(ctx context.Context) ([]*mcp.Resource, error) {
	res, err := c.session.ListResources(ctx, &mcp.ListResourcesParams{})
	if err != nil {
		return nil, err
	}
	return res.Resources, nil
}

// CallTool calls a tool. An IsError result is returned as is, not as an
// error: see CheckResult.
func (c *Client) CallTool(ctx context.Context, name string, arguments any) (*mcp.CallToolResult, error) {
	if arguments == nil {
		arguments = map[string]any{}
	}
	return c.session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: arguments})
}

// GetPrompt fetches a prompt.
func (c *Client) GetPrompt(ctx context.Context, name string, arguments map[string]string) (*mcp.GetPromptResult, error) {
	return c.session.GetPrompt(ctx, &mcp.GetPromptParams{Name: name, Arguments: arguments})
}

// ReadResource reads a resource.
func (c *Client) ReadResource(ctx context.Context, uri string) (*mcp.ReadResourceResult, error) {
	return c.session.ReadResource(ctx, &mcp.ReadResourceParams{URI: uri})
}

// ExportSection calls a section's export tool. Its result's text content is
// the {"version":N,"config":{...}} envelope.
func (c *Client) ExportSection(ctx context.Context, s Section) (*mcp.CallToolResult, error) {
	return c.CallTool(ctx, s.ExportTool, map[string]any{})
}

// UpdateSection calls a section's update tool with an envelope, as exported
// by ExportSection. The proxy validates it and rejects a stale version.
func (c *Client) UpdateSection(ctx context.Context, s Section, envelope map[string]any) (*mcp.CallToolResult, error) {
	return c.CallTool(ctx, s.UpdateTool, envelope)
}

// ExportFullConfig calls _admin.export_full_config.
func (c *Client) ExportFullConfig(ctx context.Context) (*mcp.CallToolResult, error) {
	return c.CallTool(ctx, FullConfigTool, map[string]any{})
}

// FindRelevantTools asks proxy_utility.find_relevant_tools which of the
// caller's visible tools are relevant to task. An IsError result is returned
// as a *ToolError.
func (c *Client) FindRelevantTools(ctx context.Context, task string) ([]mcp.Tool, error) {
	res, err := c.CallTool(ctx, FindRelevantToolsTool, map[string]any{"task": task})
	if err != nil {
		return nil, err
	}
	if err := CheckResult(FindRelevantToolsTool, res); err != nil {
		return nil, err
	}
	text, err := firstText("find_relevant_tools", res)
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Tools []mcp.Tool `json:"tools"`
	}
	if err := json.Unmarshal([]byte(text), &parsed); err != nil {
		return nil, fmt.Errorf("failed to parse find_relevant_tools result as a JSON tool list: %w (raw: %s)", err, text)
	}
	return parsed.Tools, nil
}

// EventFilter holds event-aggregator.list_events' filters; all set fields are
// AND'd. Empty fields are not sent.
type EventFilter struct {
	Type       string   `json:"type,omitempty"`
	Subtype    string   `json:"subtype,omitempty"`
	User       string   `json:"user,omitempty"`
	Roles      []string `json:"roles,omitempty"`
	Tool       string   `json:"tool,omitempty"`   // '*' wildcards
	Reason     string   `json:"reason,omitempty"` // '*' wildcards
	ToolCallID string   `json:"toolCallId,omitempty"`
	Since      string   `json:"since,omitempty"` // RFC3339
	// Limit is the number of events per page (list_events' own "limit":
	// default 50, max 500). 0 sends none.
	Limit int `json:"limit,omitempty"`
}

func (f EventFilter) arguments(cursor string) map[string]any {
	args := map[string]any{}
	if f.Type != "" {
		args["type"] = f.Type
	}
	if f.Subtype != "" {
		args["subtype"] = f.Subtype
	}
	if f.User != "" {
		args["user"] = f.User
	}
	if len(f.Roles) > 0 {
		args["roles"] = f.Roles
	}
	if f.Tool != "" {
		args["tool"] = f.Tool
	}
	if f.Reason != "" {
		args["reason"] = f.Reason
	}
	if f.ToolCallID != "" {
		args["toolCallId"] = f.ToolCallID
	}
	if f.Since != "" {
		args["since"] = f.Since
	}
	if f.Limit > 0 {
		args["limit"] = f.Limit
	}
	if cursor != "" {
		args["cursor"] = cursor
	}
	return args
}

// EventPage is one page of list_events results. NextCursor is empty on the
// last page.
type EventPage struct {
	Events     []json.RawMessage `json:"events"`
	NextCursor string            `json:"nextCursor"`
}

// ListEventsPage fetches one page of events, starting at cursor (empty for
// the first page). An IsError result is returned as a *ToolError.
func (c *Client) ListEventsPage(ctx context.Context, f EventFilter, cursor string) (*EventPage, error) {
	res, err := c.CallTool(ctx, ListEventsTool, f.arguments(cursor))
	if err != nil {
		return nil, err
	}
	if err := CheckResult(ListEventsTool, res); err != nil {
		return nil, err
	}
	text, err := firstText("list_events", res)
	if err != nil {
		return nil, err
	}
	var page EventPage
	if err := json.Unmarshal([]byte(text), &page); err != nil {
		return nil, fmt.Errorf("failed to parse list_events result as JSON: %w (raw: %s)", err, text)
	}
	if page.Events == nil {
		page.Events = []json.RawMessage{}
	}
	return &page, nil
}

// ListAllEvents follows nextCursor until every matching event has been
// passed to fn, page by page, and returns the total.
func (c *Client) ListAllEvents(ctx context.Context, f EventFilter, fn func([]json.RawMessage)) (int, error) {
	total := 0
	cursor := ""
	for {
		page, err := c.ListEventsPage(ctx, f, cursor)
		if err != nil {
			return total, err
		}
		fn(page.Events)
		total += len(page.Events)
		if page.NextCursor == "" {
			return total, nil
		}
		cursor = page.NextCursor
	}
}

// LoadEvents replaces event-aggregator's buffer with events. An IsError
// result is returned as is: see CheckResult.
func (c *Client) LoadEvents(ctx context.Context, events []map[string]any) (*mcp.CallToolResult, error) {
	return c.CallTool(ctx, LoadEventsTool, map[string]any{"events": events})
}
