# Redpen

Redpen is a self-hosted, headless web-based [Jujutsu (`jj`)](https://jj-vcs.github.io/jj/) code review client with an integrated [Model Context Protocol (MCP)](https://modelcontextprotocol.io/) server. It is designed for remote SSH development workflows: run one always-on `redpen` process on the machine that holds your repositories, browse the `jj` commit log and diffs in your browser, leave inline review comments on any commit, and let AI coding agents such as Antigravity and OpenCode discover, reply to, and resolve those comments over MCP.

Everything is shipped as a single Go binary: the REST API, the Streamable HTTP MCP endpoint, and the embedded Vue 3 frontend.

## Features

- Browse `jj` logs with revset filtering, `change_id`, `commit_id`, bookmarks, and the working-copy `@` indicator.
- View unified or split diffs for any commit, with syntax highlighting.
- Edit or set a commit's title directly from the commit header while preserving its description body.
- Set or remove bookmarks on a commit from the commit header and push named bookmarks to a Git remote.
- Leave inline comments on lines, ranges, files, or whole commits.
- Comments are anchored to both `change_id` and `commit_id`, so they survive amends and rebases.
- Threaded replies with `unresolved` / `resolved` state and live updates over Server-Sent Events.
- Manage registered repositories/workspaces: add, edit display name/path/default revset, and remove them. Removing the last registered workspace for a jj repository deletes its Redpen threads/comments; removing one workspace preserves shared comments. Files and `jj` history on disk are never touched.
- Jujutsu workspace support: register the main checkout and/or linked workspaces created with `jj workspace add`. Comments are shared across registered workspaces of the same underlying jj repository, workspace names are labeled on working-copy commits, and MCP path matching resolves paths inside linked workspaces.
- MCP tools so agents can list repositories and unresolved comments, reply, and resolve threads.
- SQLite persistence (pure Go, WAL mode, no CGO) with both Streamable HTTP and stdio MCP transports.
- Read-only `jj` access: browsing never snapshots or locks the working copy.

## Quick start

Requirements: Go 1.24+, Node.js 24+ and npm (only for building the frontend), and `jj` on `PATH`.

```bash
make install
redpen serve
```

Open <http://127.0.0.1:9991>. Register a repository or linked workspace by entering the absolute path of a local `jj` workspace root in the **Add Repo** dialog, then start reviewing. Use the pencil and trash actions in the repository dropdown to edit or remove a registered workspace.

`make install` builds the Vue frontend (`npm install && npm run build` in `web/`) and runs `go install ./cmd/redpen`, installing `redpen` into `$GOBIN` or `$(go env GOPATH)/bin` (for example, `~/go/bin/redpen`). Make sure that directory is on your `PATH`. If you prefer a local `./bin/redpen` binary instead, run `make build` and execute `./bin/redpen serve`.

### Development

```bash
make dev-backend    # go run ./cmd/redpen serve on 127.0.0.1:9991
make dev-frontend   # Vite dev server on 127.0.0.1:5173, proxies /api to the backend
```

Run the test suite (Go race tests plus the frontend type check):

```bash
make test
```

## Jujutsu workspaces

Redpen treats each registered path as a jj workspace root. If you register multiple workspaces created with `jj workspace add` that point at the same `.jj/repo`, Redpen groups them as one underlying repository:

- Review threads, unresolved counts, and live updates are shared across all registered workspaces of that repository.
- Removing one workspace registration keeps the shared review comments; they are deleted only when the last registered workspace for that repository is removed.
- The commit log labels working-copy commits with their workspace names, so working copies from other workspaces are visible instead of looking like stray empty changes.
- MCP path matching resolves paths inside an unregistered linked workspace (or a subdirectory) back to the registered repository sharing its `.jj/repo`.
- Write operations are serialized against the shared repository, so concurrent writes from different registered workspaces do not race inside Redpen.

## CLI flags and environment variables

Both `redpen serve` and `redpen mcp` accept the same configuration flags. Flags take precedence over environment variables, which take precedence over the defaults.

| Flag | Environment variable | Default | Description |
|------|----------------------|---------|-------------|
| `--addr` | `REDPEN_ADDR` | `127.0.0.1:9991` | HTTP listen address. Defaults to loopback, which is ideal behind a reverse proxy like Caddy or SSH port forwarding. |
| `--db` | `REDPEN_DB_PATH` | `$XDG_DATA_HOME/redpen/redpen.db` (fallback `~/.local/share/redpen/redpen.db`) | SQLite database path. |
| `--jj-bin` | `REDPEN_JJ_BIN` | `jj` | Path or name of the `jj` executable. |

Examples:

```bash
# Redpen listens on 127.0.0.1:9991 by default, ideal behind a reverse proxy
# like Caddy or SSH port forwarding.
redpen serve

# Listen on all interfaces directly (not recommended unless firewalled).
redpen serve --addr 0.0.0.0:9991

# Use a custom database and jj binary.
REDPEN_DB_PATH=/srv/redpen/redpen.db REDPEN_JJ_BIN=/home/me/.local/bin/jj redpen serve
```

## Remote SSH access

By default Redpen listens on loopback (`127.0.0.1:9991`), which is ideal behind a reverse proxy like Caddy or for SSH port forwarding. For remote SSH workflows, forward the port from your local machine:

```bash
ssh -L 9991:127.0.0.1:9991 user@remote-host
```

Then open <http://127.0.0.1:9991> locally. Because the MCP endpoint lives on the same address, agents running on your local machine can also reach `http://127.0.0.1:9991/mcp` through the tunnel.

## Run always-on with systemd (user service)

Create `~/.config/systemd/user/redpen.service`:

```ini
[Unit]
Description=Redpen Jujutsu code review server
After=network.target

[Service]
Type=simple
ExecStart=%h/go/bin/redpen serve --addr 127.0.0.1:9991 --db %h/.local/share/redpen/redpen.db
Environment=PATH=%h/go/bin:%h/.local/bin:/usr/local/bin:/usr/bin:/bin
Restart=on-failure
RestartSec=2

[Install]
WantedBy=default.target
```

Install and start it:

```bash
systemctl --user daemon-reload
systemctl --user enable --now redpen.service
systemctl --user status redpen.service
journalctl --user -u redpen.service -f
```

To keep the service running after you log out, enable lingering once:

```bash
loginctl enable-linger "$USER"
```

## MCP configuration

Redpen exposes four MCP tools:

| Tool | Description |
|------|-------------|
| `list_repositories` | List registered `jj` workspaces/repositories (name, canonical workspace path, shared repo path, workspace name, unresolved count). Accepts an optional `path`; paths inside a registered repository, subdirectory, or linked workspace of a registered repository resolve to the shared repository. |
| `list_unresolved_comments` | List unresolved (or optionally resolved) comment threads with repo, `change_id`, `commit_id`, file path, line range, code snippet, and thread history. |
| `reply_to_comment` | Post an agent reply to a thread, optionally resolving it in the same call. |
| `resolve_comment` | Mark a thread resolved (or reopen it), optionally posting a closing reply. |

### Streamable HTTP (recommended)

Start the server with `redpen serve`, then point the agent at:

```text
http://127.0.0.1:9991/mcp
```

#### Antigravity

Edit `~/.gemini/config/mcp_config.json` and add `"redpen"` under `"mcpServers"`:

```json
{
  "mcpServers": {
    "redpen": {
      "url": "http://127.0.0.1:9991/mcp"
    }
  }
}
```

Start a new Antigravity session (or reload MCP servers via **Additional Options (...) > MCP Servers**) to discover the four `redpen` tools.

#### OpenCode

Edit `~/.config/opencode/opencode.json` (global) or `opencode.json` at the project root and add `"redpen"` under `"mcp"`:

```json
{
  "$schema": "https://opencode.ai/config.json",
  "mcp": {
    "redpen": {
      "type": "remote",
      "url": "http://127.0.0.1:9991/mcp",
      "enabled": true
    }
  }
}
```

Verify with `opencode mcp list` (or restart OpenCode / run `opencode reload`).

### Stdio fallback

If your client cannot reach the HTTP endpoint, run `redpen mcp`. It connects directly to the same SQLite database, so it sees the same comments; WAL mode handles concurrent access with a running `redpen serve`.

#### Antigravity

```json
{
  "mcpServers": {
    "redpen": {
      "command": "redpen",
      "args": ["mcp"]
    }
  }
}
```

To use a non-default database, add an environment entry:

```json
{
  "mcpServers": {
    "redpen": {
      "command": "redpen",
      "args": ["mcp", "--db", "/home/me/.local/share/redpen/redpen.db"]
    }
  }
}
```

#### OpenCode

```json
{
  "$schema": "https://opencode.ai/config.json",
  "mcp": {
    "redpen": {
      "type": "local",
      "command": ["redpen", "mcp"],
      "enabled": true
    }
  }
}
```

> The stdio transport runs in a separate process from `redpen serve`, so it cannot push live Server-Sent Events to the browser. Prefer Streamable HTTP when both are available.

## Repository layout

```text
cmd/redpen/          CLI entrypoint (`serve`, `mcp`)
internal/config/     Flags and environment variables
internal/db/         SQLite store and migrations
internal/jj/         `jj` client and unified diff parser
internal/events/     SSE broker
internal/api/        REST API, SSE stream, SPA serving
internal/mcpserver/  MCP tools and transports
web/                 Vue 3 + TypeScript + Vite frontend (embedded from web/dist)
docs/plan.md         Implementation plan
Makefile             build, test, dev, clean targets
```

## License

No license has been specified for this project yet.
