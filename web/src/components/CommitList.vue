<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { getErrorMessage } from '../api/client'
import { useCommits } from '../composables/useCommits'
import { useRepos } from '../composables/useRepos'
import type { Commit } from '../types'
import {
  buildCommitGraph,
  type CommitGraphEdge,
  type CommitGraphRow,
} from '../utils/commitGraph'
import { formatRelativeTime } from '../utils/time'

const { activeRepo, activeRepoId } = useRepos()
const {
  commits,
  revset,
  loading,
  logError,
  selectedCommitId,
  loadCommits,
  selectCommit,
  setCommitBookmark,
  deleteCommitBookmark,
  pushCommitBookmark,
} = useCommits()

const revsetInput = ref(revset.value)
const listRef = ref<HTMLElement | null>(null)

const menuOpenCommitId = ref<string | null>(null)
const bookmarkInput = ref('')
const bookmarkSetting = ref(false)
const bookmarkPushing = ref<string | null>(null)
const bookmarkDeleting = ref<string | null>(null)
const bookmarkError = ref<string | null>(null)
const bookmarkMessage = ref<string | null>(null)

const bookmarkBusy = computed(
  () =>
    bookmarkSetting.value ||
    bookmarkPushing.value !== null ||
    bookmarkDeleting.value !== null,
)

const knownBookmarkNames = computed(() => {
  const names = new Set<string>()
  for (const commit of commits.value) {
    for (const bookmark of commit.bookmarks) {
      names.add(bookmark)
    }
    for (const remoteBookmark of commit.remote_bookmarks ?? []) {
      const at = remoteBookmark.lastIndexOf('@')
      if (at > 0) names.add(remoteBookmark.slice(0, at))
    }
  }
  return Array.from(names).sort((a, b) => a.localeCompare(b))
})

function toggleCommitMenu(commitId: string): void {
  if (menuOpenCommitId.value === commitId) {
    menuOpenCommitId.value = null
    return
  }
  menuOpenCommitId.value = commitId
  bookmarkInput.value = ''
  bookmarkError.value = null
  bookmarkMessage.value = null
  bookmarkPushing.value = null
  bookmarkDeleting.value = null
}

function closeCommitMenu(): void {
  menuOpenCommitId.value = null
}

function otherBookmarkNames(commit: Commit): string[] {
  const current = new Set(commit.bookmarks)
  return knownBookmarkNames.value.filter((name) => !current.has(name))
}

async function setBookmarkOnCommit(
  commit: Commit,
  name: string,
  allowBackwards = false,
): Promise<void> {
  if (bookmarkBusy.value) return
  const repoId = activeRepoId.value
  if (!repoId) return
  const trimmed = name.trim()
  bookmarkError.value = null
  bookmarkMessage.value = null
  if (!trimmed) {
    bookmarkError.value = 'Bookmark name is required.'
    return
  }
  bookmarkSetting.value = true
  try {
    await setCommitBookmark(
      repoId,
      commit.change_id || commit.commit_id,
      trimmed,
      commit.change_id,
      allowBackwards,
    )
    bookmarkInput.value = ''
    bookmarkMessage.value = `Bookmark "${trimmed}" set on this commit.`
  } catch (error) {
    bookmarkError.value = getErrorMessage(error)
  } finally {
    bookmarkSetting.value = false
  }
}

async function pushBookmarkForCommit(commit: Commit, name: string): Promise<void> {
  if (bookmarkBusy.value) return
  const repoId = activeRepoId.value
  if (!repoId) return
  bookmarkPushing.value = name
  bookmarkError.value = null
  bookmarkMessage.value = null
  try {
    const output = await pushCommitBookmark(repoId, name, commit.change_id)
    bookmarkMessage.value = output.trim() || `Pushed bookmark "${name}".`
  } catch (error) {
    bookmarkError.value = getErrorMessage(error)
  } finally {
    bookmarkPushing.value = null
  }
}

async function removeBookmarkFromCommit(commit: Commit, name: string): Promise<void> {
  if (bookmarkBusy.value) return
  const repoId = activeRepoId.value
  if (!repoId) return
  if (
    !window.confirm(
      `Delete bookmark "${name}"? Its deletion will propagate to tracked remotes on the next deleted-bookmark push.`,
    )
  ) {
    return
  }
  bookmarkDeleting.value = name
  bookmarkError.value = null
  bookmarkMessage.value = null
  try {
    await deleteCommitBookmark(repoId, name, commit.change_id)
    bookmarkMessage.value = `Removed bookmark "${name}".`
  } catch (error) {
    bookmarkError.value = getErrorMessage(error)
  } finally {
    bookmarkDeleting.value = null
  }
}

function onDocumentClick(): void {
  if (menuOpenCommitId.value) {
    menuOpenCommitId.value = null
  }
}

watch(activeRepoId, () => {
  menuOpenCommitId.value = null
})

const presets = [
  { label: 'Recent', value: '', title: 'Default recent history' },
  { label: 'Mutable', value: 'mutable()', title: 'Mutable commits' },
  { label: 'Mine', value: 'mine()', title: 'Commits authored by you' },
  { label: 'All Heads', value: 'heads(all())', title: 'All branch heads' },
]

watch(revset, (value) => {
  revsetInput.value = value
})

const placeholderRevset = computed(
  () => activeRepo.value?.default_revset || 'ancestors(@ | heads(all()), 50)',
)

const LANE_WIDTH = 14
const LANE_COLORS = [
  '#fb7185',
  '#60a5fa',
  '#34d399',
  '#fbbf24',
  '#c084fc',
  '#22d3ee',
  '#f97316',
  '#a3e635',
]
const emptyGraphRow: CommitGraphRow = {
  commitId: '',
  nodeLane: 0,
  laneCount: 1,
  incoming: [],
  outgoing: [],
  through: [],
}

const commitGraph = computed(() => buildCommitGraph(commits.value))
const commitGraphWidth = computed(
  () => Math.max(1, commitGraph.value.maxLanes) * LANE_WIDTH,
)
const commitGraphRows = computed(() => {
  const map = new Map<string, CommitGraphRow>()
  for (const row of commitGraph.value.rows) {
    map.set(row.commitId, row)
  }
  return map
})

function graphRow(commit: Commit): CommitGraphRow {
  return commitGraphRows.value.get(commit.commit_id) ?? emptyGraphRow
}

function laneX(lane: number): number {
  return lane * LANE_WIDTH + LANE_WIDTH / 2
}

function laneColor(lane: number): string {
  const index = ((lane % LANE_COLORS.length) + LANE_COLORS.length) % LANE_COLORS.length
  return LANE_COLORS[index]
}

function incomingPath(edge: CommitGraphEdge): string {
  const x1 = laneX(edge.from)
  const x2 = laneX(edge.to)
  if (x1 === x2) return `M ${x1} 0 L ${x2} 50`
  return `M ${x1} 0 C ${x1} 25 ${x2} 25 ${x2} 50`
}

function outgoingPath(edge: CommitGraphEdge): string {
  const x1 = laneX(edge.from)
  const x2 = laneX(edge.to)
  if (x1 === x2) return `M ${x1} 50 L ${x2} 100`
  return `M ${x1} 50 C ${x1} 75 ${x2} 75 ${x2} 100`
}

function applyRevset(value: string = revsetInput.value): void {
  const repoId = activeRepoId.value
  if (!repoId) return
  void loadCommits(repoId, { revset: value.trim() })
}

function selectPreset(value: string): void {
  revsetInput.value = value
  applyRevset(value)
}

function isPresetActive(value: string): boolean {
  return revset.value.trim() === value
}

function otherWorkingCopyWorkspaces(commit: Commit): string[] {
  const copies = commit.working_copies ?? []
  if (copies.length === 0) return []
  const activeName = activeRepo.value?.workspace_name || ''
  return copies.filter((name) => {
    if (!commit.current_working_copy) return true
    if (activeName) return name !== activeName
    return copies.length > 1
  })
}

function descriptionFirstLine(description: string): string {
  const first = (description || '').split('\n')[0]?.trim() ?? ''
  return first
}

function selectCommitRow(commit: Commit): void {
  const repoId = activeRepoId.value
  if (!repoId) return
  void selectCommit(repoId, commit.commit_id)
}

function moveSelection(delta: number): boolean {
  if (commits.value.length === 0) return false
  const currentIndex = commits.value.findIndex(
    (commit) => commit.commit_id === selectedCommitId.value,
  )
  let nextIndex: number
  if (currentIndex === -1) {
    nextIndex = delta > 0 ? 0 : commits.value.length - 1
  } else {
    nextIndex = Math.min(commits.value.length - 1, Math.max(0, currentIndex + delta))
  }
  if (nextIndex === currentIndex) return false
  selectCommitRow(commits.value[nextIndex])
  return true
}

function isTypingTarget(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false
  const tag = target.tagName
  if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') return true
  if (target.isContentEditable) return true
  return Boolean(target.closest('[contenteditable="true"]'))
}

function onGlobalKeydown(event: KeyboardEvent): void {
  if (event.key === 'Escape' && menuOpenCommitId.value) {
    menuOpenCommitId.value = null
    return
  }
  if (event.metaKey || event.ctrlKey || event.altKey) return
  if (event.defaultPrevented) return
  if (isTypingTarget(event.target)) return
  if (event.key === 'j' || event.key === 'ArrowDown') {
    if (moveSelection(1)) event.preventDefault()
  } else if (event.key === 'k' || event.key === 'ArrowUp') {
    if (moveSelection(-1)) event.preventDefault()
  } else if (event.key === 'Escape') {
    closeCommitMenu()
  }
}

function scrollSelectedIntoView(): void {
  const id = selectedCommitId.value
  if (!id || !listRef.value) return
  const escaped = typeof CSS !== 'undefined' && CSS.escape ? CSS.escape(id) : id
  const row = listRef.value.querySelector<HTMLElement>(`[data-commit-id="${escaped}"]`)
  if (row) {
    row.scrollIntoView({ block: 'nearest' })
  }
}

watch([selectedCommitId, commits], () => {
  void nextTick(scrollSelectedIntoView)
})

onMounted(() => {
  window.addEventListener('keydown', onGlobalKeydown)
  document.addEventListener('click', onDocumentClick)
})

onUnmounted(() => {
  window.removeEventListener('keydown', onGlobalKeydown)
  document.removeEventListener('click', onDocumentClick)
})
</script>

<template>
  <aside
    class="flex h-full min-h-0 w-72 shrink-0 flex-col border-r border-zinc-800 bg-zinc-950/90 sm:w-80 xl:w-96"
  >
    <div class="shrink-0 space-y-2.5 border-b border-zinc-800 p-3">
      <form @submit.prevent="applyRevset()">
        <div class="relative">
          <svg
            class="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-zinc-600"
            viewBox="0 0 20 20"
            fill="currentColor"
            aria-hidden="true"
          >
            <path
              fill-rule="evenodd"
              d="M8 4a4 4 0 100 8 4 4 0 000-8zM2 8a6 6 0 1110.89 3.476l4.817 4.817a1 1 0 01-1.414 1.414l-4.816-4.816A6 6 0 012 8z"
              clip-rule="evenodd"
            />
          </svg>
          <input
            v-model="revsetInput"
            type="text"
            spellcheck="false"
            autocomplete="off"
            :placeholder="placeholderRevset"
            :title="`Revset filter — press Enter to apply. Default: ${placeholderRevset}`"
            class="block w-full rounded-md border border-zinc-800 bg-zinc-900/80 py-1.5 pl-8 pr-12 font-mono text-xs text-zinc-100 placeholder:text-zinc-600 focus:border-red-500/60 focus:outline-none focus:ring-1 focus:ring-red-500/30"
          />
          <span
            class="pointer-events-none absolute right-2 top-1/2 -translate-y-1/2 rounded border border-zinc-700 px-1 font-mono text-[10px] text-zinc-500"
          >
            ↵
          </span>
        </div>
      </form>

      <div class="flex flex-wrap items-center gap-1">
        <button
          v-for="preset in presets"
          :key="preset.label"
          type="button"
          :title="`${preset.title}${preset.value ? ` — ${preset.value}` : ''}`"
          class="rounded-full border px-2 py-0.5 text-[11px] font-medium transition-colors"
          :class="
            isPresetActive(preset.value)
              ? 'border-red-500/50 bg-red-500/15 text-red-200'
              : 'border-zinc-800 bg-zinc-900/60 text-zinc-400 hover:border-zinc-700 hover:bg-zinc-800 hover:text-zinc-200'
          "
          @click="selectPreset(preset.value)"
        >
          {{ preset.label }}
        </button>
        <span
          v-if="loading"
          class="ml-auto inline-flex items-center gap-1 text-[10px] text-zinc-500"
        >
          <svg class="h-3 w-3 animate-spin" viewBox="0 0 24 24" fill="none" aria-hidden="true">
            <circle class="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" stroke-width="4" />
            <path class="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8v4a4 4 0 00-4 4H4z" />
          </svg>
          Loading
        </span>
      </div>
    </div>

    <div
      v-if="logError"
      class="shrink-0 border-b border-rose-500/20 bg-rose-500/10 px-3 py-2 text-[11px] text-rose-300"
      role="alert"
    >
      {{ logError }}
    </div>

    <div ref="listRef" class="min-h-0 flex-1 overflow-y-auto">
      <div v-if="loading && commits.length === 0" class="space-y-2 p-3">
        <div v-for="n in 6" :key="n" class="animate-pulse rounded-md border border-zinc-900 bg-zinc-900/50 p-3">
          <div class="flex gap-2">
            <div class="h-3 w-16 rounded bg-zinc-800"></div>
            <div class="h-3 w-12 rounded bg-zinc-800/70"></div>
          </div>
          <div class="mt-2 h-3 w-4/5 rounded bg-zinc-800/70"></div>
          <div class="mt-2 h-2.5 w-16 rounded bg-zinc-900"></div>
        </div>
      </div>

      <div
        v-else-if="!loading && commits.length === 0"
        class="flex h-full flex-col items-center justify-center gap-2 p-6 text-center"
      >
        <svg class="h-7 w-7 text-zinc-700" viewBox="0 0 20 20" fill="currentColor" aria-hidden="true">
          <path
            fill-rule="evenodd"
            d="M3 5a2 2 0 012-2h10a2 2 0 012 2v10a2 2 0 01-2 2H5a2 2 0 01-2-2V5zm3 1a1 1 0 000 2h8a1 1 0 100-2H6zm0 4a1 1 0 100 2h5a1 1 0 100-2H6z"
            clip-rule="evenodd"
          />
        </svg>
        <p class="text-xs font-medium text-zinc-400">No commits match this revset</p>
        <p class="text-[11px] text-zinc-600">
          Try a preset such as Recent or All Heads, or adjust the revset filter above.
        </p>
      </div>

      <div
        v-for="commit in commits"
        :key="commit.commit_id"
        role="button"
        tabindex="0"
        :data-commit-id="commit.commit_id"
        class="group relative flex w-full cursor-pointer items-stretch gap-2 border-b border-zinc-900/80 px-3 text-left transition-colors"
        :class="
          commit.commit_id === selectedCommitId
            ? 'bg-zinc-800/70'
            : 'hover:bg-zinc-900/70'
        "
        @click="selectCommitRow(commit)"
        @keydown.enter.self.prevent="selectCommitRow(commit)"
        @keydown.space.self.prevent="selectCommitRow(commit)"
      >
        <span
          v-if="commit.commit_id === selectedCommitId"
          class="absolute inset-y-0 left-0 w-0.5 bg-red-500"
          aria-hidden="true"
        ></span>

        <div
          class="relative shrink-0 self-stretch"
          :style="{ width: `${commitGraphWidth}px` }"
          aria-hidden="true"
        >
          <svg
            class="absolute inset-0 h-full w-full overflow-visible"
            :viewBox="`0 0 ${commitGraphWidth} 100`"
            preserveAspectRatio="none"
          >
            <line
              v-for="lane in graphRow(commit).through"
              :key="`through-${commit.commit_id}-${lane}`"
              :x1="laneX(lane)"
              :x2="laneX(lane)"
              y1="0"
              y2="100"
              :stroke="laneColor(lane)"
              stroke-width="1.5"
              stroke-linecap="round"
            />
            <path
              v-for="(edge, edgeIndex) in graphRow(commit).incoming"
              :key="`in-${commit.commit_id}-${edgeIndex}`"
              :d="incomingPath(edge)"
              fill="none"
              :stroke="laneColor(edge.from)"
              stroke-width="1.5"
              stroke-linecap="round"
            />
            <path
              v-for="(edge, edgeIndex) in graphRow(commit).outgoing"
              :key="`out-${commit.commit_id}-${edgeIndex}`"
              :d="outgoingPath(edge)"
              fill="none"
              :stroke="laneColor(edge.to)"
              stroke-width="1.5"
              stroke-linecap="round"
            />
          </svg>
          <span
            class="absolute rounded-full border-2 border-zinc-950"
            :class="
              commit.current_working_copy
                ? 'h-3 w-3 shadow-[0_0_0_2px_rgba(252,211,77,0.65)]'
                : (commit.working_copies?.length ?? 0) > 0
                  ? 'h-2.5 w-2.5 shadow-[0_0_0_2px_rgba(56,189,248,0.55)]'
                  : 'h-2 w-2'
            "
            :style="{
              left: `${laneX(graphRow(commit).nodeLane)}px`,
              top: '50%',
              transform: 'translate(-50%, -50%)',
              backgroundColor: laneColor(graphRow(commit).nodeLane),
            }"
          ></span>
        </div>

        <div class="min-w-0 flex-1 py-2.5">
        <span class="flex items-center gap-1.5">
          <span
            v-if="commit.current_working_copy"
            class="inline-flex h-4 min-w-4 shrink-0 items-center justify-center rounded bg-amber-500/20 px-1 font-mono text-[10px] font-bold leading-none text-amber-300 ring-1 ring-inset ring-amber-500/30"
            :title="
              activeRepo?.workspace_name
                ? `Working copy (@) — workspace ${activeRepo.workspace_name}`
                : 'Working copy (@)'
            "
          >
            @
          </span>
          <span
            v-for="workspace in otherWorkingCopyWorkspaces(commit)"
            :key="`wc-${workspace}`"
            class="inline-flex h-4 shrink-0 items-center justify-center rounded border border-zinc-700 bg-zinc-800/70 px-1 font-mono text-[10px] font-medium leading-none text-zinc-300"
            :title="`Working copy of workspace ${workspace}`"
          >
            {{ workspace }}@
          </span>
          <span
            class="shrink-0 font-mono text-xs font-semibold"
            :class="commit.commit_id === selectedCommitId ? 'text-rose-300' : 'text-rose-400/90'"
            :title="`Change ID: ${commit.change_id}`"
          >
            {{ commit.change_id_short }}
          </span>
          <span
            class="shrink-0 font-mono text-[10px] text-zinc-500"
            :title="`Commit ID: ${commit.commit_id}`"
          >
            {{ commit.commit_id_short }}
          </span>

          <span class="ml-auto flex shrink-0 items-center gap-1">
            <span
              v-if="commit.unresolved_count > 0"
              class="inline-flex shrink-0 items-center gap-0.5 rounded-full bg-rose-500/20 px-1.5 py-0.5 text-[10px] font-semibold leading-none text-rose-300 ring-1 ring-inset ring-rose-500/40"
              :title="`${commit.unresolved_count} unresolved comment${commit.unresolved_count === 1 ? '' : 's'}`"
            >
              <svg class="h-2.5 w-2.5" viewBox="0 0 20 20" fill="currentColor" aria-hidden="true">
                <path
                  fill-rule="evenodd"
                  d="M18 10c0 3.866-3.582 7-8 7a9.06 9.06 0 01-2.347-.306c-.584.296-1.925.864-4.181 1.234.2-.425.7-1.847.91-2.6C3.23 14.19 2 12.22 2 10c0-3.866 3.582-7 8-7s8 3.134 8 7z"
                  clip-rule="evenodd"
                />
              </svg>
              {{ commit.unresolved_count }}
            </span>
            <button
              type="button"
              class="inline-flex h-5 w-5 items-center justify-center rounded text-zinc-500 transition-colors hover:bg-zinc-800 hover:text-zinc-200"
              :class="menuOpenCommitId === commit.commit_id ? 'bg-zinc-800 text-zinc-200' : ''"
              :aria-expanded="menuOpenCommitId === commit.commit_id"
              aria-haspopup="menu"
              title="Commit actions"
              aria-label="Commit actions"
              @click.stop="toggleCommitMenu(commit.commit_id)"
            >
              <svg class="h-3.5 w-3.5" viewBox="0 0 20 20" fill="currentColor" aria-hidden="true">
                <circle cx="10" cy="4" r="1.5" />
                <circle cx="10" cy="10" r="1.5" />
                <circle cx="10" cy="16" r="1.5" />
              </svg>
            </button>
          </span>
        </span>

        <span
          v-if="
            commit.empty ||
            commit.bookmarks.length > 0 ||
            (commit.remote_bookmarks?.length ?? 0) > 0 ||
            commit.tags.length > 0
          "
          class="mt-1.5 flex flex-wrap gap-1"
        >
          <span
            v-if="commit.empty"
            class="max-w-full shrink-0 rounded border border-zinc-600/60 bg-zinc-800/60 px-1.5 py-0.5 text-[10px] font-medium leading-tight text-zinc-300"
            title="Empty commit (no file changes)"
          >
            empty
          </span>
          <span
            v-for="bookmark in commit.bookmarks"
            :key="`b-${bookmark}`"
            class="max-w-full truncate rounded border border-sky-500/30 bg-sky-500/10 px-1.5 py-0.5 text-[10px] font-medium leading-tight text-sky-300"
            :title="`Bookmark: ${bookmark}`"
          >
            {{ bookmark }}
          </span>
          <span
            v-for="remoteBookmark in commit.remote_bookmarks"
            :key="`rb-${remoteBookmark}`"
            class="max-w-full truncate rounded border border-teal-500/30 bg-teal-500/10 px-1.5 py-0.5 text-[10px] font-medium leading-tight text-teal-300"
            :title="`Remote bookmark: ${remoteBookmark}`"
          >
            {{ remoteBookmark }}
          </span>
          <span
            v-for="tag in commit.tags"
            :key="`t-${tag}`"
            class="max-w-full truncate rounded border border-violet-500/30 bg-violet-500/10 px-1.5 py-0.5 text-[10px] font-medium leading-tight text-violet-300"
            :title="`Tag: ${tag}`"
          >
            {{ tag }}
          </span>
        </span>

        <span class="mt-1.5 block truncate text-sm leading-snug">
          <span v-if="descriptionFirstLine(commit.description)" class="text-zinc-200">
            {{ descriptionFirstLine(commit.description) }}
          </span>
          <span v-else class="italic text-zinc-500">(no description set)</span>
        </span>

        <span class="mt-1.5 flex items-center gap-2 text-[11px] text-zinc-500">
          <span class="truncate">{{ commit.author_name }}</span>
          <span class="ml-auto shrink-0" :title="commit.author_timestamp">
            {{ formatRelativeTime(commit.author_timestamp) }}
          </span>
        </span>
        </div>

        <div
          v-if="menuOpenCommitId === commit.commit_id"
          class="absolute right-2 top-10 z-30 w-72 max-w-[calc(100%-1rem)] space-y-2.5 rounded-lg border border-zinc-700/80 bg-zinc-900 p-2.5 text-left shadow-2xl shadow-black/60"
          role="menu"
          @click.stop
        >
          <div>
            <div class="mb-1.5 text-[10px] font-semibold uppercase tracking-wider text-zinc-500">
              Bookmarks on this commit
            </div>
            <p
              v-if="commit.bookmarks.length === 0"
              class="rounded-md border border-dashed border-zinc-800 px-2 py-1.5 text-[11px] italic text-zinc-500"
            >
              No bookmarks on this commit.
            </p>
            <div v-else class="space-y-1">
              <div
                v-for="bookmark in commit.bookmarks"
                :key="`menu-bookmark-${bookmark}`"
                class="flex items-center gap-1.5 rounded-md border border-zinc-800 bg-zinc-950/60 px-2 py-1"
              >
                <span
                  class="min-w-0 flex-1 truncate font-mono text-[11px] font-medium text-sky-300"
                  :title="bookmark"
                >
                  {{ bookmark }}
                </span>
                <button
                  type="button"
                  class="rounded border border-emerald-500/40 bg-emerald-500/10 px-1.5 py-0.5 text-[10px] font-medium text-emerald-200 transition-colors hover:border-emerald-500/60 hover:bg-emerald-500/20 disabled:cursor-not-allowed disabled:opacity-50"
                  :disabled="bookmarkBusy"
                  @click="pushBookmarkForCommit(commit, bookmark)"
                >
                  {{ bookmarkPushing === bookmark ? 'Pushing...' : 'Push' }}
                </button>
                <button
                  type="button"
                  class="rounded border border-zinc-700/80 bg-zinc-900 px-1.5 py-0.5 text-[10px] font-medium text-zinc-400 transition-colors hover:border-rose-500/40 hover:bg-rose-500/10 hover:text-rose-300 disabled:cursor-not-allowed disabled:opacity-50"
                  :disabled="bookmarkBusy"
                  @click="removeBookmarkFromCommit(commit, bookmark)"
                >
                  {{ bookmarkDeleting === bookmark ? 'Removing...' : 'Remove' }}
                </button>
              </div>
            </div>
          </div>

          <div v-if="otherBookmarkNames(commit).length > 0">
            <div class="mb-1.5 text-[10px] font-semibold uppercase tracking-wider text-zinc-500">
              Set existing bookmark
            </div>
            <div class="flex flex-wrap gap-1">
              <button
                v-for="name in otherBookmarkNames(commit)"
                :key="`move-bookmark-${name}`"
                type="button"
                class="max-w-full truncate rounded border border-zinc-700/80 bg-zinc-950 px-1.5 py-0.5 font-mono text-[10px] text-zinc-300 transition-colors hover:border-sky-500/50 hover:bg-sky-500/10 hover:text-sky-200 disabled:cursor-not-allowed disabled:opacity-50"
                :disabled="bookmarkBusy"
                :title="`Move bookmark ${name} to this commit`"
                @click="setBookmarkOnCommit(commit, name, true)"
              >
                {{ name }}
              </button>
            </div>
          </div>

          <form class="space-y-1.5" @submit.prevent="setBookmarkOnCommit(commit, bookmarkInput)">
            <label
              :for="`bookmark-name-${commit.commit_id}`"
              class="block text-[10px] font-semibold uppercase tracking-wider text-zinc-500"
            >
              New bookmark name
            </label>
            <div class="flex items-center gap-1.5">
              <input
                :id="`bookmark-name-${commit.commit_id}`"
                v-model="bookmarkInput"
                type="text"
                spellcheck="false"
                autocomplete="off"
                placeholder="e.g. feature/my-change"
                class="block min-w-0 flex-1 rounded-md border border-zinc-700 bg-zinc-950 px-2 py-1 font-mono text-[11px] text-zinc-100 placeholder:text-zinc-600 focus:border-sky-500/60 focus:outline-none focus:ring-1 focus:ring-sky-500/30 disabled:opacity-60"
                :disabled="bookmarkBusy"
              />
              <button
                type="submit"
                class="shrink-0 rounded-md bg-sky-600 px-2.5 py-1 text-[11px] font-semibold text-white transition-colors hover:bg-sky-500 disabled:cursor-not-allowed disabled:opacity-50"
                :disabled="bookmarkBusy || !bookmarkInput.trim()"
              >
                {{ bookmarkSetting ? 'Setting...' : 'Set' }}
              </button>
            </div>
          </form>

          <p
            v-if="bookmarkError"
            class="rounded border border-rose-500/30 bg-rose-500/10 px-2 py-1.5 text-[11px] text-rose-300"
            role="alert"
          >
            {{ bookmarkError }}
          </p>
          <pre
            v-if="bookmarkMessage"
            class="max-h-24 overflow-auto whitespace-pre-wrap break-words rounded border border-emerald-500/30 bg-emerald-500/10 px-2 py-1.5 font-mono text-[10px] text-emerald-200"
          >{{ bookmarkMessage }}</pre>
        </div>
      </div>
    </div>
  </aside>
</template>
