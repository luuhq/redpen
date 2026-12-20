<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { getErrorMessage, gitFetch as apiGitFetch } from './api/client'
import CommitHeader from './components/CommitHeader.vue'
import CommitList from './components/CommitList.vue'
import DiffViewer from './components/DiffViewer.vue'
import RemoveRepoModal from './components/RemoveRepoModal.vue'
import RepoModal from './components/RepoModal.vue'
import TopBar from './components/TopBar.vue'
import UnresolvedDrawer from './components/UnresolvedDrawer.vue'
import { useCommits } from './composables/useCommits'
import { useEvents } from './composables/useEvents'
import { useRepos } from './composables/useRepos'
import { useThreads } from './composables/useThreads'
import type { Repository, ThreadWithComments } from './types'
import { scrollToThread, threadAnchorId } from './utils/dom'

const { repos, activeRepo, activeRepoId, loadRepos } = useRepos()
const {
  commits,
  selectedCommit,
  selectedCommitId,
  selectCommit,
  loadCommits,
  resetCommitView,
  loading: commitsLoading,
  logError,
  commitLoading,
  diffLoading,
  commitError,
  diffError,
  fileSummaries,
  diffFiles,
  refreshSelectedCommit,
} = useCommits()
const {
  threads,
  unresolvedThreads,
  loadThreads,
  loadUnresolvedThreads,
  resetThreads,
  threadsError,
} = useThreads()
const { startEvents, stopEvents } = useEvents()

const repoModalOpen = ref(false)
const editingRepo = ref<Repository | null>(null)
const repoPendingDelete = ref<Repository | null>(null)
const drawerOpen = ref(false)
const refreshing = ref(false)
const fetching = ref(false)
const fetchNotice = ref<string | null>(null)
const fetchError = ref<string | null>(null)
let fetchNoticeTimer: number | null = null
const bootstrapped = ref(false)

const SIDEBAR_KEY = 'redpen.sidebarOpen'

function readSidebarOpen(): boolean {
  try {
    return window.localStorage.getItem(SIDEBAR_KEY) !== 'false'
  } catch {
    return true
  }
}

const sidebarOpen = ref(readSidebarOpen())

watch(sidebarOpen, (open) => {
  try {
    window.localStorage.setItem(SIDEBAR_KEY, String(open))
  } catch {
    // Ignore storage errors.
  }
})

function toggleSidebar(): void {
  sidebarOpen.value = !sidebarOpen.value
}

let initialized = false
const AUTO_REFRESH_INTERVAL_MS = 30_000
let autoRefreshTimer: number | null = null
let autoRefreshInFlight: Promise<void> | null = null

const unresolvedCount = computed(
  () => activeRepo.value?.unresolved_count ?? unresolvedThreads.value.length,
)

const showInitialLoading = computed(
  () =>
    !selectedCommit.value &&
    (commitsLoading.value || commitLoading.value || diffLoading.value),
)

async function loadRepoView(repoId: string): Promise<void> {
  resetCommitView()
  resetThreads()
  const repo = repos.value.find((candidate) => candidate.id === repoId)
  if (!repo) return
  await Promise.all([
    loadCommits(repoId, { revset: repo.default_revset || '' }),
    loadUnresolvedThreads(repoId),
  ])
  if (activeRepoId.value !== repoId) return
  if (commits.value.length > 0) {
    await selectCommit(repoId, commits.value[0].commit_id)
  }
}

watch(activeRepoId, async (newId, oldId) => {
  if (!initialized || newId === oldId) return
  if (!newId) {
    resetCommitView()
    resetThreads()
    return
  }
  await loadRepoView(newId)
})

watch(selectedCommitId, (newId, oldId) => {
  if (!newId || newId === oldId) return
  const pane = document.getElementById('main-pane')
  if (pane) pane.scrollTop = 0
})

watch(
  () => selectedCommit.value?.change_id ?? null,
  async (changeId) => {
    const repoId = activeRepoId.value
    if (!repoId || !changeId) {
      if (!changeId) resetThreads()
      return
    }
    await loadThreads(repoId, changeId)
  },
)

function onWindowFocus(): void {
  void refreshActiveRepo()
}

onMounted(async () => {
  await loadRepos()
  initialized = true
  bootstrapped.value = true
  if (activeRepoId.value) {
    await loadRepoView(activeRepoId.value)
  }
  startEvents()
  window.addEventListener('focus', onWindowFocus)
  autoRefreshTimer = window.setInterval(() => {
    void refreshActiveRepo()
  }, AUTO_REFRESH_INTERVAL_MS)
})

onBeforeUnmount(() => {
  stopEvents()
  window.removeEventListener('focus', onWindowFocus)
  if (autoRefreshTimer !== null) {
    window.clearInterval(autoRefreshTimer)
    autoRefreshTimer = null
  }
  if (fetchNoticeTimer !== null) {
    window.clearTimeout(fetchNoticeTimer)
    fetchNoticeTimer = null
  }
})

async function refreshActiveRepo(): Promise<void> {
  if (!initialized || refreshing.value || autoRefreshInFlight) return
  if (typeof document !== 'undefined' && document.visibilityState === 'hidden') return
  const repoId = activeRepoId.value
  if (!repoId) return
  const promise = (async () => {
    try {
      await loadRepos()
      if (activeRepoId.value !== repoId) return
      await Promise.all([loadCommits(repoId), loadUnresolvedThreads(repoId)])
    } finally {
      autoRefreshInFlight = null
    }
  })()
  autoRefreshInFlight = promise
  await promise
}

function dismissFetchStatus(): void {
  if (fetchNoticeTimer !== null) {
    window.clearTimeout(fetchNoticeTimer)
    fetchNoticeTimer = null
  }
  fetchNotice.value = null
  fetchError.value = null
}

function showFetchNotice(message: string): void {
  fetchError.value = null
  fetchNotice.value = message
  if (fetchNoticeTimer !== null) {
    window.clearTimeout(fetchNoticeTimer)
  }
  fetchNoticeTimer = window.setTimeout(() => {
    fetchNotice.value = null
    fetchNoticeTimer = null
  }, 4000)
}

async function handleFetch(): Promise<void> {
  if (fetching.value) return
  const repoId = activeRepoId.value
  if (!repoId) return
  fetching.value = true
  fetchError.value = null
  try {
    const result = await apiGitFetch(repoId)
    const output = result.output?.trim()
    showFetchNotice(output || 'Fetched from Git remotes.')
    await refreshActiveRepo()
  } catch (error) {
    if (fetchNoticeTimer !== null) {
      window.clearTimeout(fetchNoticeTimer)
      fetchNoticeTimer = null
    }
    fetchNotice.value = null
    fetchError.value = getErrorMessage(error)
  } finally {
    fetching.value = false
  }
}

async function handleRefresh(): Promise<void> {
  if (refreshing.value) return
  refreshing.value = true
  try {
    await loadRepos()
    const repoId = activeRepoId.value
    if (!repoId) return
    await loadCommits(repoId)
    if (selectedCommitId.value) {
      await refreshSelectedCommit(repoId)
      if (selectedCommit.value) {
        await loadThreads(repoId, selectedCommit.value.change_id)
      }
    } else if (commits.value.length > 0) {
      await selectCommit(repoId, commits.value[0].commit_id)
    }
    await loadUnresolvedThreads(repoId)
  } finally {
    refreshing.value = false
  }
}

function openAddRepo(): void {
  editingRepo.value = null
  repoModalOpen.value = true
}

function openEditRepo(repo: Repository): void {
  editingRepo.value = repo
  repoModalOpen.value = true
}

function closeRepoModal(): void {
  repoModalOpen.value = false
  editingRepo.value = null
}

async function handleRepoSaved(updated: Repository): Promise<void> {
  const previous = editingRepo.value
  repoModalOpen.value = false
  editingRepo.value = null
  if (!previous || previous.id !== updated.id) return
  if (activeRepoId.value !== updated.id) return
  const reloadNeeded =
    previous.path !== updated.path ||
    previous.default_revset !== updated.default_revset
  if (reloadNeeded) {
    await loadRepoView(updated.id)
  }
}

function openRemoveRepo(repo: Repository): void {
  repoPendingDelete.value = repo
}

function closeRemoveRepo(): void {
  repoPendingDelete.value = null
}

function handleRepoRemoved(): void {
  repoPendingDelete.value = null
}

function toggleDrawer(): void {
  drawerOpen.value = !drawerOpen.value
}

async function waitForThreadAnchor(threadId: string, attempts = 8): Promise<void> {
  for (let i = 0; i < attempts; i++) {
    if (document.getElementById(threadAnchorId(threadId))) return
    await new Promise<void>((resolve) => {
      window.requestAnimationFrame(() => resolve())
    })
  }
}

async function handleJumpToThread(thread: ThreadWithComments): Promise<void> {
  const repoId = activeRepoId.value
  if (!repoId) return
  drawerOpen.value = false
  const targetRef = thread.change_id || thread.commit_id
  const ok = await selectCommit(repoId, targetRef)
  if (!ok || !selectedCommit.value) return
  await loadThreads(repoId, selectedCommit.value.change_id)
  await nextTick()
  await waitForThreadAnchor(thread.id)
  scrollToThread(thread.id)
}
</script>

<template>
  <div class="flex h-screen flex-col overflow-hidden bg-zinc-950 text-zinc-100">
    <TopBar
      :unresolved-count="unresolvedCount"
      :drawer-open="drawerOpen"
      :sidebar-open="sidebarOpen"
      :refreshing="refreshing"
      :fetching="fetching"
      @toggle-drawer="toggleDrawer"
      @toggle-sidebar="toggleSidebar"
      @open-add-repo="openAddRepo"
      @edit-repo="openEditRepo"
      @remove-repo="openRemoveRepo"
      @refresh="handleRefresh"
      @fetch="handleFetch"
    />

    <Transition
      enter-active-class="transition-opacity duration-150"
      enter-from-class="opacity-0"
      leave-active-class="transition-opacity duration-150"
      leave-to-class="opacity-0"
    >
      <div
        v-if="fetchError || fetchNotice"
        class="fixed right-4 top-16 z-50 max-w-md rounded-lg border px-3 py-2 shadow-2xl shadow-black/50 backdrop-blur"
        :class="
          fetchError
            ? 'border-rose-500/40 bg-rose-950/90 text-rose-200'
            : 'border-emerald-500/40 bg-emerald-950/90 text-emerald-200'
        "
        :role="fetchError ? 'alert' : 'status'"
      >
        <div class="flex items-start gap-2">
          <pre
            class="max-h-32 min-w-0 flex-1 overflow-auto whitespace-pre-wrap break-words font-mono text-[11px] leading-relaxed"
          >{{ fetchError || fetchNotice }}</pre>
          <button
            type="button"
            class="shrink-0 rounded p-0.5 opacity-70 transition-opacity hover:bg-white/10 hover:opacity-100"
            aria-label="Dismiss fetch status"
            @click="dismissFetchStatus"
          >
            <svg class="h-3.5 w-3.5" viewBox="0 0 20 20" fill="currentColor" aria-hidden="true">
              <path
                fill-rule="evenodd"
                d="M4.293 4.293a1 1 0 011.414 0L10 8.586l4.293-4.293a1 1 0 111.414 1.414L11.414 10l4.293 4.293a1 1 0 01-1.414 1.414L10 11.414l-4.293 4.293a1 1 0 01-1.414-1.414L8.586 10 4.293 5.707a1 1 0 010-1.414z"
                clip-rule="evenodd"
              />
            </svg>
          </button>
        </div>
      </div>
    </Transition>

    <div class="flex min-h-0 flex-1">
      <!-- Left sidebar: commit log -->
      <CommitList v-if="repos.length > 0" v-show="sidebarOpen" />

      <!-- Main pane -->
      <main
        id="main-pane"
        class="min-w-0 flex-1 overflow-y-auto bg-zinc-950"
      >
        <!-- No repositories registered yet -->
        <div
          v-if="bootstrapped && repos.length === 0"
          class="flex h-full items-center justify-center p-6"
        >
          <div class="w-full max-w-md rounded-2xl border border-zinc-800 bg-zinc-900/40 p-8 text-center shadow-xl shadow-black/20">
            <span class="mx-auto flex h-12 w-12 items-center justify-center rounded-xl bg-gradient-to-br from-red-500 to-rose-700 text-lg font-black text-white shadow-lg shadow-red-900/40">
              R
            </span>
            <h1 class="mt-4 text-lg font-semibold tracking-tight text-zinc-100">
              Review Jujutsu commits with Redpen
            </h1>
            <p class="mt-2 text-sm leading-relaxed text-zinc-400">
              No repositories are registered yet. Add your first server-side JJ repository to browse its commit log, inspect diffs, and leave inline comments that AI agents can read and resolve over MCP.
            </p>
            <button
              type="button"
              class="mt-5 inline-flex items-center gap-2 rounded-lg bg-red-600 px-4 py-2 text-sm font-semibold text-white transition-colors hover:bg-red-500"
              @click="openAddRepo"
            >
              <svg class="h-4 w-4" viewBox="0 0 20 20" fill="currentColor" aria-hidden="true">
                <path
                  fill-rule="evenodd"
                  d="M10 3a1 1 0 011 1v5h5a1 1 0 110 2h-5v5a1 1 0 11-2 0v-5H4a1 1 0 110-2h5V4a1 1 0 011-1z"
                  clip-rule="evenodd"
                />
              </svg>
              Add your first repository
            </button>
            <p class="mt-4 font-mono text-[11px] text-zinc-600">
              Example: /home/luu/repos/myproj
            </p>
          </div>
        </div>

        <!-- Repository path missing warning -->
        <div
          v-else-if="activeRepo && !activeRepo.exists"
          class="m-4 rounded-lg border border-amber-500/30 bg-amber-500/10 px-4 py-3 text-xs text-amber-200"
        >
          Repository path
          <code class="font-mono text-amber-100">{{ activeRepo.path }}</code>
          does not exist on the server anymore. Re-add the repository or restore the path.
        </div>

        <!-- Loading a repository/commit for the first time -->
        <div
          v-if="activeRepo && !selectedCommit && showInitialLoading"
          class="flex h-full flex-col items-center justify-center gap-3 p-8 text-center"
        >
          <svg class="h-6 w-6 animate-spin text-red-400" viewBox="0 0 24 24" fill="none" aria-hidden="true">
            <circle class="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" stroke-width="4" />
            <path class="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8v4a4 4 0 00-4 4H4z" />
          </svg>
          <p class="text-xs text-zinc-500">Loading commit history...</p>
        </div>

        <!-- No selected commit / errors / empty repo -->
        <div
          v-else-if="activeRepo && !selectedCommit && bootstrapped"
          class="flex h-full items-center justify-center p-6"
        >
          <div class="w-full max-w-md rounded-xl border border-zinc-800 bg-zinc-900/30 p-6 text-center">
            <template v-if="commitError">
              <div class="mx-auto flex h-10 w-10 items-center justify-center rounded-full bg-rose-500/10 text-rose-400">
                <svg class="h-5 w-5" viewBox="0 0 20 20" fill="currentColor" aria-hidden="true">
                  <path
                    fill-rule="evenodd"
                    d="M18 10a8 8 0 11-16 0 8 8 0 0116 0zm-8-4a.75.75 0 01.75.75v3.5a.75.75 0 01-1.5 0v-3.5A.75.75 0 0110 6zm0 8a1 1 0 100-2 1 1 0 000 2z"
                    clip-rule="evenodd"
                  />
                </svg>
              </div>
              <p class="mt-3 text-sm font-medium text-zinc-200">Could not load commit</p>
              <p class="mt-1 break-words text-xs text-rose-300/90">{{ commitError }}</p>
            </template>
            <template v-else-if="logError">
              <p class="text-sm font-medium text-rose-200">Could not load the commit log</p>
              <p class="mt-1 break-words text-xs text-rose-300/90">{{ logError }}</p>
            </template>
            <template v-else-if="!commitsLoading">
              <svg class="mx-auto h-8 w-8 text-zinc-700" viewBox="0 0 20 20" fill="currentColor" aria-hidden="true">
                <path
                  fill-rule="evenodd"
                  d="M3 5a2 2 0 012-2h10a2 2 0 012 2v10a2 2 0 01-2 2H5a2 2 0 01-2-2V5zm3 1a1 1 0 000 2h8a1 1 0 100-2H6zm0 4a1 1 0 100 2h5a1 1 0 100-2H6z"
                  clip-rule="evenodd"
                />
              </svg>
              <p class="mt-3 text-sm font-medium text-zinc-300">No commits to show</p>
              <p class="mt-1 text-xs text-zinc-500">
                Try a different revset filter in the sidebar, or make a commit in this repository.
              </p>
            </template>
          </div>
        </div>

        <!-- Selected commit view -->
        <template v-else-if="selectedCommit">
          <CommitHeader
            :commit="selectedCommit"
            :files="fileSummaries"
            :threads="threads"
          />

          <div
            v-if="threadsError"
            class="mx-3 mt-3 rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-xs text-amber-200 sm:mx-4"
            role="alert"
          >
            Could not load comments for this commit: {{ threadsError }}
          </div>

          <DiffViewer
            :files="diffFiles"
            :threads="threads"
            :commit="selectedCommit"
            :loading="diffLoading"
            :error="diffError"
          />
        </template>

        <!-- Bootstrapping before first repo load resolves -->
        <div
          v-else-if="!bootstrapped"
          class="flex h-full items-center justify-center p-8"
        >
          <svg class="h-6 w-6 animate-spin text-red-400" viewBox="0 0 24 24" fill="none" aria-hidden="true">
            <circle class="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" stroke-width="4" />
            <path class="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8v4a4 4 0 00-4 4H4z" />
          </svg>
        </div>
      </main>
    </div>

    <UnresolvedDrawer
      :open="drawerOpen"
      @close="drawerOpen = false"
      @jump="handleJumpToThread"
    />

    <RepoModal
      :open="repoModalOpen"
      :repo="editingRepo"
      @close="closeRepoModal"
      @saved="handleRepoSaved"
    />

    <RemoveRepoModal
      :open="repoPendingDelete !== null"
      :repo="repoPendingDelete"
      @close="closeRemoveRepo"
      @removed="handleRepoRemoved"
    />
  </div>
</template>
