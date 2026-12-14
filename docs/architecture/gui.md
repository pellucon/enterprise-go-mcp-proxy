# Management GUI (`gui/`, `proxyclient/`)

`gui` is a local web console with the same features as `cli`. Run it with `./scripts/gui.sh [flags]` (or `bin/gui`, which `./scripts/build.sh` builds and release deploy-bundles ship). It takes the CLI's connection and login flags (`-endpoint`, `-auth-server`, `-auth-issuer`, `-client-id`, `-redirect-port`, `-audience`, `-scope`, `-username`, `-password`) plus its own:
- `-listen`: a loopback address, default `127.0.0.1:0`.
- `-no-open`: don't launch a browser.

It prints its URL, which carries a launch token, and opens it in a browser.

## Shape

```
browser ──(HTTP, loopback only)──> gui process ──(MCP Streamable HTTP + Bearer)──> go-proxy /mcp
  gui/web (embedded,                gui/server.go: guard, static files
  vanilla JS, no build)             gui/api.go:    JSON API, one route per CLI command
                                    gui/session.go: login state, the *proxyclient.Client
```

- **The proxy, auth server, ingress, NetworkPolicies and Okta app are unchanged.** The GUI is an ordinary MCP client of the proxy, exactly like the CLI. It is not served by go-proxy.
- **The login runs in the `gui` process** (`oauthclient.Login`, the CLI's loopback PKCE flow).
  - The access token stays inside `proxyclient.Client`'s HTTP transport, and the browser never receives it.
  - For the browser flow, `oauthclient.LoginOptions.OnAuthorizeURL` hands the authorization URL to the session.
  - The Connection page sends the same tab there.
  - `SuccessRedirect` makes the loopback `/callback` redirect back to `/#/connection` once the code arrives.
  - The same Okta "Native Application" (loopback redirect, §3.5 of the enterprise guide) works for both the CLI and the GUI.
- **Like the CLI, it logs in once and doesn't refresh tokens.**
  - Suppose a call fails because the proxy no longer accepts the session (401 or a closed session). `session.noteError` then drops the session, and the UI asks the user to log in again.
  - With `-username`/`-password`, it logs in at startup.
- **The frontend is plain HTML, CSS and ES modules under `gui/web/`**, embedded with `//go:embed`.
  - There is no npm or Node step, so `go build` builds everything.
  - The Makefile's `EXTRA_DEPS_gui` lists `gui/web/*`, since `go list -deps` doesn't see embedded files.
  - Everything is built with `createElement`/`textContent` (`ui.js`'s `h`), never `innerHTML`.

## `proxyclient`: the code both front ends share

`proxyclient` is importable, unlike `cli/`, which is `package main`. It contains:
- `ConnectOptions`, `RegisterFlags` and `Connect` (login plus an MCP session with a Bearer round tripper).
- One `Client` method per operation: `ListTools`, `CallTool`, `ExportSection`, `UpdateSection`, `FindRelevantTools`, `ListEventsPage`, `ListAllEvents`, `LoadEvents`, and the rest.
- `ToolError` for `IsError` results.
- The `Sections` table.

`cli/` keeps its flag parsing and printing, and calls `proxyclient` for everything else.

**`proxyclient.Sections` is the single list of configsync-managed sections.**
- It drives both the CLI's `export-<name>`/`update-<name>` commands (`cli/repl.go`'s `dispatch`) and the GUI's Configuration tabs.
- `proxyserver`'s `TestProxyclientSectionsMatchAdminTools` fails when it and `registerAdminTools` disagree.
- **Adding a section means adding its entry there.** That one entry is its CLI export/update pair and its GUI tab.

## Local-server security

The console can do anything its logged-in user can do on the proxy, so the local server must be usable only by the browser that opened its launch URL. `server.guard` enforces the following on every request:

1. **Loopback only.**
   - `-listen` must be a loopback IP, so other hosts can't reach the console.
   - The `Host` header must name the server's own address (`127.0.0.1:<port>`, `localhost:<port>`, `[::1]:<port>`). This defeats DNS rebinding: a page on an attacker's domain that resolves to 127.0.0.1 still sends its own `Host`.
2. **Launch token.**
   - A 32-byte random token, created per process, is in the printed URL.
   - `GET /?token=…` exchanges it for an `HttpOnly` cookie and redirects to `/`, dropping the token from the address bar.
   - Every request, static files included, needs that cookie. The cookie is `SameSite=Lax`, not `Strict`: the OAuth login returns through a redirect chain that starts on the authorization server, and a `Strict` cookie wouldn't be sent on it.
   - The token stays valid for the process lifetime, so the URL can be reopened.
3. **`X-GUI-Request: 1` on every `/api/*` request.** A custom header can't be sent cross-origin without a CORS preflight, which the server never answers. So no other page can call the API, even with the cookie that `Lax` sends on top-level GET navigations.
4. **`Origin` must equal `http://<Host>`** on every state-changing `/api/*` request.
5. **Response headers:**
   - `Content-Security-Policy: default-src 'self'; script-src 'self'; …; frame-ancestors 'none'` (no inline script or style)
   - `X-Frame-Options: DENY`
   - `X-Content-Type-Options: nosniff`
   - `Referrer-Policy: no-referrer`
   - `Cache-Control: no-store`
6. **Password handling.** The `-password` flag's value is never sent to the browser: `sessionView` has `HasDefaultPassword` instead. A login form with an empty password and the flag's username uses the flag's password.

**The GUI enforces no roles.** Admin-only operations (`_admin.*`, events) return the proxy's own refusal, exactly as in the CLI.

## API: one route per CLI command

`gui/api.go`'s `apiRoutes` maps each CLI command to its route. `TestAPIRoutesCoverCLI` parses the command list in `cli/main.go`'s help text and fails when a command has no registered route.

| CLI | Route | Notes |
|---|---|---|
| global flags | `GET /api/session`, `POST /api/login`, `POST /api/logout` | Login runs in the background. The UI polls the session while it's `logging-in`. |
| `list-tools [-schema]` | `GET /api/tools` | Always returns full `mcp.Tool` objects. |
| `list-prompts`, `list-resources` | `GET /api/prompts`, `GET /api/resources` | |
| `call-tool` | `POST /api/tools/call` `{name, arguments}` | Arguments are forwarded byte for byte (numbers aren't rounded). The full `CallToolResult`, `isError` included, is returned. |
| `get-prompt`, `read-resource` | `POST /api/prompts/get`, `POST /api/resources/read` | |
| `export-<s>` | `GET /api/config/{s}` | The envelope as JSON, numbers exact |
| `update-<s>` | `PUT /api/config/{s}` | The body is the envelope. A stale version or failed validation returns 422 with the proxy's message in `toolOutput`. |
| `export-full-config` | `GET /api/config/full` | |
| (section list) | `GET /api/config/sections` | `proxyclient.Sections` |
| `find-relevant-tools` | `POST /api/find-relevant-tools` `{task}` | |
| `list-events` | `GET /api/events?type=…&roles=a,b&limit=…&cursor=…` | One page. The UI's "Load more" / "Load all" buttons follow `nextCursor`. |
| `load-events` | `POST /api/events/load` (JSON array) | The browser reads the chosen file. |

Errors are `{"error": …, "toolOutput": …}` with these statuses:

| Status | Meaning |
|---|---|
| 400 | Bad request |
| 401 | Not logged in |
| 422 | The tool reported `IsError` |
| 502 | The proxy call failed |

## Tests

- `gui/gui_test.go` covers:
  - every guard rule
  - login, failed login and logout
  - every API route against an in-memory MCP server (`mcp.NewInMemoryTransports`), including byte-for-byte argument forwarding and exact numbers in exports
  - CLI coverage (`TestAPIRoutesCoverCLI`)
- `proxyclient/proxyclient_test.go` covers argument mapping, paging and `ToolError`. It uses no fixed ports.
- `oauthclient`'s `TestLoginBrowserHooks` covers `OnAuthorizeURL`/`SuccessRedirect`.
