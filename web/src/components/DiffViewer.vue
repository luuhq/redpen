<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import type { DiffViewMode } from '../composables/useCommits'
import { useCommits } from '../composables/useCommits'
import type { Commit, DiffFile, ThreadWithComments } from '../types'
import CommentThread from './CommentThread.vue'
import DiffFileCard from './DiffFileCard.vue'

const props = defineProps<{
  files: DiffFile[]
  threads: ThreadWithComments[]
  commit: Commit
  loading: boolean
  error: string | null
}>()

const { viewMode, showResolved } = useCommits()

const collapsedFiles = ref<Set<string>>(new Set())

const resolvedThreadCount = computed(
  () => props.threads.filter((thread) => thread.status === 'resolved').length,
)

watch(
  () => props.commit.commit_id,
  () => {
    collapsedFiles.value = new Set()
  },
)

function fileKey(file: DiffFile, index: number): string {
  return `${index}:${file.old_path}->${file.new_path}`
}

function setViewMode(mode: DiffViewMode): void {
  viewMode.value = mode
}

function onShowResolvedChange(event: Event): void {
  const target = event.target as HTMLInputElement
  showResolved.value = target.checked
}

function toggleFile(key: string): void {
  const next = new Set(collapsedFiles.value)
  if (next.has(key)) {
    next.delete(key)
  } else {
    next.add(key)
  }
  collapsedFiles.value = next
}

function collapseAll(): void {
  collapsedFiles.value = new Set(props.files.map((file, index) => fileKey(file, index)))
}

function expandAll(): void {
  collapsedFiles.value = new Set()
}

const unmatchedGroups = computed(() => {
  const paths = new Set<string>()
  for (const file of props.files) {
    if (file.new_path) paths.add(file.new_path)
    if (file.old_path) paths.add(file.old_path)
  }
  const map = new Map<string, ThreadWithComments[]>()
  for (const thread of props.threads) {
    if (thread.side === 'commit') continue
    if (!thread.file_path) continue
    if (!showResolved.value && thread.status === 'resolved') continue
    if (paths.has(thread.file_path)) continue
    const existing = map.get(thread.file_path)
    if (existing) {
      existing.push(thread)
    } else {
      map.set(thread.file_path, [thread])
    }
  }
  return Array.from(map.entries()).map(([filePath, threads]) => ({ filePath, threads }))
})
</script>

<template>
  <div class="min-h-0">
    <!-- Diff controls bar -->
    <div
      class="sticky top-0 z-30 flex h-12 items-center gap-2 border-b border-zinc-800 bg-zinc-950/95 px-3 backdrop-blur sm:gap-3 sm:px-4"
    >
      <div class="inline-flex items-center rounded-md border border-zinc-800 bg-zinc-900 p-0.5">
        <button
          type="button"
          class="rounded px-2.5 py-1 text-[11px] font-medium transition-colors"
          :class="
            viewMode === 'unified'
              ? 'bg-zinc-700/80 text-zinc-100 shadow-sm'
              : 'text-zinc-400 hover:text-zinc-200'
          "
          @click="setViewMode('unified')"
        >
          Unified
        </button>
        <button
          type="button"
          class="rounded px-2.5 py-1 text-[11px] font-medium transition-colors"
          :class="
            viewMode === 'split'
              ? 'bg-zinc-700/80 text-zinc-100 shadow-sm'
              : 'text-zinc-400 hover:text-zinc-200'
          "
          @click="setViewMode('split')"
        >
          Split
        </button>
      </div>

      <label
        class="inline-flex cursor-pointer select-none items-center gap-1.5 rounded-md px-1.5 py-1 text-[11px] text-zinc-300 hover:bg-zinc-900"
      >
        <input
          type="checkbox"
          class="h-3.5 w-3.5 rounded border-zinc-600 bg-zinc-900 accent-red-500"
          :checked="showResolved"
          @change="onShowResolvedChange"
        />
        Show resolved
        <span
          v-if="resolvedThreadCount > 0"
          class="inline-flex min-w-4 items-center justify-center rounded-full bg-zinc-800 px-1 py-0.5 text-[10px] font-semibold leading-none text-zinc-400"
        >
          {{ resolvedThreadCount }}
        </span>
      </label>

      <div class="ml-auto flex items-center gap-1.5">
        <button
          type="button"
          class="rounded-md border border-zinc-800 bg-zinc-900 px-2 py-1 text-[11px] font-medium text-zinc-300 transition-colors hover:border-zinc-700 hover:bg-zinc-800 disabled:opacity-40"
          :disabled="files.length === 0"
          @click="collapseAll"
        >
          Collapse all
        </button>
        <button
          type="button"
          class="rounded-md border border-zinc-800 bg-zinc-900 px-2 py-1 text-[11px] font-medium text-zinc-300 transition-colors hover:border-zinc-700 hover:bg-zinc-800 disabled:opacity-40"
          :disabled="files.length === 0"
          @click="expandAll"
        >
          Expand all
        </button>
      </div>
    </div>

    <div class="space-y-4 p-3 sm:p-4 lg:p-5">
      <div
        v-if="loading"
        class="flex items-center gap-2 rounded-lg border border-zinc-800 bg-zinc-900/40 px-3 py-2 text-xs text-zinc-400"
      >
        <svg class="h-3.5 w-3.5 animate-spin" viewBox="0 0 24 24" fill="none" aria-hidden="true">
          <circle class="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" stroke-width="4" />
          <path class="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8v4a4 4 0 00-4 4H4z" />
        </svg>
        Loading diff...
      </div>

      <div
        v-if="error"
        class="rounded-lg border border-rose-500/30 bg-rose-500/10 px-4 py-3 text-xs text-rose-200"
        role="alert"
      >
        <div class="font-semibold">Could not load diff</div>
        <div class="mt-1 break-words text-rose-300/90">{{ error }}</div>
      </div>

      <div
        v-if="!loading && !error && files.length === 0"
        class="flex flex-col items-center justify-center gap-2 rounded-lg border border-dashed border-zinc-800 bg-zinc-900/20 px-6 py-12 text-center"
      >
        <svg class="h-8 w-8 text-zinc-700" viewBox="0 0 20 20" fill="currentColor" aria-hidden="true">
          <path
            fill-rule="evenodd"
            d="M4 4a2 2 0 012-2h4l2 2h2a2 2 0 012 2v8a2 2 0 01-2 2H6a2 2 0 01-2-2V4zm3 5a1 1 0 011-1h4a1 1 0 110 2H8a1 1 0 01-1-1zm1 3a1 1 0 100 2h2a1 1 0 100-2H8z"
            clip-rule="evenodd"
          />
        </svg>
        <p class="text-sm font-medium text-zinc-300">No changes in this commit</p>
        <p class="max-w-sm text-xs text-zinc-500">
          This commit is empty or its diff has no file changes. You can still leave a commit-level comment above.
        </p>
      </div>

      <template v-for="(file, index) in files" :key="fileKey(file, index)">
        <DiffFileCard
          :file="file"
          :threads="threads"
          :commit="commit"
          :view-mode="viewMode"
          :show-resolved="showResolved"
          :collapsed="collapsedFiles.has(fileKey(file, index))"
          @toggle-collapse="toggleFile(fileKey(file, index))"
        />
      </template>

      <!-- Threads anchored to paths that are not part of this diff -->
      <section
        v-if="unmatchedGroups.length > 0"
        class="space-y-3 rounded-lg border border-amber-500/20 bg-amber-500/[0.03] p-3"
      >
        <h3 class="text-[11px] font-semibold uppercase tracking-wider text-amber-400/80">
          Threads on files not in this diff
        </h3>
        <div v-for="group in unmatchedGroups" :key="group.filePath" class="space-y-2">
          <div class="font-mono text-[11px] text-zinc-400">{{ group.filePath }}</div>
          <CommentThread
            v-for="thread in group.threads"
            :key="thread.id"
            :thread="thread"
            :current-commit="commit"
          />
        </div>
      </section>
    </div>
  </div>
</template>
