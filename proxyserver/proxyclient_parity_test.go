// Copyright (c) 2026 Enterprise Go MCP Proxy
// SPDX-License-Identifier: MIT

package proxyserver

import (
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pellucon/enterprise-go-mcp-proxy/proxyclient"
)

// TestProxyclientSectionsMatchAdminTools keeps proxyclient.Sections (which
// drives cli/'s export-*/update-* commands and gui/'s Configuration tabs) in
// sync with the _admin.* tools registerAdminTools registers: adding a
// section here without adding it there (or vice versa) fails this test.
func TestProxyclientSectionsMatchAdminTools(t *testing.T) {
	saved := nativeTools
	t.Cleanup(func() { nativeTools = saved })

	registerAdminTools(mcp.NewServer(&mcp.Implementation{Name: "parity", Version: "1"}, nil))

	registered := map[string]bool{}
	for _, tool := range nativeTools {
		if strings.HasPrefix(tool.Name, "_admin.") {
			registered[tool.Name] = true
		}
	}

	want := map[string]bool{proxyclient.FullConfigTool: true}
	for _, s := range proxyclient.Sections {
		want[s.ExportTool] = true
		want[s.UpdateTool] = true
	}
	for name := range registered {
		if !want[name] {
			t.Errorf("proxyserver registers %s, but proxyclient.Sections has no entry for it (cli/ and gui/ can't reach it)", name)
		}
	}
	for name := range want {
		if !registered[name] {
			t.Errorf("proxyclient expects %s, but proxyserver doesn't register it", name)
		}
	}
}
