#!/usr/bin/env bash

# Copyright (c) 2026 Enterprise Go MCP Proxy
# SPDX-License-Identifier: MIT

# Thin launcher for gui/, the local web console with the same features as
# cli/ (see docs/architecture/gui.md). It takes the same connection and login
# flags as scripts/cli.sh, plus -listen and -no-open; it serves on a loopback
# address, prints the console's URL and opens it in a browser.
#
# Like cli.sh, it prefers the binary ./scripts/build.sh builds (bin/gui) and
# falls back to `go run`. If you're editing gui/ (including gui/web/, which
# is embedded in the binary), rerun ./scripts/build.sh or delete bin/gui.
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$REPO_ROOT"

if [[ -x "bin/gui" ]]; then
  exec bin/gui "$@"
fi
exec go run ./gui "$@"
