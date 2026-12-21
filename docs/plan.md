# Redpen — Implementation Plan

**Redpen** is a self-hosted, web-based headless Jujutsu (`jj`) code review client with an integrated Model Context Protocol (MCP) server. It is designed for remote SSH development workflows (e.g., with Antigravity and OpenCode): you run a single always-on `redpen` server on the remote machine, browse `jj` commit logs and diffs in your browser, leave inline code review comments on past commits, and let AI coding agents discover, reply to, and resolve those comments via MCP.

---

## 1. Goals & Non-Goals

### Goals
1. **Always-on single binary**: Go backend that serves both the REST API, the Streamable HTTP MCP endpoint (`/mcp`), and the embedded Vue 3 SPA frontend from one process.
2. **Jujutsu-native semantics**:
   - Browse commit logs with `jj` revset filtering, `change_id`, `commit_id`, bookmarks, working-copy (`@`) indicator, and parent relationships.
   - View the diff of any commit compared to its parent(s) (`jj diff -r <commit_id> --git`).
   - Anchor inline comments to **both `change_id` and `commit_id`** so comments remain linked to a logical change even after `jj` rewrites/amends the commit.
   - Never mutate or lock the working copy during read-only browsing (always pass `--ignore-working-copy --no-pager --color=never`).
3. **Inline & threaded code review**:
   - Comment on specific lines (single-line or line ranges), files, or whole commits.
   - Support threaded replies and `unresolved` / `resolved` states.
   - Live UI updates via Server-Sent Events (SSE) when an AI agent replies or resolves a comment via MCP.
4. **MCP Server for Antigravity & OpenCode**:
   - List registered `jj` repositories (name + canonical path) so agents can match their current working directory.
   - List unresolved code comments with repo, `change_id`, `commit_id`, file path, line range, code snippet, and thread history.
   - Reply to comment threads and resolve/reopen them.
   - Support **both** Streamable HTTP (`/mcp` on the running server) and stdio (`redpen mcp`) transports.
5. **SQLite persistence**: Store repositories, comment threads, and replies in SQLite (pure-Go `modernc.org/sqlite`, WAL mode, no CGO required).

### Non-Goals (v1)
- Mutating `jj` history from the web UI (no rebasing, squashing, editing commits from the browser).
- Multi-user authentication / RBAC (intended for `127.0.0.1` + SSH port forwarding; optional bearer token flag can be added later).
- Git-only repositories without `.jj` (colocated `jj` + `git` repos work natively via `jj`).

---

## 2. Environment & Tech Stack

### Verified Local Toolchain
When running commands in non-interactive shells, ensure these paths are on `PATH`:
- `jj`: `~/.local/bin/jj` (`jj 0.48.0`)
- `go`: `/usr/local/go/bin/go` (`go 1.24.3`)
- `node` / `npm`: `~/.nvm/versions/node/v24.12.0/bin` (Node 24 LTS)

### Backend (Go)
- **Go 1.24+** (`net/http` standard library router with Go 1.22+ method/path patterns — no heavy web framework required).
- **SQLite**: `modernc.org/sqlite` (pure Go, zero CGO) + `database/sql`.
- **IDs**: `github.com/google/uuid` (or ULID) for repo/thread/comment IDs.
- **MCP**: `github.com/modelcontextprotocol/go-sdk/mcp` (official Go MCP SDK) — run `go get github.com/modelcontextprotocol/go-sdk` and inspect exact signatures with `go doc github.com/modelcontextprotocol/go-sdk/mcp` before implementing.
- **Frontend embedding**: `embed.FS` serving `web/dist` when built with production assets (and proxied to Vite in dev mode).

### Frontend (Vue 3)
- **Vue 3** (`<script setup lang="ts">`) + **TypeScript** + **Vite**
- **Styling**: Tailwind CSS v4 (dark-first developer UI, clean monospace diff typography)
- **Syntax Highlighting**: `highlight.js` (lightweight, synchronous, easy to integrate per diff line)
- **Markdown Rendering**: `marked` + `dompurify` (for comment bodies)

---

## 3. Repository Layout

```text
redpen/
├── cmd/
│   └── redpen/
│       └── main.go                 # CLI entrypoint: `redpen serve` and `redpen mcp`
├── internal/
│   ├── config/
│   │   └── config.go               # CLI flags & env vars (addr, db path, jj bin)
│   ├── db/
│   │   ├── db.go                   # SQLite init (WAL, foreign_keys, busy_timeout) & migrations
│   │   ├── schema.sql              # Embedded SQL schema
│   │   ├── repos.go                # Repository CRUD queries
│   │   ├── threads.go              # Comment thread & reply CRUD queries
│   │   └── db_test.go              # SQLite store unit tests
│   ├── jj/
│   │   ├── client.go               # Exec wrapper for `jj` CLI (--no-pager --color=never --ignore-working-copy)
│   │   ├── types.go                # Commit, DiffFile, Hunk, DiffLine structs
│   │   ├── diff_parser.go          # Unified git-diff parser -> structured hunks & line numbers
│   │   ├── diff_parser_test.go     # Unit tests for diff parsing (add/del/rename/binary/empty)
│   │   └── client_test.go          # Integration tests against a temp `jj git init` repo
│   ├── events/
│   │   └── broker.go               # In-memory SSE pub/sub broker for live UI updates
│   ├── api/
│   │   ├── server.go               # HTTP router, middleware (JSON, CORS for dev), static SPA fallback
│   │   ├── repos_handler.go        # /api/v1/repos endpoints
│   │   ├── jj_handler.go           # /api/v1/repos/{repoId}/log, /commits/{commitId}, /diff
│   │   ├── comments_handler.go     # /api/v1/repos/{repoId}/threads, /threads/{id}, /replies
│   │   ├── events_handler.go       # /api/v1/events (SSE)
│   │   └── server_test.go          # HTTP handler tests
│   └── mcpserver/
│       ├── server.go               # MCP server registration (tools) for HTTP & stdio
│       └── server_test.go          # MCP tool unit/integration tests
├── web/
│   ├── index.html
│   ├── package.json
│   ├── tsconfig.json
│   ├── vite.config.ts              # Dev proxy /api -> http://127.0.0.1:9991
│   ├── embed.go                    # //go:embed dist/* (with placeholder/build tag or dist/.gitkeep)
│   └── src/
│       ├── main.ts
│       ├── App.vue
│       ├── api/
│       │   └── client.ts           # Typed fetch wrapper + EventSource helper
│       ├── types/
│       │   └── index.ts            # TS interfaces matching Go API structs
│       ├── composables/
│       │   ├── useRepos.ts
│       │   ├── useCommits.ts
│       │   ├── useThreads.ts
│       │   └── useEvents.ts        # SSE subscription for live comment updates
│       └── components/
│           ├── TopBar.vue          # Repo selector, Add Repo modal trigger, unresolved badge
│           ├── AddRepoModal.vue    # Form to register a server-side JJ repo path
│           ├── CommitList.vue      # Revset input + scrollable JJ log sidebar
│           ├── CommitHeader.vue    # Commit metadata, parents, file summary jump list
│           ├── DiffViewer.vue      # Renders files (unified/split toggle) + inline threads
│           ├── DiffFileCard.vue    # Single file diff with line selection & `+` comment trigger
│           ├── CommentThread.vue   # Inline thread box (messages, reply form, resolve/reopen)
│           ├── CommentComposer.vue # Markdown textarea + submit/cancel
│           └── UnresolvedDrawer.vue# Slide-over list of all unresolved comments in active repo
├── docs/
│   └── plan.md
├── Makefile                        # build, dev, test, frontend-build, lint
├── go.mod
└── go.sum
```

---

## 4. Database Schema (SQLite)

Default DB path: `$XDG_DATA_HOME/redpen/redpen.db` (fallback `~/.local/share/redpen/redpen.db`), overridable via `--db` or `REDPEN_DB_PATH`.

Connection pragmas applied on open:
```sql
PRAGMA journal_mode = WAL;
PRAGMA foreign_keys = ON;
PRAGMA busy_timeout = 5000;
```

### Tables (`internal/db/schema.sql`)

```sql
CREATE TABLE IF NOT EXISTS repositories (
    id              TEXT PRIMARY KEY,
    name            TEXT NOT NULL UNIQUE,
    path            TEXT NOT NULL UNIQUE,
    default_revset  TEXT NOT NULL DEFAULT '',
    created_at      TEXT NOT NULL,
    updated_at      TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS comment_threads (
    id              TEXT PRIMARY KEY,
    repo_id         TEXT NOT NULL REFERENCES repositories(id) ON DELETE CASCADE,
    change_id       TEXT NOT NULL,
    commit_id       TEXT NOT NULL,
    file_path       TEXT NOT NULL DEFAULT '',
    side            TEXT NOT NULL CHECK (side IN ('new', 'old', 'file', 'commit')),
    start_line      INTEGER,
    end_line        INTEGER,
    line_snippet    TEXT NOT NULL DEFAULT '',
    status          TEXT NOT NULL DEFAULT 'unresolved' CHECK (status IN ('unresolved', 'resolved')),
    resolved_by     TEXT NOT NULL DEFAULT '',
    resolved_at     TEXT,
    created_at      TEXT NOT NULL,
    updated_at      TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_threads_repo_status ON comment_threads(repo_id, status);
CREATE INDEX IF NOT EXISTS idx_threads_repo_change ON comment_threads(repo_id, change_id);
CREATE INDEX IF NOT EXISTS idx_threads_repo_commit ON comment_threads(repo_id, commit_id);

CREATE TABLE IF NOT EXISTS comments (
    id              TEXT PRIMARY KEY,
    thread_id       TEXT NOT NULL REFERENCES comment_threads(id) ON DELETE CASCADE,
    author_type     TEXT NOT NULL CHECK (author_type IN ('user', 'agent')),
    author_name     TEXT NOT NULL DEFAULT 'user',
    body            TEXT NOT NULL,
    created_at      TEXT NOT NULL,
    updated_at      TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_comments_thread_created ON comments(thread_id, created_at);
```

### Design Notes on Schema
- **Path normalization**: Before inserting or matching `repositories.path`, run `filepath.Clean` and resolve symlinks via `filepath.EvalSymlinks` (fallback to `filepath.Abs` if needed).
- **JJ mutability**: Storing both `change_id` (stable across amends/rebases) and `commit_id` (exact snapshot reviewed) ensures:
  - When viewing a commit in the UI, fetch threads by `change_id`. If `thread.commit_id != viewed.commit_id`, display a subtle `"Reviewed on earlier revision <short_commit_id>"` badge alongside `line_snippet`.
  - When an agent calls `list_unresolved_comments`, it receives both `change_id` and `commit_id` so it can immediately run `jj show <change_id>` or `jj edit <change_id>`.

---

## 5. Jujutsu (`jj`) Integration (`internal/jj`)

### Command Execution Rules
1. Always invoke `jj` with:
   - `--no-pager`
   - `--color=never`
   - `--ignore-working-copy` (prevents snapshotting / write-locking the working copy while browsing; avoids racing with active agents!)
   - `-R <repo_path>`
2. Set a command timeout via `context.WithTimeout` (e.g., 15s for log/diff).
3. Validate a repository on registration using `jj --no-pager --color=never --ignore-working-copy -R <path> root` and verify `.jj` exists.

### Structured Log Query
Instead of parsing human-formatted ASCII output, emit one JSON object per line using JJ's template `json()` helper:

```bash
jj --no-pager --color=never --ignore-working-copy -R <repo_path> log \
  --no-graph \
  -r '<revset>' \
  -n <limit> \
  -T '
  "{" ++
    "\"change_id\":" ++ json(change_id) ++ "," ++
    "\"change_id_short\":" ++ json(change_id.shortest(8)) ++ "," ++
    "\"commit_id\":" ++ json(commit_id) ++ "," ++
    "\"commit_id_short\":" ++ json(commit_id.shortest(8)) ++ "," ++
    "\"parents\":[" ++ parents.map(|p| json(p.commit_id())).join(",") ++ "]," ++
    "\"description\":" ++ json(description) ++ "," ++
    "\"author_name\":" ++ json(author.name()) ++ "," ++
    "\"author_email\":" ++ json(author.email()) ++ "," ++
    "\"author_timestamp\":" ++ json(author.timestamp()) ++ "," ++
    "\"committer_timestamp\":" ++ json(committer.timestamp()) ++ "," ++
    "\"bookmarks\":[" ++ bookmarks.map(|b| json(b.name())).join(",") ++ "]," ++
    "\"tags\":[" ++ tags.map(|t| json(t.name())).join(",") ++ "]," ++
    "\"empty\":" ++ if(empty, "true", "false") ++ "," ++
    "\"conflict\":" ++ if(conflict, "true", "false") ++ "," ++
    "\"immutable\":" ++ if(immutable, "true", "false") ++ "," ++
    "\"current_working_copy\":" ++ if(current_working_copy, "true", "false") ++
  "}\n"'
```

> **Implementation note**: Verify this exact template against the installed `jj 0.48.0` in `internal/jj/client_test.go` (e.g., `json(change_id)` vs `json(change_id.hex())` / `json(change_id.short())`, and `author.timestamp().format(...)` if needed).

- **Default revset** (when none specified): `ancestors(@ | heads(all()), 50)` (or `present(@) | ancestors(immutable_heads().., 2) | present(trunk())`, capped by `-n <limit>`).

### Commit Diff & File Summary
- **File summary**:
  ```bash
  jj --no-pager --color=never --ignore-working-copy -R <repo_path> diff -r <commit_id> --summary
  ```
  Produces lines like `M path/to/file.go`, `A new.go`, `D old.go`, `R {old => new}`.
- **Unified Git Diff**:
  ```bash
  jj --no-pager --color=never --ignore-working-copy -R <repo_path> diff -r <commit_id> --git --context=<N> [-- <file_path>]
  ```
- **Diff Parser (`internal/jj/diff_parser.go`)**:
  Parses unified git diff output into:
  ```go
  type DiffFile struct {
      OldPath   string     `json:"old_path"`
      NewPath   string     `json:"new_path"`
      Status    string     `json:"status"` // "added", "modified", "deleted", "renamed", "copied"
      IsBinary  bool       `json:"is_binary"`
      Additions int        `json:"additions"`
      Deletions int        `json:"deletions"`
      Hunks     []DiffHunk `json:"hunks"`
  }

  type DiffHunk struct {
      Header   string     `json:"header"`
      OldStart int        `json:"old_start"`
      OldLines int        `json:"old_lines"`
      NewStart int        `json:"new_start"`
      NewLines int        `json:"new_lines"`
      Lines    []DiffLine `json:"lines"`
  }

  type DiffLine struct {
      Type    string `json:"type"` // "context", "add", "delete", "no_newline"
      OldLine *int   `json:"old_line,omitempty"`
      NewLine *int   `json:"new_line,omitempty"`
      Content string `json:"content"`
  }
  ```
  Handle edge cases:
  - Empty commits (return empty `files: []`).
  - Binary files (`Binary files ... differ` or `GIT binary patch`).
  - File renames (`rename from` / `rename to`).
  - `\ No newline at end of file` markers (do not increment line counters).
  - Quoted paths with spaces or special characters.

---

## 6. REST API Specification (`/api/v1`)

All responses use `Content-Type: application/json`. Errors return `{ "error": "human readable message" }` with appropriate HTTP status codes (`400`, `404`, `409`, `500`).

### Repositories
| Method | Path | Description |
|--------|------|-------------|
| `GET` | `/api/v1/repos` | List all registered repos with `unresolved_count` and `exists` (bool) |
| `POST` | `/api/v1/repos` | Register repo `{ "path": "/abs/path", "name": "optional", "default_revset": "" }`. Validates `.jj` repo via `jj root`. |
| `PATCH` | `/api/v1/repos/{repoId}` | Update `name`, `path` (revalidated via `jj`), or `default_revset`. |
| `DELETE` | `/api/v1/repos/{repoId}` | Unregister repo (cascades threads/comments; leaves files and `jj` history untouched). |

### JJ Log & Commits
| Method | Path | Description |
|--------|------|-------------|
| `GET` | `/api/v1/repos/{repoId}/log` | Query params: `revset` (optional), `limit` (default `50`, max `500`). Returns `{ "commits": [...] }` where each commit includes `unresolved_count` (joined from SQLite by `change_id`). |
| `GET` | `/api/v1/repos/{repoId}/commits/{commitId}` | Returns commit metadata + changed files summary + thread counts. |
| `GET` | `/api/v1/repos/{repoId}/commits/{commitId}/diff` | Query params: `context` (default `3`), `file` (optional). Returns `{ "commit": ..., "files": DiffFile[] }`. |
| `POST` | `/api/v1/repos/{repoId}/describe` | Set a commit title or full description: `{ "revision", "title" }` (preserves body) or `{ "revision", "description" }`. Broadcasts SSE `repo_updated`. |
| `POST` | `/api/v1/repos/{repoId}/bookmarks` | Set/create a bookmark on a revision: `{ "name", "revision", "allow_backwards" }`. Broadcasts SSE `repo_updated`. |
| `DELETE` | `/api/v1/repos/{repoId}/bookmarks/{name}` | Delete a local bookmark. Broadcasts SSE `repo_updated`. |
| `POST` | `/api/v1/repos/{repoId}/git/push` | Push a named bookmark: `{ "bookmark", "remote" }`. Rejects change-ID-only pushes to avoid generated `push-*` bookmarks. |

### Comment Threads & Replies
| Method | Path | Description |
|--------|------|-------------|
| `GET` | `/api/v1/repos/{repoId}/threads` | Query params: `change_id`, `commit_id`, `status` (`unresolved`, `resolved`, `all`). Returns `{ "threads": ThreadWithComments[] }`. |
| `POST` | `/api/v1/repos/{repoId}/threads` | Create thread + initial comment: `{ "change_id", "commit_id", "file_path", "side", "start_line", "end_line", "line_snippet", "body", "author_name" }`. Broadcasts SSE `thread_created`. |
| `POST` | `/api/v1/threads/{threadId}/replies` | Add reply: `{ "body", "author_type": "user", "author_name": "user" }`. Broadcasts SSE `comment_added`. |
| `PATCH` | `/api/v1/threads/{threadId}` | Update status: `{ "status": "resolved" | "unresolved", "resolved_by": "user" }`. Broadcasts SSE `thread_updated`. |
| `DELETE` | `/api/v1/threads/{threadId}` | Delete thread and its comments. Broadcasts SSE `thread_deleted`. |
| `PATCH` | `/api/v1/comments/{commentId}` | Edit a comment's `body`. |
| `DELETE` | `/api/v1/comments/{commentId}` | Delete a single reply (if it's the only comment in the thread, return `400` or delete thread). |

### Server-Sent Events
| Method | Path | Description |
|--------|------|-------------|
| `GET` | `/api/v1/events` | SSE stream emitting `thread_created`, `comment_added`, `thread_updated`, `thread_deleted`, `repo_updated` with `{ "repo_id", "thread_id", "change_id" }`. |

---

## 7. MCP Server Specification (`internal/mcpserver`)

### Transports
1. **Streamable HTTP** (primary, always-on): Mounted at `/mcp` on the `redpen serve` HTTP server (e.g., `http://127.0.0.1:9991/mcp`). Because it runs in the same Go process as the REST API, MCP mutations directly trigger the SSE broker so the browser updates live!
2. **Stdio** (secondary): `redpen mcp --db <path>` connects directly to the same SQLite database (WAL mode handles concurrent access cleanly).

### Tools

#### 1. `list_repositories`
Lists all registered `jj` repositories so the agent can match its current workspace path or repository name.
- **Input schema**:
  - `path` (string, optional): If provided, matches the repository whose `path` equals or is a parent directory of `path`.
- **Output**:
  JSON array of:
  ```json
  {
    "id": "uuid",
    "name": "redpen",
    "path": "/home/user/repos/redpen",
    "unresolved_count": 3,
    "exists": true
  }
  ```

#### 2. `list_unresolved_comments`
Lists unresolved (or optionally all) code review comment threads, including exact `jj` change/commit IDs, file path, line numbers, code snippet, and conversation history.
- **Input schema**:
  - `repo` (string, optional): Repository `id`, `name`, or filesystem `path` (supports subdirectories inside a registered repo). If omitted, lists unresolved comments across all repositories.
  - `change_id` (string, optional): Filter by `jj` change ID (supports prefix match).
  - `commit_id` (string, optional): Filter by `jj` commit ID (supports prefix match).
  - `include_resolved` (boolean, optional, default `false`): Include resolved threads.
- **Output**:
  JSON array of threads:
  ```json
  {
    "thread_id": "uuid",
    "repo_id": "uuid",
    "repo_name": "redpen",
    "repo_path": "/home/user/repos/redpen",
    "change_id": "vlvsquro...",
    "commit_id": "113f234d...",
    "file_path": "internal/jj/client.go",
    "side": "new",
    "start_line": 42,
    "end_line": 45,
    "line_snippet": "cmd := exec.CommandContext(ctx, ...)",
    "status": "unresolved",
    "created_at": "2026-12-19T19:00:00Z",
    "comments": [
      {
        "id": "uuid",
        "author_type": "user",
        "author_name": "user",
        "body": "Please pass --ignore-working-copy here so we don't lock the repo.",
        "created_at": "2026-12-19T19:00:00Z"
      }
    ]
  }
  ```

#### 3. `reply_to_comment`
Posts a reply from the AI agent to an existing comment thread.
- **Input schema**:
  - `thread_id` (string, required): Target thread ID.
  - `body` (string, required): Markdown reply explaining the fix or answering the question.
  - `author_name` (string, optional, default `"agent"`): Display name (e.g., `"opencode"`, `"antigravity"`).
  - `resolve` (boolean, optional, default `false`): If `true`, also marks the thread as resolved in the same call.
- **Output**: Updated thread JSON object.

#### 4. `resolve_comment`
Marks a comment thread as resolved (or reopens it if `resolved: false`).
- **Input schema**:
  - `thread_id` (string, required): Target thread ID.
  - `resolved` (boolean, optional, default `true`): `true` to resolve, `false` to reopen.
  - `resolved_by` (string, optional, default `"agent"`).
  - `reply_body` (string, optional): Optional closing reply posted before resolving.
- **Output**: Updated thread JSON object.

### Client Integration Examples (to include in `README.md`)
- **HTTP MCP (`redpen serve` running on `127.0.0.1:9991`)**:
  - Endpoint URL: `http://127.0.0.1:9991/mcp`
- **Stdio MCP fallback**:
  - Command: `/path/to/redpen` with args `["mcp"]`

---

## 8. Frontend UI Design (`web/`)

### Layout & UX Flow
1. **Top Bar**:
   - App title (`Redpen`) + Repository dropdown switcher (shows repo name + unresolved count badge).
   - `+ Add Repo` button -> opens modal to input absolute server path (e.g., `/home/user/repos/myproj`) and optional display name.
   - Per-repository edit/remove actions in the repository dropdown: edit opens the same modal prefilled with path, name, and default revset; remove opens a confirmation dialog warning that Redpen threads/comments are deleted while files and `jj` history are untouched.
   - `Unresolved (N)` button -> toggles the Unresolved Comments Drawer.
   - Refresh button (re-fetches `jj log` and current diff).
2. **Left Sidebar — Commit Log (`CommitList.vue`)**:
   - Revset filter input (Enter to apply) with quick preset chips (`Recent`, `Mutable`, `Mine`, `All Heads`).
   - Scrollable commit rows displaying:
     - Working copy `@` indicator if `current_working_copy`
     - Short `change_id` (styled monospace) + short `commit_id`
     - Bookmark pills (e.g., `main`, `feat/x`)
     - First line of commit description (or `(no description set)` in muted italics)
     - Unresolved comment count badge (red/amber pill) if `unresolved_count > 0`
     - Relative author timestamp
   - Keyboard navigation: `j`/`k` (or up/down) to move between commits when not typing in an input.
3. **Main Pane — Commit Diff & Inline Review (`CommitHeader.vue` + `DiffViewer.vue`)**:
   - **Commit Header**: Full description, full `change_id` & `commit_id` (click-to-copy), author/date, clickable parent commit links, inline **Edit title** / **Set title** action (preserves the description body), **Bookmark / Push** panel (set/remove bookmarks and push named bookmarks), "Comment on commit" button, and compact file-change summary list (click to scroll to file).
   - **Diff Controls**: Toggle `Unified` / `Split` view, toggle `Show resolved comments`, collapse/expand all files.
   - **File Cards (`DiffFileCard.vue`)**:
     - Sticky file header with status badge (`A`, `M`, `D`, `R`), file path, `+add / -del` counts, and "Comment on file" button.
     - Diff table with old/new line numbers and syntax-highlighted code.
     - Hovering any diff line reveals a `+` button on the gutter. Clicking `+` opens `CommentComposer.vue` inline below that line; `Shift+Click` on another line in the same hunk extends the selection to a multi-line range (`start_line..end_line`).
     - Existing threads anchored to that line (or file) render inline directly beneath the line via `CommentThread.vue`:
       - Shows author badge (`You` vs `Agent`), Markdown-rendered body, timestamp.
       - If `thread.commit_id !== currentCommit.commit_id`, displays a subtle badge: `"From earlier revision <short_commit_id>"` plus a collapsible snippet of the original line.
       - Inline Reply form, `Resolve` / `Reopen` toggle button, and `Delete` button.
4. **Unresolved Comments Drawer (`UnresolvedDrawer.vue`)**:
   - Lists all unresolved threads for the active repo grouped by `change_id`.
   - Clicking any thread navigates directly to that commit and scrolls to the anchored file & line.
5. **Live Updates**:
   - `useEvents.ts` connects to `/api/v1/events` (with auto-reconnect). When an MCP agent replies to or resolves a thread, the UI automatically refreshes the affected threads and unresolved badges.

---

## 9. Phased Implementation Plan

Execute the phases in order. After each phase, run its verification commands and confirm everything builds cleanly and all tests pass before moving to the next phase.

### Phase 1: Project Scaffolding & SQLite Persistence
**Deliverables**:
- Initialize `go.mod` (`module redpen`) and `Makefile`.
- Implement `internal/config/config.go` (flags/env: `--addr` default `127.0.0.1:9991`, ideal behind a reverse proxy like Caddy or for SSH port forwarding, `--db`, `--jj-bin` default `jj`).
- Implement `internal/db/` (`db.go`, `schema.sql`, `repos.go`, `threads.go`):
  - Repository CRUD + lookup by ID, name, or path (including matching child paths to their registered parent repo).
  - Thread & comment CRUD (create thread with initial comment in a single SQL transaction, list with filters, add reply, resolve/reopen, edit/delete, unresolved counts per repo and per `change_id`).
- Write comprehensive unit tests in `internal/db/db_test.go` using temporary SQLite DBs.

**Verification**:
```bash
export PATH="/usr/local/go/bin:$HOME/.local/bin:$PATH"
go test -v ./internal/db/...
```

### Phase 2: Jujutsu (`jj`) Client & Unified Diff Parser
**Deliverables**:
- Implement `internal/jj/types.go`, `internal/jj/diff_parser.go`, and `internal/jj/client.go`:
  - `ValidateRepo(ctx, path)` -> canonical root path.
  - `Log(ctx, repoPath, revset, limit)` -> `[]Commit`.
  - `CommitInfo(ctx, repoPath, commitID)` -> `Commit` + file summary.
  - `Diff(ctx, repoPath, commitID, filePath, contextLines)` -> `[]DiffFile`.
- Write unit tests in `internal/jj/diff_parser_test.go` covering: added, modified, deleted, renamed, binary, empty, and no-newline-at-EOF diffs.
- Write integration tests in `internal/jj/client_test.go` that create a real temp `jj git init` repository, make commits, amend a commit (verifying `change_id` stays stable while `commit_id` changes), and verify `Log` and `Diff` outputs.

**Verification**:
```bash
export PATH="/usr/local/go/bin:$HOME/.local/bin:$PATH"
go test -v ./internal/jj/...
```

### Phase 3: REST API, SSE Broker & CLI Entrypoint
**Deliverables**:
- Implement `internal/events/broker.go` (thread-safe SSE broadcast).
- Implement `internal/api/` (`server.go`, `repos_handler.go`, `jj_handler.go`, `comments_handler.go`, `events_handler.go`).
- Implement `cmd/redpen/main.go` with subcommands:
  - `redpen serve [--addr 127.0.0.1:9991] [--db ...]`
  - `redpen mcp [--db ...]` (wired in Phase 4)
- Write HTTP handler tests in `internal/api/server_test.go` covering full repo registration -> log -> diff -> create thread -> reply -> resolve flow.

**Verification**:
```bash
export PATH="/usr/local/go/bin:$HOME/.local/bin:$PATH"
go test -v ./internal/api/... ./internal/events/...
```

### Phase 4: MCP Server (Streamable HTTP + Stdio)
**Deliverables**:
- Add `github.com/modelcontextprotocol/go-sdk` (inspect API with `go doc github.com/modelcontextprotocol/go-sdk/mcp`).
- Implement `internal/mcpserver/server.go` exposing:
  1. `list_repositories`
  2. `list_unresolved_comments`
  3. `reply_to_comment`
  4. `resolve_comment`
- Mount Streamable HTTP MCP handler at `/mcp` on the main HTTP server (emitting SSE events on `reply_to_comment` / `resolve_comment`).
- Wire `redpen mcp` stdio subcommand in `cmd/redpen/main.go`.
- Write tests in `internal/mcpserver/server_test.go` verifying all 4 tools end-to-end (including subdirectory path matching in `list_repositories` and `list_unresolved_comments`, replying, and resolving).

**Verification**:
```bash
export PATH="/usr/local/go/bin:$HOME/.local/bin:$PATH"
go test -v ./...
```

### Phase 5: Vue 3 Frontend
**Deliverables**:
- Scaffold Vue 3 + TypeScript + Vite + Tailwind CSS v4 in `web/` (using Node 24 from `~/.nvm/versions/node/v24.12.0/bin`).
- Implement typed API client (`web/src/api/client.ts`) and composables (`useRepos`, `useCommits`, `useThreads`, `useEvents`).
- Implement UI components:
  - `TopBar.vue` + `AddRepoModal.vue`
  - `CommitList.vue` (revset filter, presets, change/commit IDs, bookmarks, `@` badge, unresolved counts)
  - `CommitHeader.vue` (metadata, parents, file jump list)
  - `DiffViewer.vue` + `DiffFileCard.vue` (unified & split modes, syntax highlighting, line-gutter `+` button, Shift+click multi-line range selection)
  - `CommentThread.vue` + `CommentComposer.vue` (Markdown rendering, stale-revision badge, reply, resolve/reopen, delete)
  - `UnresolvedDrawer.vue` (jump to unresolved thread)
- Configure `vite.config.ts` dev proxy (`/api` -> `http://127.0.0.1:9991`) and production build into `web/dist`.

**Verification**:
```bash
export PATH="$HOME/.nvm/versions/node/v24.12.0/bin:$PATH"
cd web && npm install && npm run type-check && npm run build
```

### Phase 6: Single-Binary Embedding, End-to-End Verification & Docs
**Deliverables**:
- Embed `web/dist` into the Go binary via `web/embed.go` and serve SPA fallback from `internal/api/server.go`.
- Add `Makefile` targets: `build` (builds frontend + Go binary into `./bin/redpen`), `test`, `dev-backend`, `dev-frontend`.
- Write `README.md` with:
  - Quick start (`make build && ./bin/redpen serve`)
  - Remote SSH port forwarding example (`ssh -L 9991:127.0.0.1:9991 user@host`)
  - Optional `systemd --user` service unit example so `redpen` stays always-on
  - Antigravity and OpenCode MCP configuration snippets (HTTP `/mcp` and stdio `redpen mcp`)
- Run full end-to-end smoke test: start `./bin/redpen serve` on a test port with a temp DB, verify `/`, `/api/v1/repos`, `/mcp`, and clean shutdown.

**Verification**:
```bash
export PATH="/usr/local/go/bin:$HOME/.nvm/versions/node/v24.12.0/bin:$HOME/.local/bin:$PATH"
make build
go test -race ./...
```

---

## 10. Key Edge Cases & Guardrails for Implementation

1. **Never lock or snapshot the working copy on reads**: Always pass `--ignore-working-copy --no-pager --color=never` to `jj`.
2. **Change ID vs Commit ID**: Never drop comments when a commit is amended. Always query commit threads by `change_id` and surface a stale-commit indicator if `thread.commit_id != viewed.commit_id`.
3. **Subdirectory matching in MCP**: An agent's `cwd` might be `/home/user/repos/redpen/web`, while the registered repo is `/home/user/repos/redpen`. Path matching in `list_repositories` and `list_unresolved_comments` must match exact path OR nearest registered parent directory (check path boundary with `filepath.Rel` so `/home/user/repos/red` does NOT falsely match `/home/user/repos/redpen`).
4. **Security on diff/file rendering**: Always sanitize rendered Markdown comments with `DOMPurify` and never use `v-html` on raw code diff lines without escaping HTML entities (or relying on `highlight.js` escaped output).
5. **Command injection safety**: Never invoke `jj` through `sh -c`; always use `exec.CommandContext(ctx, jjBin, args...)` with explicit argument slices and `--` before file paths.
6. **Clean git/jj working tree**: Do not commit `web/node_modules/`, `bin/`, or `.db` files — include a `.gitignore` in Phase 1.
