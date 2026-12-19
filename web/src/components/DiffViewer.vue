<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import type {
  Commit,
  CreateThreadRequest,
  DiffFile,
  ThreadWithComments,
  ViewMode,
} from '../types'
import { diffFileDomId, diffLineDomId } from '../lib/format'
import CommentComposer from './CommentComposer.vue'
import CommentThread from './CommentThread.vue'
import DiffFileCard from './DiffFileCard.vue'

const props = defineProps<{
  commit: Commit
  files: DiffFile[]
  threads: ThreadWithComments[]
  viewMode: ViewMode
  showResolved: boolean
  loading?: boolean
  error?: string | null
  creatingThread?: boolean
  commitComposerOpen?: boolean
}>()

const emit = defineEmits<{
  'update:viewMode': [mode: ViewMode]
  'update:view-mode': [mode: ViewMode]
  'update:showResolved': [value: boolean]
  'update:show-resolved': [value: boolean]
  'create-thread': [payload: CreateThreadRequest, onDone: () => void]
  'close-commit-composer': []
}>()

const collapsed = ref<Record<string, boolean>>({})
const highlightedLineKey = ref<string | null>(null)
let highlightTimer: number | null = null

function clearHighlight() {
  highlightedLineKey.value = null
  if (highlightTimer !== null) {
    window.clearTimeout(highlightTimer)
    highlightTimer = null
  }
}

function flashLine(key: string) {
  clearHighlight()
  highlightedLineKey.value = key
  highlightTimer = window.setTimeout(() => {
    highlightedLineKey.value = null
    highlightTimer = null
  }, 2200)
}

onBeforeUnmount(() => {
  if (highlightTimer !== null) window.clearTimeout(highlightTimer)
})

watch(
  () => props.commit.commit_id,
  () => {
    collapsed.value = {}
    clearHighlight()
  },
)

function updateViewMode(mode: ViewMode) {
  emit('update:viewMode', mode)
  emit('update:view-mode', mode)
}

function updateShowResolved(value: boolean) {
  emit('update:showResolved', value)
  emit('update:show-resolved', value)
}

interface FileEntry {
  file: DiffFile
  path: string
  key: string
}

const entries = computed<FileEntry[]>(() =>
  props.files.map((file, index) => {
    const path = file.new_path || file.old_path || '(unknown file)'
    return { file, path, key: `${path}#${index}` }
  }),
)

function fileMatchesPath(entry: FileEntry, path: string): boolean {
  return (
    entry.path === path ||
    entry.file.new_path === path ||
    entry.file.old_path === path
  )
}

function threadsForEntry(entry: FileEntry): ThreadWithComments[] {
  return props.threads.filter((thread) => {
    if (thread.side === 'commit') return false
    return (
      thread.file_path === entry.path ||
      (entry.file.new_path !== '' && thread.file_path === entry.file.new_path) ||
      (entry.file.old_path !== '' && thread.file_path === entry.file.old_path)
    )
  })
}

function threadIsRendered(thread: ThreadWithComments): boolean {
  if (thread.side === 'commit') return true
  const matchingEntries = entries.value.filter((entry) =>
    fileMatchesPath(entry, thread.file_path),
  )
  if (matchingEntries.length === 0) return false
  if (thread.side === 'file' || !thread.start_line) return true
  const anchor = thread.end_line ?? thread.start_line
  for (const entry of matchingEntries) {
    for (const hunk of entry.file.hunks) {
      for (const line of hunk.lines) {
        if (line.type === 'no_newline') continue
        if (thread.side === 'old') {
          if (line.old_line === anchor && line.type !== 'add') return true
        } else if (line.new_line === anchor && line.type !== 'delete') {
          return true
        }
      }
    }
  }
  return false
}

const orphanThreads = computed(() =>
  props.threads.filter(
    (thread) =>
      thread.side !== 'commit' &&
      (props.showResolved || thread.status !== 'resolved') &&
      !threadIsRendered(thread),
  ),
)

const commitThreads = computed(() =>
  props.threads.filter(
    (thread) =>
      thread.side === 'commit' &&
      (props.showResolved || thread.status !== 'resolved'),
  ),
)

const hasAnyContent = computed(
  () =>
    entries.value.length > 0 ||
    commitThreads.value.length > 0 ||
    orphanThreads.value.length > 0 ||
    !!props.commitComposerOpen,
)

function isCollapsed(key: string): boolean {
  return collapsed.value[key] === true
}

function toggleCollapse(key: string) {
  collapsed.value = {
    ...collapsed.value,
    [key]: !collapsed.value[key],
  }
}

function collapseAll() {
  const next: Record<string, boolean> = {}
  for (const entry of entries.value) next[entry.key] = true
  collapsed.value = next
}

function expandAll() {
  collapsed.value = {}
}

function expandPaths(path: string) {
  const next = { ...collapsed.value }
  let changed = false
  for (const entry of entries.value) {
    if (fileMatchesPath(entry, path) && next[entry.key]) {
      next[entry.key] = false
      changed = true
    }
  }
  if (changed) collapsed.value = next
}

function submitCommitComment(body: string) {
  const payload: CreateThreadRequest = {
    change_id: props.commit.change_id,
    commit_id: props.commit.commit_id,
    file_path: '',
    side: 'commit',
    start_line: null,
    end_line: null,
    line_snippet: '',
    body,
    author_type: 'user',
    author_name: 'user',
  }
  emit('create-thread', payload, () => {
    emit('close-commit-composer')
  })
}

function forwardCreateThread(
  payload: CreateThreadRequest,
  onDone: () => void,
) {
  emit('create-thread', payload, onDone)
}

async function scrollToFileElement(path: string) {
  const el = document.getElementById(diffFileDomId(path))
  if (el) {
    el.scrollIntoView({ behavior: 'smooth', block: 'start' })
  }
}

async function scrollToFile(path: string): Promise<void> {
  expandPaths(path)
  await nextTick()
  await scrollToFileElement(path)
}

async function scrollToCommitSection(): Promise<void> {
  await nextTick()
  const el = document.getElementById('commit-threads-section')
  if (el) el.scrollIntoView({ behavior: 'smooth', block: 'center' })
}

async function scrollToThread(
  filePath: string,
  side: string,
  startLine?: number,
): Promise<void> {
  if (!filePath || side === 'commit') {
    await scrollToCommitSection()
    return
  }

  expandPaths(filePath)
  await nextTick()

  if (side === 'file' || startLine === undefined || startLine === null) {
    await scrollToFileElement(filePath)
    return
  }

  const candidateSides: Array<'new' | 'old'> =
    side === 'old' ? ['old', 'new'] : ['new', 'old']
  let target: HTMLElement | null = null
  let resolvedSide: 'new' | 'old' = side === 'old' ? 'old' : 'new'
  for (const candidate of candidateSides) {
    const el = document.getElementById(
      diffLineDomId(filePath, candidate, startLine),
    )
    if (el) {
      target = el
      resolvedSide = candidate
      break
    }
  }

  if (target) {
    flashLine(`${resolvedSide}:${startLine}`)
    target.scrollIntoView({ behavior: 'smooth', block: 'center' })
  } else {
    await scrollToFileElement(filePath)
  }
}

defineExpose({
  scrollToFile,
  scrollToThread,
  scrollToCommitSection,
})
</script>

<template>
  <div class="space-y-3 px-4 pb-10 pt-3 sm:px-6">
    <!-- Commit-level threads and composer -->
    <section
      v-if="commitThreads.length > 0 || commitComposerOpen"
      id="commit-threads-section"
      class="space-y-2.5 rounded-lg border border-slate-800/80 bg-[#0d1119] p-3"
    >
      <div
        class="text-[10px] font-semibold uppercase tracking-wider text-slate-500"
      >
        Commit comments
      </div>
      <div class="max-w-4xl space-y-2.5">
        <CommentThread
          v-for="thread in commitThreads"
          :key="thread.id"
          :thread="thread"
          :current-commit-id="commit.commit_id"
        />
        <CommentComposer
          v-if="commitComposerOpen"
          :context-label="`Comment on commit ${commit.change_id_short || commit.change_id.slice(0, 8)}`"
          placeholder="Leave a comment on this commit (Markdown supported)"
          submit-label="Comment on commit"
          autofocus
          :busy="creatingThread"
          @submit="submitCommitComment"
          @cancel="emit('close-commit-composer')"
        />
      </div>
    </section>

    <!-- Diff controls -->
    <div
      class="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-slate-800/70 bg-[#10151f]/90 px-3 py-2"
    >
      <div class="flex flex-wrap items-center gap-2">
        <div
          class="inline-flex overflow-hidden rounded-md border border-slate-700/70 bg-[#0b0e14] text-xs"
        >
          <button
            type="button"
            class="px-2.5 py-1 font-medium transition"
            :class="
              viewMode === 'unified'
                ? 'bg-indigo-500 text-white'
                : 'text-slate-400 hover:text-slate-200'
            "
            @click="updateViewMode('unified')"
          >
            Unified
          </button>
          <button
            type="button"
            class="border-l border-slate-700/70 px-2.5 py-1 font-medium transition"
            :class="
              viewMode === 'split'
                ? 'bg-indigo-500 text-white'
                : 'text-slate-400 hover:text-slate-200'
            "
            @click="updateViewMode('split')"
          >
            Split
          </button>
        </div>

        <button
          type="button"
          class="inline-flex items-center gap-1.5 rounded-md border px-2.5 py-1 text-xs font-medium transition"
          :class="
            showResolved
              ? 'border-emerald-500/40 bg-emerald-500/10 text-emerald-200'
              : 'border-slate-700/70 text-slate-400 hover:text-slate-200'
          "
          :aria-pressed="showResolved"
          @click="updateShowResolved(!showResolved)"
        >
          <span
            class="inline-block h-1.5 w-1.5 rounded-full"
            :class="showResolved ? 'bg-emerald-400' : 'bg-slate-600'"
          ></span>
          Show resolved
        </button>
      </div>

      <div class="flex items-center gap-1.5">
        <span
          v-if="loading"
          class="mr-1 animate-pulse text-[11px] text-slate-500"
        >
          Updating diff…
        </span>
        <button
          type="button"
          class="rounded-md border border-slate-700/70 px-2 py-1 text-[11px] text-slate-300 transition hover:bg-slate-800/70 disabled:opacity-40"
          :disabled="entries.length === 0"
          @click="collapseAll"
        >
          Collapse all
        </button>
        <button
          type="button"
          class="rounded-md border border-slate-700/70 px-2 py-1 text-[11px] text-slate-300 transition hover:bg-slate-800/70 disabled:opacity-40"
          :disabled="entries.length === 0"
          @click="expandAll"
        >
          Expand all
        </button>
      </div>
    </div>

    <div
      v-if="error"
      class="rounded-lg border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-xs text-rose-200"
    >
      {{ error }}
    </div>

    <div
      v-if="loading && files.length === 0"
      class="space-y-2 rounded-xl border border-slate-800/70 bg-[#0f141d] p-4"
    >
      <div class="h-4 w-1/3 animate-pulse rounded bg-slate-800"></div>
      <div class="h-3 w-2/3 animate-pulse rounded bg-slate-800/70"></div>
      <div class="h-3 w-1/2 animate-pulse rounded bg-slate-800/70"></div>
    </div>

    <div
      v-else-if="!loading && !hasAnyContent"
      class="rounded-xl border border-dashed border-slate-800 bg-[#0f141d]/60 px-4 py-10 text-center"
    >
      <p class="text-sm font-medium text-slate-300">No changes in this commit</p>
      <p class="mt-1 text-xs text-slate-500">
        This commit is empty relative to its parent(s). You can still comment on
        the commit above.
      </p>
    </div>

    <template v-else>
      <div class="space-y-3">
        <DiffFileCard
          v-for="entry in entries"
          :key="entry.key"
          :file="entry.file"
          :view-mode="viewMode"
          :collapsed="isCollapsed(entry.key)"
          :current-commit-id="commit.commit_id"
          :current-change-id="commit.change_id"
          :threads="threadsForEntry(entry)"
          :show-resolved="showResolved"
          :highlighted-line-key="highlightedLineKey"
          :creating-thread="creatingThread"
          @toggle-collapse="toggleCollapse(entry.key)"
          @create-thread="forwardCreateThread"
        />
      </div>

      <div
        v-if="orphanThreads.length > 0"
        class="rounded-lg border border-slate-800/80 bg-[#0d1119] p-3"
      >
        <div
          class="mb-2 text-[10px] font-semibold uppercase tracking-wider text-slate-500"
        >
          Threads anchored to lines not visible in this diff
        </div>
        <div class="max-w-4xl space-y-2.5">
          <CommentThread
            v-for="thread in orphanThreads"
            :key="thread.id"
            :thread="thread"
            :current-commit-id="commit.commit_id"
          />
        </div>
      </div>
    </template>
  </div>
</template>
