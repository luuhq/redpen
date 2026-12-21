import { ref } from 'vue'
import {
  addReply as apiAddReply,
  createThread as apiCreateThread,
  deleteComment as apiDeleteComment,
  deleteThread as apiDeleteThread,
  fetchThreads,
  getErrorMessage,
  updateComment as apiUpdateComment,
  updateThread as apiUpdateThread,
} from '../api/client'
import type {
  Comment,
  CreateThreadInput,
  ThreadStatus,
  ThreadWithComments,
} from '../types'
import { useRepos } from './useRepos'

const threads = ref<ThreadWithComments[]>([])
const unresolvedThreads = ref<ThreadWithComments[]>([])
const threadsLoading = ref(false)
const unresolvedLoading = ref(false)
const threadsError = ref<string | null>(null)
const unresolvedError = ref<string | null>(null)

const activeThreadsRepoId = ref<string | null>(null)
const activeThreadsChangeId = ref<string | null>(null)
const unresolvedRepoId = ref<string | null>(null)

let threadsSequence = 0
let unresolvedSequence = 0
let threadsInFlight: { key: string; promise: Promise<void> } | null = null
let unresolvedInFlight: { key: string; promise: Promise<void> } | null = null

function replaceThreadInList(
  list: ThreadWithComments[],
  updated: ThreadWithComments,
): ThreadWithComments[] {
  const index = list.findIndex((thread) => thread.id === updated.id)
  if (index === -1) return list
  const next = list.slice()
  next[index] = updated
  return next
}

function upsertThread(
  list: ThreadWithComments[],
  updated: ThreadWithComments,
  prepend = false,
): ThreadWithComments[] {
  const without = list.filter((thread) => thread.id !== updated.id)
  return prepend ? [updated, ...without] : [...without, updated]
}

async function loadThreads(
  repoId: string,
  changeId: string,
  options: { status?: ThreadStatus | 'all' } = {},
): Promise<void> {
  if (!repoId || !changeId) {
    resetThreads()
    return
  }
  const status = options.status ?? 'all'
  const key = `${repoId}|${changeId}|${status}`
  if (threadsInFlight && threadsInFlight.key === key) {
    return threadsInFlight.promise
  }

  const sequence = ++threadsSequence
  activeThreadsRepoId.value = repoId
  activeThreadsChangeId.value = changeId
  threadsLoading.value = true
  threadsError.value = null

  const run = (async () => {
    try {
      const list = await fetchThreads(repoId, { change_id: changeId, status })
      if (sequence !== threadsSequence) return
      threads.value = list
    } catch (err) {
      if (sequence === threadsSequence) {
        threadsError.value = getErrorMessage(err)
        threads.value = []
      }
    } finally {
      if (sequence === threadsSequence) {
        threadsLoading.value = false
      }
    }
  })()

  threadsInFlight = { key, promise: run }
  try {
    await run
  } finally {
    if (threadsInFlight && threadsInFlight.key === key && threadsInFlight.promise === run) {
      threadsInFlight = null
    }
  }
}

async function loadUnresolvedThreads(repoId: string): Promise<void> {
  if (!repoId) {
    unresolvedThreads.value = []
    unresolvedRepoId.value = null
    return
  }
  if (unresolvedInFlight && unresolvedInFlight.key === repoId) {
    return unresolvedInFlight.promise
  }

  const sequence = ++unresolvedSequence
  unresolvedRepoId.value = repoId
  unresolvedLoading.value = true
  unresolvedError.value = null

  const run = (async () => {
    try {
      const list = await fetchThreads(repoId, { status: 'unresolved' })
      if (sequence !== unresolvedSequence) return
      unresolvedThreads.value = list
    } catch (err) {
      if (sequence === unresolvedSequence) {
        unresolvedError.value = getErrorMessage(err)
        unresolvedThreads.value = []
      }
    } finally {
      if (sequence === unresolvedSequence) {
        unresolvedLoading.value = false
      }
    }
  })()

  unresolvedInFlight = { key: repoId, promise: run }
  try {
    await run
  } finally {
    if (
      unresolvedInFlight &&
      unresolvedInFlight.key === repoId &&
      unresolvedInFlight.promise === run
    ) {
      unresolvedInFlight = null
    }
  }
}

function resetThreads(): void {
  threadsSequence++
  unresolvedSequence++
  threadsInFlight = null
  unresolvedInFlight = null
  threads.value = []
  unresolvedThreads.value = []
  threadsLoading.value = false
  unresolvedLoading.value = false
  threadsError.value = null
  unresolvedError.value = null
  activeThreadsRepoId.value = null
  activeThreadsChangeId.value = null
  unresolvedRepoId.value = null
}

// Local mutations update the lists optimistically. Invalidate any in-flight
// fetches so an older response cannot overwrite the newer local state; the
// corresponding SSE event will trigger a fresh targeted reload.
function invalidateThreadsFetch(): void {
  threadsSequence++
  threadsInFlight = null
  threadsLoading.value = false
}

function invalidateUnresolvedFetch(): void {
  unresolvedSequence++
  unresolvedInFlight = null
  unresolvedLoading.value = false
}

async function createThread(
  repoId: string,
  input: CreateThreadInput,
): Promise<ThreadWithComments> {
  const thread = await apiCreateThread(repoId, input)
  if (activeThreadsRepoId.value === repoId && activeThreadsChangeId.value === thread.change_id) {
    threads.value = upsertThread(threads.value, thread, true)
  }
  if (thread.status === 'unresolved') {
    if (!unresolvedRepoId.value || unresolvedRepoId.value === repoId) {
      unresolvedRepoId.value = repoId
      unresolvedThreads.value = upsertThread(unresolvedThreads.value, thread, true)
    }
    invalidateUnresolvedFetch()
  }
  invalidateThreadsFetch()
  void useRepos().loadRepos()
  return thread
}

async function addReply(
  threadId: string,
  body: string,
  authorName = 'user',
): Promise<ThreadWithComments> {
  const updated = await apiAddReply(threadId, {
    body,
    author_type: 'user',
    author_name: authorName,
  })
  threads.value = replaceThreadInList(threads.value, updated)
  if (updated.status === 'unresolved') {
    unresolvedThreads.value = replaceThreadInList(unresolvedThreads.value, updated)
    invalidateUnresolvedFetch()
  }
  invalidateThreadsFetch()
  return updated
}

async function setThreadStatus(
  threadId: string,
  status: ThreadStatus,
  resolvedBy = 'user',
): Promise<ThreadWithComments> {
  const repos = useRepos()
  const activeRepo = repos.activeRepo.value
  const updated = await apiUpdateThread(threadId, {
    status,
    resolved_by: status === 'resolved' ? resolvedBy : '',
  })
  threads.value = replaceThreadInList(threads.value, updated)
  const sameSharedRepo = Boolean(
    activeRepo?.shared_repo_path &&
      updated.shared_repo_path &&
      activeRepo.shared_repo_path === updated.shared_repo_path,
  )
  if (updated.status === 'resolved') {
    unresolvedThreads.value = unresolvedThreads.value.filter((thread) => thread.id !== updated.id)
  } else if (
    !unresolvedRepoId.value ||
    unresolvedRepoId.value === updated.repo_id ||
    sameSharedRepo
  ) {
    unresolvedRepoId.value = repos.activeRepoId.value || updated.repo_id
    unresolvedThreads.value = upsertThread(unresolvedThreads.value, updated, true)
  }
  invalidateThreadsFetch()
  invalidateUnresolvedFetch()
  void useRepos().loadRepos()
  return updated
}

async function deleteThread(threadId: string): Promise<void> {
  await apiDeleteThread(threadId)
  threads.value = threads.value.filter((thread) => thread.id !== threadId)
  unresolvedThreads.value = unresolvedThreads.value.filter((thread) => thread.id !== threadId)
  invalidateThreadsFetch()
  invalidateUnresolvedFetch()
  void useRepos().loadRepos()
}

function updateCommentInList(
  list: ThreadWithComments[],
  updated: Comment,
): ThreadWithComments[] {
  let changed = false
  const next = list.map((thread) => {
    if (!thread.comments.some((comment) => comment.id === updated.id)) return thread
    changed = true
    return {
      ...thread,
      comments: thread.comments.map((comment) =>
        comment.id === updated.id ? updated : comment,
      ),
    }
  })
  return changed ? next : list
}

async function updateComment(commentId: string, body: string): Promise<Comment> {
  const updated = await apiUpdateComment(commentId, { body })
  threads.value = updateCommentInList(threads.value, updated)
  unresolvedThreads.value = updateCommentInList(unresolvedThreads.value, updated)
  invalidateThreadsFetch()
  invalidateUnresolvedFetch()
  return updated
}

function removeCommentFromList(
  list: ThreadWithComments[],
  commentId: string,
): ThreadWithComments[] {
  let changed = false
  const next = list.map((thread) => {
    if (!thread.comments.some((comment) => comment.id === commentId)) return thread
    changed = true
    return {
      ...thread,
      comments: thread.comments.filter((comment) => comment.id !== commentId),
    }
  })
  return changed ? next : list
}

async function deleteComment(commentId: string): Promise<void> {
  await apiDeleteComment(commentId)
  threads.value = removeCommentFromList(threads.value, commentId)
  unresolvedThreads.value = removeCommentFromList(unresolvedThreads.value, commentId)
  invalidateThreadsFetch()
  invalidateUnresolvedFetch()
}

export function useThreads() {
  return {
    threads,
    unresolvedThreads,
    threadsLoading,
    unresolvedLoading,
    threadsError,
    unresolvedError,
    activeThreadsRepoId,
    activeThreadsChangeId,
    loadThreads,
    loadUnresolvedThreads,
    resetThreads,
    createThread,
    addReply,
    setThreadStatus,
    deleteThread,
    updateComment,
    deleteComment,
  }
}
