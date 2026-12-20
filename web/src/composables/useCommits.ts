import { ref, watch } from 'vue'
import {
  deleteBookmark as apiDeleteBookmark,
  describeCommit,
  fetchCommit,
  fetchDiff,
  fetchLog,
  getErrorMessage,
  gitPush as apiGitPush,
  setBookmark as apiSetBookmark,
} from '../api/client'
import type { Commit, DiffFile, FileSummary } from '../types'

export type DiffViewMode = 'unified' | 'split'

const VIEW_MODE_KEY = 'redpen.diffViewMode'

function readViewMode(): DiffViewMode {
  try {
    const stored = window.localStorage.getItem(VIEW_MODE_KEY)
    return stored === 'split' ? 'split' : 'unified'
  } catch {
    return 'unified'
  }
}

const commits = ref<Commit[]>([])
const revset = ref('')
const limit = ref(50)
const loading = ref(false)
const logError = ref<string | null>(null)

const selectedCommitId = ref<string | null>(null)
const selectedCommit = ref<Commit | null>(null)
const fileSummaries = ref<FileSummary[]>([])
const diffFiles = ref<DiffFile[]>([])
const commitUnresolvedCount = ref(0)
const commitResolvedCount = ref(0)
const commitLoading = ref(false)
const diffLoading = ref(false)
const commitError = ref<string | null>(null)
const diffError = ref<string | null>(null)

const viewMode = ref<DiffViewMode>(readViewMode())
const showResolved = ref(false)

watch(viewMode, (mode) => {
  try {
    window.localStorage.setItem(VIEW_MODE_KEY, mode)
  } catch {
    // Ignore storage errors.
  }
})

let logSequence = 0
let commitSequence = 0
let diffSequence = 0

async function loadCommits(
  repoId: string,
  options: { revset?: string; limit?: number } = {},
): Promise<void> {
  const sequence = ++logSequence
  if (options.revset !== undefined) {
    revset.value = options.revset
  }
  if (options.limit !== undefined) {
    limit.value = options.limit
  }
  loading.value = true
  logError.value = null
  try {
    const trimmedRevset = revset.value.trim()
    const list = await fetchLog(repoId, {
      revset: trimmedRevset || undefined,
      limit: limit.value,
    })
    if (sequence !== logSequence) return
    commits.value = list
  } catch (err) {
    if (sequence === logSequence) {
      logError.value = getErrorMessage(err)
      commits.value = []
    }
  } finally {
    if (sequence === logSequence) {
      loading.value = false
    }
  }
}

async function loadCommitDiff(
  repoId: string,
  commitId: string,
  options: { context?: number; file?: string } = {},
): Promise<void> {
  const sequence = ++diffSequence
  diffLoading.value = true
  diffError.value = null
  try {
    const response = await fetchDiff(repoId, commitId, options)
    if (sequence !== diffSequence) return
    diffFiles.value = response.files ?? []
    if (response.commit) {
      selectedCommit.value = response.commit
    }
  } catch (err) {
    if (sequence === diffSequence) {
      diffError.value = getErrorMessage(err)
    }
  } finally {
    if (sequence === diffSequence) {
      diffLoading.value = false
    }
  }
}

async function selectCommit(repoId: string, commitRef: string): Promise<boolean> {
  if (!repoId || !commitRef) return false

  const isNewSelection = selectedCommitId.value !== commitRef
  selectedCommitId.value = commitRef
  commitError.value = null
  diffError.value = null
  if (isNewSelection) {
    selectedCommit.value = null
    fileSummaries.value = []
    diffFiles.value = []
    commitUnresolvedCount.value = 0
    commitResolvedCount.value = 0
  }
  commitLoading.value = true
  diffLoading.value = true

  const cSequence = ++commitSequence
  const dSequence = ++diffSequence

  try {
    const [info, diffResponse] = await Promise.all([
      fetchCommit(repoId, commitRef),
      fetchDiff(repoId, commitRef, { context: 3 }),
    ])

    if (cSequence === commitSequence) {
      selectedCommit.value = info.commit
      fileSummaries.value = info.files ?? []
      commitUnresolvedCount.value = info.unresolved_count ?? 0
      commitResolvedCount.value = info.resolved_count ?? 0
      selectedCommitId.value = info.commit.commit_id
    }
    if (dSequence === diffSequence) {
      diffFiles.value = diffResponse.files ?? []
      if (!selectedCommit.value && diffResponse.commit) {
        selectedCommit.value = diffResponse.commit
      }
    }
    return true
  } catch (err) {
    if (cSequence === commitSequence) {
      commitError.value = getErrorMessage(err)
      selectedCommit.value = null
      fileSummaries.value = []
      diffFiles.value = []
      commitUnresolvedCount.value = 0
      commitResolvedCount.value = 0
    }
    if (dSequence === diffSequence) {
      diffError.value = commitError.value
      diffFiles.value = []
    }
    return false
  } finally {
    if (cSequence === commitSequence) {
      commitLoading.value = false
    }
    if (dSequence === diffSequence) {
      diffLoading.value = false
    }
  }
}

async function refreshSelectedCommit(repoId: string): Promise<void> {
  if (!selectedCommitId.value) return
  await selectCommit(repoId, selectedCommitId.value)
}

async function refreshAfterRepoWrite(repoId: string, changeId?: string): Promise<void> {
  await loadCommits(repoId)
  if (changeId) {
    await selectCommit(repoId, changeId)
  }
}

async function setCommitBookmark(
  repoId: string,
  revision: string,
  name: string,
  changeId?: string,
  allowBackwards = false,
): Promise<void> {
  await apiSetBookmark(repoId, {
    name,
    revision,
    allow_backwards: allowBackwards,
  })
  await refreshAfterRepoWrite(repoId, changeId)
}

async function deleteCommitBookmark(
  repoId: string,
  name: string,
  changeId?: string,
): Promise<void> {
  await apiDeleteBookmark(repoId, name)
  await refreshAfterRepoWrite(repoId, changeId)
}

async function pushCommitBookmark(
  repoId: string,
  bookmark: string,
  changeId?: string,
  remote?: string,
): Promise<string> {
  const result = await apiGitPush(repoId, {
    bookmark,
    remote: remote || undefined,
  })
  await refreshAfterRepoWrite(repoId, changeId)
  return result.output ?? ''
}

async function setCommitTitle(
  repoId: string,
  revision: string,
  title: string,
  changeId?: string,
): Promise<void> {
  await describeCommit(repoId, { revision, title })
  await loadCommits(repoId)
  await selectCommit(repoId, changeId || revision)
}

function resetCommitView(): void {
  logSequence++
  commitSequence++
  diffSequence++
  commits.value = []
  selectedCommitId.value = null
  selectedCommit.value = null
  fileSummaries.value = []
  diffFiles.value = []
  commitUnresolvedCount.value = 0
  commitResolvedCount.value = 0
  loading.value = false
  commitLoading.value = false
  diffLoading.value = false
  logError.value = null
  commitError.value = null
  diffError.value = null
  revset.value = ''
}

export function useCommits() {
  return {
    commits,
    revset,
    limit,
    loading,
    logError,
    selectedCommitId,
    selectedCommit,
    fileSummaries,
    diffFiles,
    commitUnresolvedCount,
    commitResolvedCount,
    commitLoading,
    diffLoading,
    commitError,
    diffError,
    viewMode,
    showResolved,
    loadCommits,
    loadCommitDiff,
    selectCommit,
    refreshSelectedCommit,
    setCommitTitle,
    setCommitBookmark,
    deleteCommitBookmark,
    pushCommitBookmark,
    resetCommitView,
  }
}
