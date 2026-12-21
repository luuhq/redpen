import type {
  AddReplyInput,
  ApiErrorBody,
  Comment,
  Commit,
  CommitDiffResponse,
  CommitInfoResponse,
  CreateRepoInput,
  CreateThreadInput,
  DescribeCommitInput,
  DiffQuery,
  FileSummary,
  GitPushInput,
  GitRemoteInput,
  ListThreadsQuery,
  LogQuery,
  LogResponse,
  RepoListResponse,
  Repository,
  SetBookmarkInput,
  SSEEvent,
  SSEEventType,
  ThreadListResponse,
  ThreadWithComments,
  UpdateCommentInput,
  UpdateRepoInput,
  UpdateThreadInput,
} from '../types'

const API_BASE = '/api/v1'

export class ApiError extends Error {
  status: number

  constructor(message: string, status: number) {
    super(message)
    this.name = 'ApiError'
    this.status = status
  }
}

export function getErrorMessage(error: unknown): string {
  if (error instanceof Error) return error.message
  if (typeof error === 'string') return error
  return 'Something went wrong'
}

type QueryValue = string | number | boolean | undefined | null

function buildQuery(params: Record<string, QueryValue>): string {
  const search = new URLSearchParams()
  for (const [key, value] of Object.entries(params)) {
    if (value === undefined || value === null) continue
    const stringValue = String(value)
    if (stringValue === '') continue
    search.set(key, stringValue)
  }
  const query = search.toString()
  return query ? `?${query}` : ''
}

async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers)
  if (init.body !== undefined && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json')
  }
  headers.set('Accept', 'application/json')

  let response: Response
  try {
    response = await fetch(`${API_BASE}${path}`, { ...init, headers })
  } catch (error) {
    throw new ApiError(
      error instanceof Error ? `Network error: ${error.message}` : 'Network error',
      0,
    )
  }

  if (!response.ok) {
    let message = `Request failed with status ${response.status}`
    const text = await response.text().catch(() => '')
    if (text) {
      try {
        const parsed = JSON.parse(text) as Partial<ApiErrorBody>
        if (typeof parsed.error === 'string' && parsed.error.trim()) {
          message = parsed.error
        }
      } catch {
        message = text.trim() || message
      }
    }
    throw new ApiError(message, response.status)
  }

  if (response.status === 204) {
    return undefined as T
  }

  const text = await response.text()
  if (!text) {
    return undefined as T
  }
  try {
    return JSON.parse(text) as T
  } catch {
    throw new ApiError('Invalid JSON response from server', response.status)
  }
}

function jsonBody(payload: unknown): string {
  return JSON.stringify(payload)
}

// --- Repositories ---

export async function fetchRepos(): Promise<Repository[]> {
  const response = await request<RepoListResponse>('/repos')
  return response.repos ?? []
}

export async function createRepo(input: CreateRepoInput): Promise<Repository> {
  return request<Repository>('/repos', {
    method: 'POST',
    body: jsonBody(input),
  })
}

export async function updateRepo(repoId: string, input: UpdateRepoInput): Promise<Repository> {
  return request<Repository>(`/repos/${encodeURIComponent(repoId)}`, {
    method: 'PATCH',
    body: jsonBody(input),
  })
}

export async function deleteRepo(repoId: string): Promise<void> {
  await request<void>(`/repos/${encodeURIComponent(repoId)}`, { method: 'DELETE' })
}

// --- JJ log, commits & diffs ---

export async function fetchLog(repoId: string, query: LogQuery = {}): Promise<Commit[]> {
  const qs = buildQuery({ revset: query.revset, limit: query.limit })
  const response = await request<LogResponse>(`/repos/${encodeURIComponent(repoId)}/log${qs}`)
  return response.commits ?? []
}

export async function fetchCommit(repoId: string, commitId: string): Promise<CommitInfoResponse> {
  return request<CommitInfoResponse>(
    `/repos/${encodeURIComponent(repoId)}/commits/${encodeURIComponent(commitId)}`,
  )
}

export async function fetchDiff(
  repoId: string,
  commitId: string,
  query: DiffQuery = {},
): Promise<CommitDiffResponse> {
  const qs = buildQuery({ context: query.context, file: query.file })
  return request<CommitDiffResponse>(
    `/repos/${encodeURIComponent(repoId)}/commits/${encodeURIComponent(commitId)}/diff${qs}`,
  )
}

export async function fetchCommitFiles(
  repoId: string,
  commitId: string,
): Promise<FileSummary[]> {
  const info = await fetchCommit(repoId, commitId)
  return info.files ?? []
}

export async function describeCommit(
  repoId: string,
  input: DescribeCommitInput,
): Promise<{ output: string }> {
  return request<{ output: string }>(`/repos/${encodeURIComponent(repoId)}/describe`, {
    method: 'POST',
    body: jsonBody(input),
  })
}

// --- JJ bookmarks & Git operations ---

export async function setBookmark(
  repoId: string,
  input: SetBookmarkInput,
): Promise<{ output: string }> {
  return request<{ output: string }>(`/repos/${encodeURIComponent(repoId)}/bookmarks`, {
    method: 'POST',
    body: jsonBody(input),
  })
}

export async function deleteBookmark(
  repoId: string,
  name: string,
): Promise<{ output: string }> {
  return request<{ output: string }>(
    `/repos/${encodeURIComponent(repoId)}/bookmarks/${encodeURIComponent(name)}`,
    { method: 'DELETE' },
  )
}

export async function gitPush(
  repoId: string,
  input: GitPushInput,
): Promise<{ output: string }> {
  return request<{ output: string }>(`/repos/${encodeURIComponent(repoId)}/git/push`, {
    method: 'POST',
    body: jsonBody(input),
  })
}

export async function gitFetch(
  repoId: string,
  input: GitRemoteInput = {},
): Promise<{ output: string }> {
  return request<{ output: string }>(`/repos/${encodeURIComponent(repoId)}/git/fetch`, {
    method: 'POST',
    body: jsonBody(input),
  })
}

export async function gitPull(
  repoId: string,
  input: GitRemoteInput = {},
): Promise<{ output: string }> {
  return request<{ output: string }>(`/repos/${encodeURIComponent(repoId)}/git/pull`, {
    method: 'POST',
    body: jsonBody(input),
  })
}

// --- Comment threads & replies ---

export async function fetchThreads(
  repoId: string,
  query: ListThreadsQuery = {},
): Promise<ThreadWithComments[]> {
  const qs = buildQuery({
    change_id: query.change_id,
    commit_id: query.commit_id,
    status: query.status,
  })
  const response = await request<ThreadListResponse>(
    `/repos/${encodeURIComponent(repoId)}/threads${qs}`,
  )
  return response.threads ?? []
}

export async function createThread(
  repoId: string,
  input: CreateThreadInput,
): Promise<ThreadWithComments> {
  return request<ThreadWithComments>(`/repos/${encodeURIComponent(repoId)}/threads`, {
    method: 'POST',
    body: jsonBody(input),
  })
}

export async function addReply(
  threadId: string,
  input: AddReplyInput,
): Promise<ThreadWithComments> {
  return request<ThreadWithComments>(
    `/threads/${encodeURIComponent(threadId)}/replies`,
    {
      method: 'POST',
      body: jsonBody(input),
    },
  )
}

export async function updateThread(
  threadId: string,
  input: UpdateThreadInput,
): Promise<ThreadWithComments> {
  return request<ThreadWithComments>(`/threads/${encodeURIComponent(threadId)}`, {
    method: 'PATCH',
    body: jsonBody(input),
  })
}

export async function deleteThread(threadId: string): Promise<void> {
  await request<void>(`/threads/${encodeURIComponent(threadId)}`, { method: 'DELETE' })
}

export async function updateComment(
  commentId: string,
  input: UpdateCommentInput,
): Promise<Comment> {
  return request<Comment>(`/comments/${encodeURIComponent(commentId)}`, {
    method: 'PATCH',
    body: jsonBody(input),
  })
}

export async function deleteComment(commentId: string): Promise<void> {
  await request<void>(`/comments/${encodeURIComponent(commentId)}`, { method: 'DELETE' })
}

// --- Health ---

export async function fetchHealth(): Promise<{ status: string }> {
  return request<{ status: string }>('/health')
}

// --- Server-Sent Events ---

export interface EventStreamHandlers {
  onEvent: (event: SSEEvent) => void
  onOpen?: () => void
  onError?: (event: Event) => void
}

export const SSE_EVENT_TYPES: SSEEventType[] = [
  'thread_created',
  'comment_added',
  'thread_updated',
  'thread_deleted',
  'repo_updated',
]

export function openEventStream(handlers: EventStreamHandlers): EventSource | null {
  if (typeof EventSource === 'undefined') {
    return null
  }

  const source = new EventSource(`${API_BASE}/events`)

  const makeListener = (fallbackType: string): EventListener => {
    return (event: Event) => {
      const message = event as MessageEvent<string>
      let parsed: Partial<SSEEvent>
      try {
        parsed = JSON.parse(message.data) as Partial<SSEEvent>
      } catch {
        return
      }
      const sseEvent: SSEEvent = {
        type: typeof parsed.type === 'string' && parsed.type ? parsed.type : fallbackType,
        repo_id: typeof parsed.repo_id === 'string' ? parsed.repo_id : '',
        shared_repo_path:
          typeof parsed.shared_repo_path === 'string' ? parsed.shared_repo_path : '',
        thread_id: typeof parsed.thread_id === 'string' ? parsed.thread_id : '',
        change_id: typeof parsed.change_id === 'string' ? parsed.change_id : '',
      }
      handlers.onEvent(sseEvent)
    }
  }

  for (const eventType of SSE_EVENT_TYPES) {
    source.addEventListener(eventType, makeListener(eventType))
  }

  source.onopen = () => {
    handlers.onOpen?.()
  }
  source.onerror = (event) => {
    handlers.onError?.(event)
  }

  return source
}

export const api = {
  fetchRepos,
  createRepo,
  updateRepo,
  deleteRepo,
  fetchLog,
  fetchCommit,
  fetchDiff,
  fetchCommitFiles,
  describeCommit,
  setBookmark,
  deleteBookmark,
  gitPush,
  gitFetch,
  gitPull,
  fetchThreads,
  createThread,
  addReply,
  updateThread,
  deleteThread,
  updateComment,
  deleteComment,
  fetchHealth,
}
