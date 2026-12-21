import { ref } from 'vue'
import { openEventStream, SSE_EVENT_TYPES } from '../api/client'
import type { SSEEvent } from '../types'
import { useCommits } from './useCommits'
import { useRepos } from './useRepos'
import { useThreads } from './useThreads'

const connected = ref(false)
const reconnecting = ref(false)
const lastEvent = ref<SSEEvent | null>(null)

let started = false
let source: EventSource | null = null
let reconnectTimer: number | null = null
let reconnectAttempts = 0
let windowListenersAttached = false
let pendingEventTimer: number | null = null
const pendingEvents: SSEEvent[] = []

const threadEventTypes = new Set<string>(SSE_EVENT_TYPES.filter((type) => type !== 'repo_updated'))

function attachWindowListeners(): void {
  if (windowListenersAttached || typeof window === 'undefined') return
  windowListenersAttached = true
  window.addEventListener('online', () => {
    if (started && !connected.value) {
      reconnectNow()
    }
  })
  document.addEventListener('visibilitychange', () => {
    if (document.visibilityState === 'visible' && started && !connected.value) {
      reconnectNow()
    }
  })
}

function clearReconnectTimer(): void {
  if (reconnectTimer !== null) {
    window.clearTimeout(reconnectTimer)
    reconnectTimer = null
  }
}

function reconnectNow(): void {
  clearReconnectTimer()
  reconnectAttempts = 0
  connect()
}

function scheduleReconnect(): void {
  if (!started || reconnectTimer !== null) return
  reconnecting.value = true
  const delay = Math.min(15000, 1000 * 2 ** Math.min(reconnectAttempts, 4))
  reconnectAttempts++
  reconnectTimer = window.setTimeout(() => {
    reconnectTimer = null
    connect()
  }, delay)
}

function connect(): void {
  if (!started) return
  if (typeof EventSource === 'undefined') {
    connected.value = false
    return
  }
  if (source) {
    source.close()
    source = null
  }

  const stream = openEventStream({
    onOpen: () => {
      if (stream !== source) return
      connected.value = true
      reconnecting.value = false
      reconnectAttempts = 0
    },
    onError: () => {
      if (stream !== source) return
      connected.value = false
      if (source) {
        source.close()
        source = null
      }
      scheduleReconnect()
    },
    onEvent: (event) => {
      lastEvent.value = event
      queueEvent(event)
    },
  })

  source = stream
  if (!stream) {
    connected.value = false
  }
}

function queueEvent(event: SSEEvent): void {
  pendingEvents.push(event)
  if (pendingEventTimer !== null) return
  pendingEventTimer = window.setTimeout(() => {
    pendingEventTimer = null
    const batch = pendingEvents.splice(0, pendingEvents.length)
    void processBatch(batch)
  }, 60)
}

async function processBatch(events: SSEEvent[]): Promise<void> {
  // Collapse duplicate events of the same type/repo/change within the batch.
  const deduped = new Map<string, SSEEvent>()
  for (const event of events) {
    deduped.set(`${event.type}|${event.repo_id}|${event.change_id ?? ''}`, event)
  }
  for (const event of deduped.values()) {
    await handleEvent(event)
  }
}

function eventMatchesActiveRepo(
  event: SSEEvent,
  activeRepoId: string | null,
  activeSharedRepoPath?: string,
): boolean {
  if (!event.repo_id && !event.shared_repo_path) return true
  if (event.repo_id && event.repo_id === activeRepoId) return true
  return Boolean(
    event.shared_repo_path &&
      activeSharedRepoPath &&
      event.shared_repo_path === activeSharedRepoPath,
  )
}

async function handleEvent(event: SSEEvent): Promise<void> {
  const repos = useRepos()
  const commits = useCommits()
  const threads = useThreads()

  if (event.type === 'repo_updated') {
    const previousActiveId = repos.activeRepoId.value
    const previousRepo = repos.activeRepo.value
    await repos.loadRepos()
    const repoId = repos.activeRepoId.value
    if (repoId !== previousActiveId) {
      // The App's activeRepoId watcher loads the newly selected repository.
      return
    }
    const repo = repos.activeRepo.value
    if (!repoId || !repo) {
      commits.resetCommitView()
      threads.resetThreads()
      return
    }

    const pathChanged = Boolean(previousRepo && previousRepo.path !== repo.path)
    const revsetChanged = Boolean(
      previousRepo && previousRepo.default_revset !== repo.default_revset,
    )
    if (pathChanged || revsetChanged) {
      commits.resetCommitView()
      threads.resetThreads()
      await Promise.all([
        commits.loadCommits(repoId, { revset: repo.default_revset || '' }),
        threads.loadUnresolvedThreads(repoId),
      ])
      if (commits.commits.value.length > 0) {
        await commits.selectCommit(repoId, commits.commits.value[0].commit_id)
      }
      return
    }

    if (eventMatchesActiveRepo(event, repoId, repo.shared_repo_path)) {
      await commits.loadCommits(repoId, {
        revset: commits.revset.value.trim() ? commits.revset.value : repo.default_revset || '',
        limit: commits.limit.value,
      })
    }
    return
  }

  if (!threadEventTypes.has(event.type)) return

  const activeRepoId = repos.activeRepoId.value
  if (!activeRepoId) {
    await repos.loadRepos()
    return
  }

  const activeRepo = repos.activeRepo.value
  if (!eventMatchesActiveRepo(event, activeRepoId, activeRepo?.shared_repo_path)) {
    await repos.loadRepos()
    return
  }

  const activeCommit = commits.selectedCommit.value
  if (activeCommit) {
    const changeMatches =
      !event.change_id ||
      event.change_id === activeCommit.change_id ||
      activeCommit.change_id.startsWith(event.change_id) ||
      event.change_id.startsWith(activeCommit.change_id)
    if (changeMatches) {
      await threads.loadThreads(activeRepoId, activeCommit.change_id)
    }
  }

  await Promise.all([
    repos.loadRepos(),
    threads.loadUnresolvedThreads(activeRepoId),
    commits.loadCommits(activeRepoId),
  ])
}

function startEvents(): void {
  if (started) {
    if (!source && typeof EventSource !== 'undefined') {
      connect()
    }
    return
  }
  started = true
  attachWindowListeners()
  connect()
}

function stopEvents(): void {
  started = false
  clearReconnectTimer()
  if (pendingEventTimer !== null) {
    window.clearTimeout(pendingEventTimer)
    pendingEventTimer = null
  }
  pendingEvents.splice(0, pendingEvents.length)
  if (source) {
    source.close()
    source = null
  }
  connected.value = false
  reconnecting.value = false
}

export function useEvents() {
  return {
    connected,
    reconnecting,
    lastEvent,
    startEvents,
    stopEvents,
    connect,
  }
}
