# codeway-mcp

🌐 **English** | [Português (BR)](README.pt-BR.md)

> Lightweight, resilient single-binary (Go) MCP server manager and gateway, operating exclusively in **Code Mode** with a modern desktop UI.

🌐 **Official Website:** [naskighi.github.io/codeway-mcp](https://naskighi.github.io/codeway-mcp/)

[![CodewayMCP Desktop UI Preview](docs/assets/dashboard-preview-en.jpg)](https://naskighi.github.io/codeway-mcp/)

## ✨ Highlights

- **Code Mode Only:** On-demand tool discovery via `search_tools` and multi-step orchestration inside an isolated JS/TS sandbox (`goja` + `esbuild`) — without bloating the LLM context with hundreds of JSON schemas
- **Multiple Instances:** Register a server once and spawn `N` independent instances (e.g., `sqlserver/db-a`, `sqlserver/db-b`)
- **Lazy Start & Always-On:** Instances start on demand and hibernate after a configurable idle timeout
- **CodewayMCP - Desktop:** Embedded React SPA featuring a Dashboard, Code Mode Playground, Tool Inspector, Profile Matrix, and real-time Logs
- **System Tray (Windows):** Tray icon with context menu to open, restart, or exit
- **Full CLI:** Every feature available from the terminal for automation and scripting
- **AI Extraction:** Parses GitHub READMEs or documentation pages via any OpenAI-compatible API and generates the server configuration automatically

## 📦 Build

```bash
# Prerequisites: Go 1.22+ and Node 18+
cd web && npm install && npm run build && cd ..
# CLI (console)
CGO_ENABLED=0 go build -ldflags="-s -w" -o bin/codeway-mcp.exe ./cmd/codeway-mcp
# Desktop (Windows, no console window)
CGO_ENABLED=0 go build -ldflags="-s -w -H windowsgui" -o bin/codeway-mcp-desktop.exe ./cmd/codeway-mcp-desktop
```

The frontend build (React + CodeMirror 6) outputs to `internal/webui/dist/`, which is embedded into the Go binary via `//go:embed`.

### Binaries

| File | Type | Usage |
|---|---|---|
| `codeway-mcp-desktop.exe` | GUI (no console) | Double-click to launch the daemon, tray icon, and desktop window |
| `codeway-mcp.exe` | CLI (console) | All terminal commands (`serve`, `server`, `profile`, ...) |

### Icon

The icon lives in `assets/icon.png` (source) and `assets/icon.ico` (multi-size, 16–256 px).
The Windows Explorer icon comes from `rsrc_windows_amd64.syso` in each `cmd/*`, generated with
[go-winres](https://github.com/tc-hib/go-winres) from `cmd/*/winres/winres.json`:

```bash
go install github.com/tc-hib/go-winres@latest
cd cmd/codeway-mcp-desktop && go-winres make --arch amd64
```

The tray icon is embedded from `internal/desktop/icon.ico` (`systray` requires `.ico` on Windows).

## 🚀 Quick Start

### Desktop (Windows)

Double-click `codeway-mcp-desktop.exe` (or run `codeway-mcp.exe desktop` in a terminal).

It opens the CodewayMCP - Desktop UI in Edge app mode and adds a System Tray icon.
Since the GUI binary has no console, diagnostics are written to `%APPDATA%\codeway-mcp\logs\desktop.log`.

### Headless (Linux/Windows)

```bash
./bin/codeway-mcp.exe serve
# Code Mode Gateway: http://127.0.0.1:3847/mcp/<profile>
# Admin API / UI:    http://127.0.0.1:3848/
```

### Add Server from URL (AI)

```bash
# Configure the AI API (one-time)
./bin/codeway-mcp.exe ai config --base-url https://api.openai.com/v1 --api-key sk-... --model gpt-4o-mini

# Extract server config from a GitHub README
./bin/codeway-mcp.exe server add-url https://github.com/modelcontextprotocol/servers/tree/main/src/postgres

# Or dry-run to inspect the extracted JSON only
./bin/codeway-mcp.exe server add-url https://github.com/... --dry-run
```

### Connect an MCP Client

```bash
# Generate a JSON snippet for clients like Claude Desktop, Cursor, etc.
./bin/codeway-mcp.exe profile snippet default
```

Output:
```json
{
  "mcpServers": {
    "manager-default": {
      "type": "streamable-http",
      "url": "http://127.0.0.1:3847/mcp/default"
    }
  }
}
```

## 🖥️ Desktop UI

The CodewayMCP - Desktop interface includes:

- **Dashboard:** KPIs, per-server call charts, and recent activity
- **Servers & Instances:** Master-detail list, config editor, multiple instances, direct Run Tool
- **Profiles & Bindings:** Server×profile checkbox matrix, one-click connection snippet
- **Code Mode Playground:** Tool search, JS/TS editor with CodeMirror 6, sandbox execution with traces
- **Logs & Sessions:** Real-time SSE stream with profile/server/type filters
- **Runtimes & Settings:** PATH executable diagnostics, AI configuration, encrypted backup/restore

## 📋 CLI Commands

```
codeway-mcp serve              # Headless daemon
codeway-mcp desktop            # Desktop + System Tray (Windows)
codeway-mcp status             # Daemon and instance status

codeway-mcp server list        # List servers
codeway-mcp server add <name>  # Register a server manually
codeway-mcp server add-url <url>  # Extract config from URL via AI
codeway-mcp server import --file <json>  # Import flexible JSON
codeway-mcp server start|stop|refresh <name> [instance]
codeway-mcp server inspect <name> [instance]  # Catalog + TS signatures
codeway-mcp server run-tool <server> <tool> --args '{...}'

codeway-mcp instance add <server> <instance>
codeway-mcp instance remove <server> <instance>

codeway-mcp profile list
codeway-mcp profile create <name> --server srv1 --server srv2/inst
codeway-mcp profile delete <name>
codeway-mcp profile snippet <name>

codeway-mcp ai show
codeway-mcp ai config --base-url ... --api-key ... --model ...

codeway-mcp search [query] --profile <name>
codeway-mcp exec --profile <name> --code "return server.tool({...})"
codeway-mcp logs --follow --profile <name>

codeway-mcp config export
codeway-mcp config import --file backup.json

codeway-mcp connect --profile <name>  # stdio <-> HTTP Gateway bridge

codeway-mcp version            # Current version
codeway-mcp update check       # Check for new release on GitHub Releases
codeway-mcp update apply       # Download and replace binary
```

### Restarting after an update
After updating, restart the process to apply the new version. In **Settings → System → Updates**, clicking **Restart now** restarts CodewayMCP without closing the window (the UI reconnects and reloads automatically). **Restart servers** restarts only the MCP instances. Equivalent endpoint: `POST /api/system/self-restart`.

- **Desktop / standalone binary (default):** a new copy of the executable starts in the background, waits for ports to be released, and takes over from the old process.
- **Docker / systemd:** the process exits and the supervisor restarts it (detected via `/.dockerenv` or `INVOCATION_ID`). Use a restart policy (`restart: unless-stopped`, `Restart=always`).
- To force a mode, set `CODEWAY_RESTART_MODE=respawn` or `CODEWAY_RESTART_MODE=exit`.

## 🔐 Secrets in Vaults (Infisical & others)

Instead of storing tokens in `servers.json`, use **references** in `env`, `args`, `headers`, and `url`:

| Syntax | Source |
| :--- | :--- |
| `${VAR}` | Process environment variable (empty if unset) |
| `${infisical:/folder/KEY}` | `infisical` vault, provider default environment |
| `${infisical:dev@/folder/KEY}` | `infisical` vault, `dev` environment |

`${VAR}` resolves **only** from the process environment; only `${provider:...}` queries a vault. An unresolvable vault reference (missing provider, missing secret, unreachable vault) **prevents the instance from starting** and surfaces in its status instead of booting with an empty value.

### Configure a provider
In **Settings → Security & Vaults** (or in `settings.json`, under `secretProviders`):

```json
{
  "secretProviders": {
    "infisical": {
      "type": "infisical",
      "siteUrl": "https://secrets.example.com",
      "projectId": "<project-id>",
      "environment": "prod",
      "clientId": "${INFISICAL_CLIENT_ID}",
      "clientSecret": "${INFISICAL_CLIENT_SECRET}"
    },
    "op": { "type": "exec", "command": "op", "args": ["read", "{ref}"] }
  }
}
```

- The provider **name** is the reference prefix (`${infisical:...}`, `${op:...}`).
- Infisical `clientId`/`clientSecret` accept literal values (masked in the API and UI) or `${VAR}`. Vault references are rejected here to prevent circular lookups.
- `type: "exec"` runs the configured command **without a shell**, substitutes `{ref}` in arguments with the reference, and reads the value from stdout. Works with 1Password (`op`), Bitwarden (`bw`), HashiCorp Vault, Azure CLI, etc., with the same trust boundary as a `stdio` server.
- Resolved values stay in memory only (5-minute cache by default, `cacheTtlSec`). If the vault goes down, the last value read within 1 hour remains valid.
- The AI extraction key (`ai.apiKey`) also supports `${VAR}` and `${provider:...}`.
- References are shown in plain text in the UI and API; literal values are masked.
- To apply an updated secret from the vault, restart the instance after the cache expires.

API: `POST /api/secret-providers/{name}/test` (tests connection) and `GET /api/secret-providers/{name}/keys?path=/folder&env=prod` (lists **key names only**).

---

## 🧭 Explore MCPs (Registries)

The **Explore** screen searches servers from registries compatible with the official [MCP Registry API](https://registry.modelcontextprotocol.io) (v0.1) and adds them to CodewayMCP.

- **Registries:** in **Settings → Registries**. The official registry is preconfigured, and you can add custom or private registries (with headers supporting literals, `${VAR}`, or vault references), enable/disable, and test connections.
- **Search:** shows only the latest version of each server, with type filters (remote, npm, PyPI, Docker) and pagination.
- **Installation:** each server displays its published run methods with the full command previewed before adding.
  - Remote (`streamable-http`/`sse`) → HTTP server with declared headers.
  - npm → `npx -y package@latest` · PyPI → `uvx package@latest` (always latest).
  - Docker → `docker run -i --rm ... image:tag` (uses the tag published in the registry, since many images do not publish `:latest`).
  - Placeholders `{name}` in arguments, headers, and URL become `${NAME}` in the instance Env, ready for a literal, env var, or vault reference.
  - `mcpb` packages and unsupported transports are shown disabled with the reason.

### File Catalogs
In addition to v0.1 registries, you can register a **catalog** ("Catalog" type in Settings → Registries). The format is detected automatically:

- **JSON or YAML with `server.json`:** a list, `{ "servers": [...] }`, or the v0.1 API shape. Generates the same install options as a registry.
- **JSON or YAML with `mcpServers`** (MCP client format, comments allowed): each entry becomes a ready-to-review server.
- **Markdown** ("awesome" lists such as `punkpeye/awesome-mcp-servers`): each `- [name](link) - description` item becomes a server under its section category. Inline `npx`/`uvx`/`docker` commands become install options, and **Add via AI** is always available to parse the item link.
- GitHub links are converted to raw files; a repository link (`github.com/owner/repo`) reads `README.md`.
- Files are fetched once and cached for 10 minutes; search and pagination run locally.

API: `GET /api/registries/{id}/servers?search=&cursor=`, `GET /api/registries/{id}/server?name=&version=latest`, and `POST /api/registries/{id}/test`.

---

## 🏷️ Release

The `.github/workflows/release.yml` workflow publishes a release whenever a `vX.Y.Z` tag is pushed:

```bash
git tag v0.2.3
git push origin v0.2.3
```

It runs tests, builds the frontend and binaries (CLI, Desktop, and Linux) with the tag version,
generates the Inno Setup installer, and creates a GitHub Release with automatic notes.
To rebuild an existing tag, use **Actions → Release → Run workflow** with the tag name.

## 🧪 Tests

```bash
CGO_ENABLED=0 go test -v ./...
```

## 📂 Project Structure

```
cmd/codeway-mcp/         # CLI entrypoint (console)
cmd/codeway-mcp-desktop/ # Desktop entrypoint (GUI, -H windowsgui)
assets/                  # App icon (png/ico)
docs/                    # Static website (GitHub Pages)
installer/               # Inno Setup script (Windows)
internal/
  adminapi/          # REST API + SSE (localhost / controlled LAN)
  aiextract/         # Config extraction via OpenAI-compatible API
  cli/               # Cobra commands
  codemode/          # JS/TS sandbox (goja + esbuild), search_tools, signatures
  config/            # JSON store (servers, profiles, settings) & encrypted backup
  desktop/           # Windows System Tray (getlantern/systray) + Edge --app window
  domain/            # Shared types & secret masking
  gateway/           # HTTP MCP Gateway (Streamable-HTTP)
  httpguard/         # Host/Origin/IP guard for API & UI
  i18n/              # PT-BR / EN localization
  logstore/          # SQLite audit log
  mcpproto/          # MCP client (stdio/SSE/Streamable-HTTP)
  netguard/          # Network/SSRF validation
  oauth/             # OAuth authentication for remote servers
  registry/          # MCP Registry (v0.1) & catalog client
  secrets/           # Vault secret resolution (Infisical / exec)
  selfrestart/       # Process self-restart helper
  supervisor/        # Process lifecycle & lazy start
  updater/           # GitHub Releases update checker & applier
  webui/             # Embedded SPA (//go:embed dist)
web/                 # React + Vite + CodeMirror 6 frontend
prototypes/          # HTML UI prototypes (reference)
test/                # E2E tests
```

## 📄 License

MIT
