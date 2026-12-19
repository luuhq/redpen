<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import * as api from './api/client'
import type { CreateRepoRequest, CreateThreadRequest, ThreadWithComments } from './types'
import { useCommits } from './composables/useCommits'
import { useEvents } from './composables/useEvents'
import { useRepos } from './composables/useRepos'
import { useThreads } from './composables/useThreads'
import AddRepoModal from './components/AddRepoModal.vue'
import CommitHeader from './components/CommitHeader.vue'
import CommitList from './components/CommitList.vue'
import DiffViewer from './components/DiffViewer.vue'
import TopBar from './components/TopBar.vue'
import UnresolvedDrawer from './components/UnresolvedDrawer.vue'

const reposApi = useRepos()
const commitsApi = useCommits()
const threadsApi = useThreads()
const eventsApi = useEvents()

const addRepoOpen = ref(false)
const addingRepo = ref(false)
const addRepoError = ref<string | null>(null)

const drawerOpen = ref(false)
const commitComposerOpen = ref(false)
const creatingThread = ref(false)
const refreshing = ref(false)
const gitBusy = ref<string | null>(null)
const jjBusy = ref<string | null>(null)
const toastError = ref<string | null>(null)
const toastSuccess = ref<string | null>(null)
let toastErrorTimer: number | null = null
let toastSuccessTimer: number | null = null

const diffViewerRef = ref<InstanceType<typeof DiffViewer> | null>(null)
const activatedRepoId = ref<string | null>(null)

async function ensureRepoLoaded(repoId: string | null) {
  if (activatedRepoId.value === repoId) return
  activatedRepoId.value = repoId
  commitComposerOpen.value = false
  if (!repoId) {
    commitsApi.resetForRepo(null)
    threadsApi.resetThreads()
    return
  }
  const repo = reposApi.repos.value.find((r) => r.id === repoId) ?? null
  commitsApi.resetForRepo(repo)
  threadsApi.resetThreads()
  await Promise.all([
    commitsApi.loadLog(repoId),
    threadsApi.loadUnresolvedThreads(repoId),
  ])
}

function clearErrorTimer() {
  if (toastErrorTimer !== null) {
    window.clearTimeout(toastErrorTimer)
    toastErrorTimer = null
  }
}

function clearSuccessTimer() {
  if (toastSuccessTimer !== null) {
    window.clearTimeout(toastSuccessTimer)
    toastSuccessTimer = null
  }
}

function showError(message: string) {
  clearErrorTimer()
  clearSuccessTimer()
  toastSuccess.value = null
  toastError.value = message
  toastErrorTimer = window.setTimeout(() => {
    toastError.value = null
    toastErrorTimer = null
  }, 6000)
}

function showSuccess(output: string) {
  clearSuccessTimer()
  clearErrorTimer()
  toastError.value = null
  const message = output.trim()
  toastSuccess.value = message || 'Done'
  toastSuccessTimer = window.setTimeout(() => {
    toastSuccess.value = null
    toastSuccessTimer = null
  }, 10000)
}

function dismissError() {
  toastError.value = null
  clearErrorTimer()
}

function dismissSuccess() {
  toastSuccess.value = null
  clearSuccessTimer()
}

function errorText(err: unknown): string {
  return err instanceof Error ? err.message : String(err)
}

async function refreshAfterMutation(repoId: string) {
  await Promise.all([
    reposApi.loadRepos({ silent: true }),
    commitsApi.refresh(repoId),
    threadsApi.loadUnresolvedThreads(repoId),
  ])
  const changeId = commitsApi.selectedCommit.value?.change_id
  if (changeId) {
    await threadsApi.loadCommitThreads(repoId, changeId)
  }
}

async function runGitAction(
  action: 'fetch' | 'pull' | 'push',
  run: (repoId: string) => Promise<api.JJWriteResult>,
) {
  const repoId = reposApi.activeRepoId.value
  if (!repoId || gitBusy.value) return
  gitBusy.value = action
  try {
    const result = await run(repoId)
    showSuccess(result.output ?? '')
    await refreshAfterMutation(repoId)
  } catch (err) {
    showError(errorText(err))
  } finally {
    gitBusy.value = null
  }
}

function handleGitFetch() {
  void runGitAction('fetch', (repoId) => api.gitFetch(repoId))
}

function handleGitPull() {
  void runGitAction('pull', (repoId) => api.gitPull(repoId))
}

function handleGitPush() {
  void runGitAction('push', (repoId) => api.gitPush(repoId))
}

function handlePushBookmark(bookmark: string) {
  void runGitAction('push', (repoId) => api.gitPush(repoId, { bookmark }))
}

function handlePushCommit() {
  const changeId = commitsApi.selectedCommit.value?.change_id
  if (!changeId) return
  void runGitAction('push', (repoId) => api.gitPush(repoId, { change_id: changeId }))
}

async function runJJAction(
  action: string,
  run: (repoId: string) => Promise<api.JJWriteResult>,
) {
  const repoId = reposApi.activeRepoId.value
  if (!repoId || jjBusy.value) return
  jjBusy.value = action
  try {
    const result = await run(repoId)
    showSuccess(result.output ?? '')
    await refreshAfterMutation(repoId)
  } catch (err) {
    showError(errorText(err))
  } finally {
    jjBusy.value = null
  }
}

function handleSetBookmark(payload: {
  name: string
  revision: string
  allow_backwards: boolean
}) {
  void runJJAction('bookmark', (repoId) => api.setBookmark(repoId, payload))
}

function handleDeleteBookmark(name: string) {
  void runJJAction('bookmark', (repoId) => api.deleteBookmark(repoId, name))
}

function handleSquashCommit(payload: { revision: string; into: string; message: string }) {
  const body: api.SquashCommitRequest = { revision: payload.revision }
  if (payload.into) body.into = payload.into
  if (payload.message) body.message = payload.message
  void runJJAction('squash', (repoId) => api.squashCommit(repoId, body))
}

onMounted(async () => {
  eventsApi.connect()
  await reposApi.loadRepos()
  await ensureRepoLoaded(reposApi.activeRepoId.value)
})

onBeforeUnmount(() => {
  eventsApi.disconnect()
  clearErrorTimer()
  clearSuccessTimer()
})

// Reload log & unresolved threads whenever active repo changes.
watch(
  () => reposApi.activeRepoId.value,
  (repoId) => {
    void ensureRepoLoaded(repoId)
  },
)

// Load threads anchored to the selected commit's change_id.
watch(
  () => [reposApi.activeRepoId.value, commitsApi.selectedCommit.value?.change_id] as const,
  async ([repoId, changeId]) => {
    commitComposerOpen.value = false
    if (!repoId || !changeId) {
      threadsApi.clearCommitThreads()
      return
    }
    await threadsApi.loadCommitThreads(repoId, changeId)
  },
)

// Keep header unresolved/resolved counts synced with loaded threads for this commit.
watch(
  () => threadsApi.threads.value,
  (list) => {
    if (!commitsApi.selectedCommit.value) return
    let unresolved = 0
    let resolved = 0
    for (const thread of list) {
      if (thread.status === 'resolved') resolved += 1
      else unresolved += 1
    }
    commitsApi.setUnresolvedCounts(unresolved, resolved)
  },
  { deep: true },
)

async function handleSelectRepo(repoId: string) {
  reposApi.selectRepo(repoId)
}

function openAddRepoModal() {
  addRepoError.value = null
  addRepoOpen.value = true
}

async function handleAddRepo(payload: CreateRepoRequest) {
  if (addingRepo.value) return
  addingRepo.value = true
  addRepoError.value = null
  try {
    await reposApi.addRepo(payload)
    addRepoOpen.value = false
  } catch (err) {
    addRepoError.value = errorText(err)
  } finally {
    addingRepo.value = false
  }
}

async function handleRefresh() {
  const repoId = reposApi.activeRepoId.value
  if (!repoId || refreshing.value) return
  refreshing.value = true
  try {
    await Promise.all([
      reposApi.loadRepos({ silent: true }),
      commitsApi.refresh(repoId),
      threadsApi.loadUnresolvedThreads(repoId),
    ])
    const changeId = commitsApi.selectedCommit.value?.change_id
    if (changeId) {
      await threadsApi.loadCommitThreads(repoId, changeId)
    }
  } finally {
    refreshing.value = false
  }
}

async function handleSelectCommit(commitId: string) {
  const repoId = reposApi.activeRepoId.value
  if (!repoId) return
  await commitsApi.selectCommit(repoId, commitId)
}

async function handleNavigateCommit(delta: number) {
  const repoId = reposApi.activeRepoId.value
  if (!repoId) return
  await commitsApi.selectAdjacent(repoId, delta)
}

async function handleApplyRevset(revset: string) {
  const repoId = reposApi.activeRepoId.value
  if (!repoId) return
  await commitsApi.applyRevset(repoId, revset)
}

function handleJumpToFile(path: string) {
  diffViewerRef.value?.scrollToFile(path)
}

async function handleCreateThread(payload: CreateThreadRequest, onDone: () => void) {
  const repoId = reposApi.activeRepoId.value
  if (!repoId || creatingThread.value) return
  creatingThread.value = true
  try {
    await threadsApi.createNewThread(repoId, payload)
    onDone()
    void commitsApi.loadLog(repoId, { reloadCommit: false })
  } catch (err) {
    showError(errorText(err))
  } finally {
    creatingThread.value = false
  }
}

async function handleJumpFromDrawer(thread: ThreadWithComments) {
  const repoId = reposApi.activeRepoId.value
  if (!repoId) return
  drawerOpen.value = false

  if (commitsApi.selectedCommit.value?.change_id !== thread.change_id) {
    await commitsApi.selectCommit(repoId, thread.change_id)
  }

  await nextTick()
  window.setTimeout(() => {
    diffViewerRef.value?.scrollToThread(
      thread.file_path,
      thread.side,
      thread.start_line ?? undefined,
    )
  }, 80)
}

function openCommitComposer() {
  commitComposerOpen.value = true
  void nextTick(() => {
    document
      .getElementById('commit-threads-section')
      ?.scrollIntoView({ behavior: 'smooth', block: 'center' })
  })
}
</script>

<template>
  <div class="flex h-screen flex-col overflow-hidden bg-[#0b0e14] text-slate-200">
    <TopBar
      :repos="reposApi.repos.value"
      :active-repo="reposApi.activeRepo.value"
      :unresolved-count="reposApi.totalUnresolved.value"
      :drawer-open="drawerOpen"
      :refreshing="refreshing"
      :events-connected="eventsApi.connected.value"
      :events-reconnecting="eventsApi.reconnecting.value"
      :git-busy="gitBusy"
      @select-repo="handleSelectRepo"
      @open-add-repo="openAddRepoModal"
      @toggle-drawer="drawerOpen = !drawerOpen"
      @refresh="handleRefresh"
      @git-fetch="handleGitFetch"
      @git-pull="handleGitPull"
      @git-push="handleGitPush"
    />

    <!-- Success feedback banner -->
    <div
      v-if="toastSuccess"
      class="flex shrink-0 items-start justify-between gap-4 border-b border-emerald-500/30 bg-emerald-500/10 px-4 py-2 text-xs text-emerald-200"
      role="status"
    >
      <div class="min-w-0">
        <div class="font-medium">Command completed</div>
        <pre class="mt-0.5 whitespace-pre-wrap break-words font-mono text-[11px] text-emerald-200/90">{{ toastSuccess }}</pre>
      </div>
      <button
        type="button"
        class="shrink-0 rounded px-1.5 py-0.5 text-[11px] hover:bg-emerald-500/20"
        @click="dismissSuccess"
      >
        Dismiss
      </button>
    </div>

    <!-- Error banner -->
    <div
      v-if="toastError"
      class="flex shrink-0 items-center justify-between gap-4 border-b border-rose-500/35 bg-rose-500/15 px-4 py-2 text-xs text-rose-200"
      role="alert"
    >
      <span class="min-w-0 break-words">{{ toastError }}</span>
      <button
        type="button"
        class="shrink-0 rounded px-1.5 py-0.5 text-[11px] hover:bg-rose-500/20"
        @click="dismissError"
      >
        Dismiss
      </button>
    </div>

    <!-- Empty state: no repos registered -->
    <main
      v-if="reposApi.loaded.value && reposApi.repos.value.length === 0"
      class="flex flex-1 items-center justify-center p-6"
    >
      <div class="max-w-md rounded-xl border border-slate-800/80 bg-[#10141e] p-8 text-center shadow-xl shadow-black/25">
        <div class="mx-auto mb-4 flex h-12 w-12 items-center justify-center rounded-xl bg-indigo-500/15 text-indigo-300 ring-1 ring-inset ring-indigo-500/30">
          <svg class="h-6 w-6" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8">
            <path stroke-linecap="round" stroke-linejoin="round" d="M3 7v10a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2V9a2 2 0 0 0-2-2h-6l-2-2H5a2 2 0 0 0-2 2Z" />
          </svg>
        </div>
        <h1 class="text-base font-semibold text-slate-100">Welcome to Redpen</h1>
        <p class="mt-2 text-xs leading-relaxed text-slate-400">
          Browse Jujutsu commit logs and diffs in your browser, leave inline review comments, and collaborate with AI agents via MCP.
        </p>
        <button
          type="button"
          class="mt-5 rounded-md bg-indigo-500 px-4 py-2 text-xs font-semibold text-white transition hover:bg-indigo-400"
          @click="openAddRepoModal"
        >
          + Add your first JJ repository
        </button>
      </div>
    </main>

    <!-- Main workspace -->
    <div v-else class="flex min-h-0 flex-1 overflow-hidden">
      <CommitList
        :commits="commitsApi.commits.value"
        :selected-commit-id="commitsApi.selectedCommitId.value"
        :revset="commitsApi.revset.value"
        :loading="commitsApi.loadingLog.value"
        :error="commitsApi.logError.value"
        @select-commit="handleSelectCommit"
        @apply-revset="handleApplyRevset"
        @navigate="handleNavigateCommit"
      />

      <main class="min-w-0 flex-1 overflow-y-auto scroll-smooth">
        <div
          v-if="commitsApi.loadingCommit.value && !commitsApi.selectedCommit.value"
          class="space-y-4 p-6"
        >
          <div class="h-28 animate-pulse rounded-lg border border-slate-800/60 bg-slate-800/25"></div>
          <div class="h-64 animate-pulse rounded-lg border border-slate-800/60 bg-slate-800/25"></div>
        </div>

        <div
          v-else-if="commitsApi.commitError.value"
          class="m-6 rounded-lg border border-rose-500/35 bg-rose-500/10 p-4 text-xs text-rose-200"
        >
          <p class="font-medium">Failed to load commit</p>
          <p class="mt-1 font-mono text-[11px] text-rose-300/90 break-words">
            {{ commitsApi.commitError.value }}
          </p>
        </div>

        <template v-else-if="commitsApi.selectedCommit.value">
          <CommitHeader
            :commit="commitsApi.selectedCommit.value"
            :files="commitsApi.commitFiles.value"
            :unresolved-count="commitsApi.unresolvedCount.value"
            :resolved-count="commitsApi.resolvedCount.value"
            :busy="Boolean(jjBusy || gitBusy)"
            @select-parent="handleSelectCommit"
            @jump-to-file="handleJumpToFile"
            @comment-commit="openCommitComposer"
            @set-bookmark="handleSetBookmark"
            @delete-bookmark="handleDeleteBookmark"
            @squash-commit="handleSquashCommit"
            @push-bookmark="handlePushBookmark"
            @push-commit="handlePushCommit"
          />

          <DiffViewer
            ref="diffViewerRef"
            :commit="commitsApi.selectedCommit.value"
            :files="commitsApi.diffFiles.value"
            :threads="threadsApi.threads.value"
            :view-mode="commitsApi.viewMode.value"
            :show-resolved="commitsApi.showResolved.value"
            :loading="commitsApi.loadingDiff.value"
            :error="commitsApi.diffError.value"
            :creating-thread="creatingThread"
            :commit-composer-open="commitComposerOpen"
            @update:view-mode="commitsApi.setViewMode"
            @update:show-resolved="commitsApi.setShowResolved"
            @create-thread="handleCreateThread"
            @close-commit-composer="commitComposerOpen = false"
          />
        </template>

        <div
          v-else
          class="flex h-full items-center justify-center p-6 text-xs text-slate-500"
        >
          Select a commit from the sidebar to review its diff.
        </div>
      </main>
    </div>

    <AddRepoModal
      :open="addRepoOpen"
      :busy="addingRepo"
      :error="addRepoError"
      @close="addRepoOpen = false"
      @submit="handleAddRepo"
    />

    <UnresolvedDrawer
      :open="drawerOpen"
      :threads="threadsApi.unresolvedThreads.value"
      :loading="threadsApi.loadingUnresolved.value"
      :error="threadsApi.unresolvedError.value"
      @close="drawerOpen = false"
      @jump="handleJumpFromDrawer"
    />
  </div>
</template>
