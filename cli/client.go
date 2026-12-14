// Copyright (c) 2026 Enterprise Go MCP Proxy
// SPDX-License-Identifier: MIT

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/pellucon/enterprise-go-mcp-proxy/proxyclient"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The connection/login flags and the login itself live in proxyclient
// (proxyclient.RegisterFlags, proxyclient.Connect), shared with gui/.

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "Error:", err)
	os.Exit(1)
}

// printContent renders MCP content blocks; text content (the overwhelming
// common case for this repo's sample servers) is printed as plain text,
// anything else falls back to a JSON dump so nothing is silently dropped.
func printContent(content []mcp.Content) {
	for _, c := range content {
		if tc, ok := c.(*mcp.TextContent); ok {
			fmt.Println(tc.Text)
			continue
		}
		raw, err := json.MarshalIndent(c, "", "  ")
		if err != nil {
			fmt.Printf("%v\n", c)
			continue
		}
		fmt.Println(string(raw))
	}
}

// printStructuredContent prints a tool's StructuredContent (the typed Out
// value a mcp.AddTool handler returns) as indented JSON, if the tool set
// one — a no-op for tools with no structured output. Unstructured Content
// (printContent above) is a tool's own free-form text/summary;
// StructuredContent is the actual typed return value, and neither is
// guaranteed to restate the other.
func printStructuredContent(structuredContent any) {
	if structuredContent == nil {
		return
	}
	raw, err := json.MarshalIndent(structuredContent, "", "  ")
	if err != nil {
		fmt.Printf("%v\n", structuredContent)
		return
	}
	fmt.Println(string(raw))
}

// toolErrorOutput prints a *proxyclient.ToolError's tool output and
// reports whether err was one, so a command can return its own
// "(see output above)" error exactly as before.
func toolErrorOutput(err error) bool {
	var te *proxyclient.ToolError
	if errors.As(err, &te) {
		printContent(te.Result.Content)
		return true
	}
	return false
}
