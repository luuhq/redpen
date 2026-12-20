<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { useCommits } from '../composables/useCommits'
import { useRepos } from '../composables/useRepos'
import type { Commit } from '../types'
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
} = useCommits()

const revsetInput = ref(revset.value)
const listRef = ref<HTMLElement | null>(null)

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
  () => activeRepo.value?.default_revset || 'ancestors(@, 50) | heads(all())',
)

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
  if (event.metaKey || event.ctrlKey || event.altKey) return
  if (event.defaultPrevented) return
  if (isTypingTarget(event.target)) return
  if (event.key === 'j' || event.key === 'ArrowDown') {
    if (moveSelection(1)) event.preventDefault()
  } else if (event.key === 'k' || event.key === 'ArrowUp') {
    if (moveSelection(-1)) event.preventDefault()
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
})

onUnmounted(() => {
  window.removeEventListener('keydown', onGlobalKeydown)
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

      <button
        v-for="commit in commits"
        :key="commit.commit_id"
        type="button"
        :data-commit-id="commit.commit_id"
        class="group relative block w-full border-b border-zinc-900/80 px-3 py-2.5 text-left transition-colors"
        :class="
          commit.commit_id === selectedCommitId
            ? 'bg-zinc-800/70'
            : 'hover:bg-zinc-900/70'
        "
        @click="selectCommitRow(commit)"
      >
        <span
          v-if="commit.commit_id === selectedCommitId"
          class="absolute inset-y-0 left-0 w-0.5 bg-red-500"
          aria-hidden="true"
        ></span>

        <span class="flex items-center gap-1.5">
          <span
            v-if="commit.current_working_copy"
            class="inline-flex h-4 min-w-4 shrink-0 items-center justify-center rounded bg-amber-500/20 px-1 font-mono text-[10px] font-bold leading-none text-amber-300 ring-1 ring-inset ring-amber-500/30"
            title="Working copy (@)"
          >
            @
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

          <span
            v-if="commit.unresolved_count > 0"
            class="ml-auto inline-flex shrink-0 items-center gap-0.5 rounded-full bg-rose-500/20 px-1.5 py-0.5 text-[10px] font-semibold leading-none text-rose-300 ring-1 ring-inset ring-rose-500/40"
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
      </button>
    </div>
  </aside>
</template>
