// Copyright (c) 2026 Enterprise Go MCP Proxy
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/chzyer/readline"

	"github.com/pellucon/enterprise-go-mcp-proxy/proxyclient"
)

// tokenize is a small, quote-aware whitespace splitter — enough to let a
// REPL line's values contain spaces (e.g. -name "Alice Smith") without
// pulling in a full shell-parsing dependency. No escape-sequence support
// beyond that; good enough for this CLI's own flag values.
//
// A '"' only opens/closes quoting when it starts a fresh token (i.e. no
// characters have been accumulated for the current token yet) or when
// already inside an open quote (closing it) — it's treated as an ordinary
// literal character anywhere else. This differs from a naive "every quote
// toggles" splitter specifically so a JSON blob typed as a flag value (e.g.
// -args {"limit":10}, -config {"version":1,...}) passes through unscathed:
// such a token starts with '{', not '"', so its embedded quotes are never
// treated as delimiters at all.
func tokenize(line string) ([]string, error) {
	var tokens []string
	var cur strings.Builder
	inQuotes := false
	hasToken := false

	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case c == '"' && (!hasToken || inQuotes):
			inQuotes = !inQuotes
			hasToken = true
		case c == ' ' && !inQuotes:
			if hasToken {
				tokens = append(tokens, cur.String())
				cur.Reset()
				hasToken = false
			}
		default:
			cur.WriteByte(c)
			hasToken = true
		}
	}
	if inQuotes {
		return nil, fmt.Errorf("unterminated quote")
	}
	if hasToken {
		tokens = append(tokens, cur.String())
	}
	return tokens, nil
}

// dispatch handles one already-tokenized command line. Shared by one-shot
// mode and every REPL iteration, so both behave identically: it always
// returns an error rather than exiting the process itself — the caller
// (one-shot main(), or runREPL below) decides whether that's fatal.
func dispatch(ctx context.Context, c *proxyclient.Client, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("no command given (type help for full usage)")
	}
	// export-<section>/update-<section> for every configsync-managed
	// section come from the shared table, so the GUI and CLI can't drift.
	for _, sec := range proxyclient.Sections {
		switch args[0] {
		case "export-" + sec.Name:
			return runExportSection(ctx, c, args[0], sec.ExportTool)
		case "update-" + sec.Name:
			return runUpdateSection(ctx, c, args[0], sec.UpdateTool, args[1:])
		}
	}
	switch args[0] {
	case "help", "-h", "--help":
		fmt.Print(topLevelUsage)
		return nil
	case "list-tools":
		return runListTools(ctx, c, args[1:])
	case "list-prompts":
		return runListPrompts(ctx, c, args[1:])
	case "list-resources":
		return runListResources(ctx, c, args[1:])
	case "call-tool":
		return runCallTool(ctx, c, args[1:])
	case "get-prompt":
		return runGetPrompt(ctx, c, args[1:])
	case "read-resource":
		return runReadResource(ctx, c, args[1:])
	case "export-full-config":
		return runExportSection(ctx, c, "export-full-config", "_admin.export_full_config")
	case "find-relevant-tools":
		return runFindRelevantTools(ctx, c, args[1:])
	case "list-events":
		return runListEvents(ctx, c, args[1:])
	case "load-events":
		return runLoadEvents(ctx, c, args[1:])
	default:
		return fmt.Errorf("unknown command: %s (type help for full usage)", args[0])
	}
}

// runREPL is the CLI's interactive mode: authenticate once (already done by
// the time this is called), then read one command per line until
// exit/quit/EOF. Reads via github.com/chzyer/readline rather than a plain
// bufio.Scanner specifically for its line-editing/history: up/down arrow
// recalls previously entered commands within the same session (in-memory
// only — never persisted to disk, so history doesn't survive past
// exit/quit).
func runREPL(ctx context.Context, c *proxyclient.Client) {
	fmt.Println("cli — logged in.")
	fmt.Println(`Type help for the full usage text, or exit/quit to leave.`)

	rl, err := readline.New("> ")
	if err != nil {
		fatal(fmt.Errorf("failed to initialize the interactive prompt: %w", err))
	}
	defer rl.Close()

	for {
		line, err := rl.Readline()
		if err != nil {
			if errors.Is(err, readline.ErrInterrupt) {
				continue
			}
			return // io.EOF (Ctrl-D) or any other read failure
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if line == "exit" || line == "quit" {
			return
		}
		tokens, err := tokenize(line)
		if err != nil {
			fmt.Fprintln(os.Stderr, "Error:", err)
			continue
		}
		if err := dispatch(ctx, c, tokens); err != nil {
			fmt.Fprintln(os.Stderr, "Error:", err)
		}
	}
}
