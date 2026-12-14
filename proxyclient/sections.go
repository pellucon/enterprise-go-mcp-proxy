// Copyright (c) 2026 Enterprise Go MCP Proxy
// SPDX-License-Identifier: MIT

package proxyclient

// Section is one configsync-managed config section with an
// _admin.export_<tool>/_admin.update_<tool> pair (proxyserver/admin_tools.go).
// Sections drives both cli/'s export-<Name>/update-<Name> commands and gui/'s
// Configuration tabs, so adding a section here adds it to both front ends.
type Section struct {
	// Name is the hyphenated name the CLI commands use, e.g.
	// "role-permissions" for export-role-permissions; gui/ uses it in its
	// /api/config/{name} routes.
	Name string `json:"name"`
	// Label is a human-readable title.
	Label string `json:"label"`
	// ExportTool and UpdateTool are the namespaced _admin.* tool names.
	ExportTool string `json:"exportTool"`
	UpdateTool string `json:"updateTool"`
}

// FullConfigTool exports every section as one proxy-server.cfg-shaped
// document; it has no update counterpart.
const FullConfigTool = "_admin.export_full_config"

func section(name, tool, label string) Section {
	return Section{Name: name, Label: label, ExportTool: "_admin.export_" + tool, UpdateTool: "_admin.update_" + tool}
}

// Sections lists every configsync-managed section, in the order the CLI's
// help text and the GUI present them. proxyserver's
// TestProxyclientSectionsMatchAdminTools keeps it in sync with the tools
// registerAdminTools registers.
var Sections = []Section{
	section("role-permissions", "role_permissions", "Role permissions"),
	section("orchestration", "orchestration", "Orchestration"),
	section("discovery", "discovery", "Discovery"),
	section("event-dictionary", "event_dictionary", "Event dictionary"),
	section("declarative-guardrails", "declarative_guardrails", "Declarative guardrails"),
	section("event-aggregation", "event_aggregation", "Event aggregation"),
	section("rate-limiting", "rate_limiting", "Rate limiting"),
	section("log-level", "log_level", "Log level"),
}

// SectionByName returns the section with the given hyphenated Name.
func SectionByName(name string) (Section, bool) {
	for _, s := range Sections {
		if s.Name == name {
			return s, true
		}
	}
	return Section{}, false
}
