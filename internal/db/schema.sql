CREATE TABLE IF NOT EXISTS repositories (
    id              TEXT PRIMARY KEY,
    name            TEXT NOT NULL UNIQUE,
    path            TEXT NOT NULL UNIQUE,
    shared_repo_path TEXT NOT NULL DEFAULT '',
    workspace_name  TEXT NOT NULL DEFAULT '',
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
