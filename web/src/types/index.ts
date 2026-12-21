// TypeScript interfaces mirroring the Go API response and request structs in
// internal/api and internal/db.

export interface Repository {
  id: string
  name: string
  path: string
  shared_repo_path: string
  workspace_name: string
  default_revset: string
  unresolved_count: number
  exists: boolean
  created_at: string
  updated_at: string
}

export interface Commit {
  change_id: string
  change_id_short: string
  commit_id: string
  commit_id_short: string
  parents: string[]
  description: string
  author_name: string
  author_email: string
  author_timestamp: string
  committer_timestamp: string
  bookmarks: string[]
  remote_bookmarks: string[]
  tags: string[]
  empty: boolean
  conflict: boolean
  immutable: boolean
  current_working_copy: boolean
  working_copies: string[]
  unresolved_count: number
}

export interface FileSummary {
  path: string
  old_path?: string
  status: string
}

export interface DiffLine {
  type: 'context' | 'add' | 'delete' | 'no_newline' | string
  old_line?: number | null
  new_line?: number | null
  content: string
}

export interface DiffHunk {
  header: string
  old_start: number
  old_lines: number
  new_start: number
  new_lines: number
  lines: DiffLine[]
}

export interface DiffFile {
  old_path: string
  new_path: string
  status: string
  is_binary: boolean
  additions: number
  deletions: number
  hunks: DiffHunk[]
}

export interface Comment {
  id: string
  thread_id: string
  author_type: 'user' | 'agent' | string
  author_name: string
  body: string
  created_at: string
  updated_at: string
}

export type ThreadSide = 'new' | 'old' | 'file' | 'commit'
export type ThreadStatus = 'unresolved' | 'resolved'

export interface Thread {
  id: string
  repo_id: string
  repo_name?: string
  repo_path?: string
  shared_repo_path?: string
  change_id: string
  commit_id: string
  file_path: string
  side: ThreadSide
  start_line?: number
  end_line?: number
  line_snippet: string
  status: ThreadStatus
  resolved_by: string
  resolved_at?: string
  created_at: string
  updated_at: string
}

export interface ThreadWithComments extends Thread {
  comments: Comment[]
}

export interface RepoListResponse {
  repos: Repository[]
}

export interface LogResponse {
  commits: Commit[]
}

export interface CommitInfoResponse {
  commit: Commit
  files: FileSummary[]
  unresolved_count: number
  resolved_count: number
}

export interface CommitDiffResponse {
  commit: Commit
  files: DiffFile[]
}

export interface ThreadListResponse {
  threads: ThreadWithComments[]
}

export interface ApiErrorBody {
  error: string
}

export interface CreateRepoInput {
  path: string
  name?: string
  default_revset?: string
}

export interface UpdateRepoInput {
  name?: string
  path?: string
  default_revset?: string
}

export interface LogQuery {
  revset?: string
  limit?: number
}

export interface DiffQuery {
  context?: number
  file?: string
}

export interface ListThreadsQuery {
  change_id?: string
  commit_id?: string
  status?: ThreadStatus | 'all'
}

export interface CreateThreadInput {
  change_id: string
  commit_id: string
  file_path?: string
  side?: ThreadSide
  start_line?: number | null
  end_line?: number | null
  line_snippet?: string
  body: string
  author_type?: 'user' | 'agent'
  author_name?: string
}

export interface AddReplyInput {
  body: string
  author_type?: 'user' | 'agent'
  author_name?: string
}

export interface UpdateThreadInput {
  status: ThreadStatus
  resolved_by?: string
}

export interface UpdateCommentInput {
  body: string
}

export interface DescribeCommitInput {
  revision: string
  title?: string
  description?: string
}

export interface SetBookmarkInput {
  name: string
  revision: string
  allow_backwards?: boolean
}

export interface GitPushInput {
  bookmark?: string
  change_id?: string
  remote?: string
  allow_new?: boolean
}

export interface GitRemoteInput {
  remote?: string
}

export type SSEEventType =
  | 'thread_created'
  | 'comment_added'
  | 'thread_updated'
  | 'thread_deleted'
  | 'repo_updated'

export interface SSEEvent {
  type: SSEEventType | string
  repo_id: string
  shared_repo_path?: string
  thread_id?: string
  change_id?: string
}
