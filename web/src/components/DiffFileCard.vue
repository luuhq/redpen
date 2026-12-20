<script setup lang="ts">
import { computed, ref } from 'vue'
import { getErrorMessage } from '../api/client'
import type { DiffViewMode } from '../composables/useCommits'
import { useRepos } from '../composables/useRepos'
import { useThreads } from '../composables/useThreads'
import type { Commit, DiffFile, DiffHunk, DiffLine, ThreadWithComments } from '../types'
import { fileAnchorId } from '../utils/dom'
import { highlightLine } from '../utils/highlight'
import { statusBadgeClass, statusLetter, statusLabel } from '../utils/status'
import CommentComposer from './CommentComposer.vue'
import CommentThread from './CommentThread.vue'

const props = defineProps<{
  file: DiffFile
  threads: ThreadWithComments[]
  commit: Commit
  viewMode: DiffViewMode
  showResolved: boolean
  collapsed: boolean
}>()

const emit = defineEmits<{
  'toggle-collapse': []
}>()

const { activeRepoId } = useRepos()
const { createThread } = useThreads()

type SelectionSide = 'old' | 'new'

interface LineSelection {
  hunkIndex: number
  anchorIndex: number
  focusIndex: number
  side: SelectionSide
}

interface SelectionRange {
  side: SelectionSide
  startLine: number
  endLine: number
  snippet: string
  startIdx: number
  endIdx: number
}

interface SplitCell {
  line: DiffLine
  lineIndex: number
}

interface SplitRow {
  key: string
  left: SplitCell | null
  right: SplitCell | null
  note?: { line: DiffLine; lineIndex: number }
}

interface SplitHunk {
  hunk: DiffHunk
  hunkIndex: number
  rows: SplitRow[]
}

const composerMode = ref<'none' | 'line' | 'file'>('none')
const selection = ref<LineSelection | null>(null)
const fileComposerOpen = ref(false)
const creating = ref(false)
const createError = ref<string | null>(null)

const displayPath = computed(() => props.file.new_path || props.file.old_path || '(unknown file)')
const isRename = computed(
  () =>
    Boolean(props.file.old_path) &&
    Boolean(props.file.new_path) &&
    props.file.old_path !== props.file.new_path,
)

const visibleThreads = computed(() => {
  const paths = new Set<string>()
  if (props.file.new_path) paths.add(props.file.new_path)
  if (props.file.old_path) paths.add(props.file.old_path)
  return props.threads.filter((thread) => {
    if (thread.side === 'commit') return false
    if (!thread.file_path || !paths.has(thread.file_path)) return false
    if (!props.showResolved && thread.status === 'resolved') return false
    return true
  })
})

const fileThreads = computed(() =>
  visibleThreads.value.filter((thread) => thread.side === 'file' || thread.start_line == null),
)

const lineThreadMap = computed(() => {
  const map = new Map<string, ThreadWithComments[]>()
  for (const thread of visibleThreads.value) {
    if (thread.side !== 'new' && thread.side !== 'old') continue
    if (thread.start_line == null) continue
    const key = `${thread.side}:${thread.start_line}`
    const existing = map.get(key)
    if (existing) {
      existing.push(thread)
    } else {
      map.set(key, [thread])
    }
  }
  return map
})

const availableLineNumbers = computed(() => {
  const oldLines = new Set<number>()
  const newLines = new Set<number>()
  for (const hunk of props.file.hunks) {
    for (const line of hunk.lines) {
      if (typeof line.old_line === 'number') oldLines.add(line.old_line)
      if (typeof line.new_line === 'number') newLines.add(line.new_line)
    }
  }
  return { oldLines, newLines }
})

const orphanThreads = computed(() => {
  const fileIds = new Set(fileThreads.value.map((thread) => thread.id))
  const { oldLines, newLines } = availableLineNumbers.value
  return visibleThreads.value.filter((thread) => {
    if (fileIds.has(thread.id)) return false
    if (thread.start_line == null) return false
    if (thread.side === 'old') return !oldLines.has(thread.start_line)
    if (thread.side === 'new') return !newLines.has(thread.start_line)
    return true
  })
})

const selectionRange = computed<SelectionRange | null>(() => {
  const sel = selection.value
  if (!sel || composerMode.value !== 'line') return null
  const hunk = props.file.hunks[sel.hunkIndex]
  if (!hunk) return null
  const startIdx = Math.min(sel.anchorIndex, sel.focusIndex)
  const endIdx = Math.max(sel.anchorIndex, sel.focusIndex)
  const numbered: { line: DiffLine; index: number }[] = []
  for (let i = startIdx; i <= endIdx; i++) {
    const line = hunk.lines[i]
    if (line && line.type !== 'no_newline') {
      numbered.push({ line, index: i })
    }
  }
  if (numbered.length === 0) return null
  const numbers: number[] = []
  for (const { line } of numbered) {
    const value = sel.side === 'old' ? line.old_line : line.new_line
    if (typeof value === 'number') numbers.push(value)
  }
  if (numbers.length === 0) return null
  return {
    side: sel.side,
    startLine: Math.min(...numbers),
    endLine: Math.max(...numbers),
    snippet: numbered.map(({ line }) => line.content).join('\n'),
    startIdx,
    endIdx,
  }
})

const selectionLabel = computed(() => {
  const range = selectionRange.value
  if (!range) return 'Select a line'
  const side = range.side === 'old' ? 'old' : 'new'
  if (range.startLine === range.endLine) return `${side} line ${range.startLine}`
  return `${side} lines ${range.startLine}–${range.endLine}`
})

const selectionPreview = computed(() => {
  const first = selectionRange.value?.snippet.split('\n')[0] ?? ''
  return first.length > 90 ? `${first.slice(0, 90)}…` : first
})

const composerKey = computed(() => {
  const sel = selection.value
  if (!sel) return 'none'
  return `${sel.hunkIndex}:${sel.anchorIndex}:${sel.side}`
})

function buildSplitRows(hunk: DiffHunk): SplitRow[] {
  const rows: SplitRow[] = []
  const lines = hunk.lines
  let i = 0
  let rowKey = 0
  while (i < lines.length) {
    const line = lines[i]
    if (line.type === 'no_newline') {
      rows.push({
        key: `n-${rowKey++}`,
        left: null,
        right: null,
        note: { line, lineIndex: i },
      })
      i++
      continue
    }
    if (line.type === 'delete' || line.type === 'add') {
      const deletes: SplitCell[] = []
      const adds: SplitCell[] = []
      while (i < lines.length) {
        const current = lines[i]
        if (current.type === 'delete') {
          deletes.push({ line: current, lineIndex: i })
          i++
          continue
        }
        if (current.type === 'add') {
          adds.push({ line: current, lineIndex: i })
          i++
          continue
        }
        break
      }
      const max = Math.max(deletes.length, adds.length)
      for (let k = 0; k < max; k++) {
        rows.push({
          key: `d-${rowKey++}`,
          left: deletes[k] ?? null,
          right: adds[k] ?? null,
        })
      }
      continue
    }
    rows.push({
      key: `c-${rowKey++}`,
      left: { line, lineIndex: i },
      right: { line, lineIndex: i },
    })
    i++
  }
  return rows
}

const splitHunks = computed<SplitHunk[]>(() =>
  props.file.hunks.map((hunk, hunkIndex) => ({
    hunk,
    hunkIndex,
    rows: buildSplitRows(hunk),
  })),
)

function threadsForLine(line: DiffLine | null | undefined): ThreadWithComments[] {
  if (!line) return []
  const map = lineThreadMap.value
  const result: ThreadWithComments[] = []
  const seen = new Set<string>()
  if (typeof line.new_line === 'number') {
    for (const thread of map.get(`new:${line.new_line}`) ?? []) {
      if (!seen.has(thread.id)) {
        seen.add(thread.id)
        result.push(thread)
      }
    }
  }
  if (typeof line.old_line === 'number') {
    for (const thread of map.get(`old:${line.old_line}`) ?? []) {
      if (!seen.has(thread.id)) {
        seen.add(thread.id)
        result.push(thread)
      }
    }
  }
  return result
}

function threadsForRow(row: SplitRow): ThreadWithComments[] {
  const result: ThreadWithComments[] = []
  const seen = new Set<string>()
  for (const line of [row.left?.line, row.right?.line]) {
    if (!line) continue
    for (const thread of threadsForLine(line)) {
      if (!seen.has(thread.id)) {
        seen.add(thread.id)
        result.push(thread)
      }
    }
  }
  return result
}

function openLineComposer(hunkIndex: number, lineIndex: number, side?: SelectionSide): void {
  const hunk = props.file.hunks[hunkIndex]
  const line = hunk?.lines[lineIndex]
  if (!hunk || !line || line.type === 'no_newline') return
  const resolvedSide: SelectionSide = side ?? (line.type === 'delete' ? 'old' : 'new')
  selection.value = {
    hunkIndex,
    anchorIndex: lineIndex,
    focusIndex: lineIndex,
    side: resolvedSide,
  }
  composerMode.value = 'line'
  fileComposerOpen.value = false
  createError.value = null
}

function handleLineClick(hunkIndex: number, lineIndex: number, event: MouseEvent): void {
  if (!event.shiftKey) return
  const sel = selection.value
  if (!sel || composerMode.value !== 'line' || sel.hunkIndex !== hunkIndex) return
  const line = props.file.hunks[hunkIndex]?.lines[lineIndex]
  if (!line || line.type === 'no_newline') return
  event.preventDefault()
  selection.value = { ...sel, focusIndex: lineIndex }
}

function closeLineComposer(): void {
  composerMode.value = 'none'
  selection.value = null
  createError.value = null
}

function toggleFileComposer(): void {
  fileComposerOpen.value = !fileComposerOpen.value
  if (fileComposerOpen.value) {
    composerMode.value = 'none'
    selection.value = null
    createError.value = null
  } else {
    createError.value = null
  }
}

function isLineInSelection(hunkIndex: number, lineIndex: number): boolean {
  const sel = selection.value
  if (!sel || composerMode.value !== 'line' || sel.hunkIndex !== hunkIndex) return false
  return (
    lineIndex >= Math.min(sel.anchorIndex, sel.focusIndex) &&
    lineIndex <= Math.max(sel.anchorIndex, sel.focusIndex)
  )
}

function lineIsComposerRow(hunkIndex: number, lineIndex: number): boolean {
  const sel = selection.value
  if (!sel || composerMode.value !== 'line' || sel.hunkIndex !== hunkIndex) return false
  return lineIndex === Math.max(sel.anchorIndex, sel.focusIndex)
}

function rowIsComposerRow(hunkIndex: number, row: SplitRow): boolean {
  const sel = selection.value
  if (!sel || composerMode.value !== 'line' || sel.hunkIndex !== hunkIndex) return false
  const focus = Math.max(sel.anchorIndex, sel.focusIndex)
  return (
    row.left?.lineIndex === focus ||
    row.right?.lineIndex === focus ||
    row.note?.lineIndex === focus
  )
}

function lineMarker(line: DiffLine): string {
  if (line.type === 'add') return '+'
  if (line.type === 'delete') return '-'
  return ''
}

function markerClass(line: DiffLine): string {
  if (line.type === 'add') return 'text-emerald-400/80'
  if (line.type === 'delete') return 'text-rose-400/80'
  return 'text-transparent'
}

function unifiedRowClass(hunkIndex: number, lineIndex: number, line: DiffLine): string {
  if (isLineInSelection(hunkIndex, lineIndex)) return 'bg-sky-500/15'
  if (line.type === 'add') return 'bg-emerald-500/[0.07]'
  if (line.type === 'delete') return 'bg-rose-500/[0.07]'
  return ''
}

function splitCellClass(hunkIndex: number, lineIndex: number, line: DiffLine): string {
  if (isLineInSelection(hunkIndex, lineIndex)) return 'bg-sky-500/15'
  if (line.type === 'delete') return 'bg-rose-500/[0.07]'
  if (line.type === 'add') return 'bg-emerald-500/[0.07]'
  return ''
}

async function submitLineComment(body: string): Promise<void> {
  const repoId = activeRepoId.value
  const range = selectionRange.value
  if (!repoId || creating.value) return
  if (!range) {
    createError.value = 'Could not determine the selected line range.'
    return
  }
  creating.value = true
  createError.value = null
  try {
    await createThread(repoId, {
      change_id: props.commit.change_id,
      commit_id: props.commit.commit_id,
      file_path: displayPath.value,
      side: range.side,
      start_line: range.startLine,
      end_line: range.endLine,
      line_snippet: range.snippet,
      body,
      author_type: 'user',
      author_name: 'user',
    })
    closeLineComposer()
  } catch (error) {
    createError.value = getErrorMessage(error)
  } finally {
    creating.value = false
  }
}

async function submitFileComment(body: string): Promise<void> {
  const repoId = activeRepoId.value
  if (!repoId || creating.value) return
  creating.value = true
  createError.value = null
  try {
    await createThread(repoId, {
      change_id: props.commit.change_id,
      commit_id: props.commit.commit_id,
      file_path: displayPath.value,
      side: 'file',
      start_line: null,
      end_line: null,
      line_snippet: '',
      body,
      author_type: 'user',
      author_name: 'user',
    })
    fileComposerOpen.value = false
  } catch (error) {
    createError.value = getErrorMessage(error)
  } finally {
    creating.value = false
  }
}
</script>

<template>
  <section
    :id="fileAnchorId(displayPath)"
    class="scroll-mt-12 rounded-lg border border-zinc-800 bg-zinc-950 shadow-sm"
  >
    <!-- Sticky file header -->
    <header
      class="sticky top-12 z-20 flex cursor-pointer flex-wrap items-center gap-2 rounded-t-lg border-b border-zinc-800 bg-zinc-900/95 px-3 py-2 backdrop-blur"
      @click="emit('toggle-collapse')"
    >
      <button
        type="button"
        class="rounded p-0.5 text-zinc-500 transition-colors hover:bg-zinc-800 hover:text-zinc-200"
        :aria-expanded="!collapsed"
        :title="collapsed ? 'Expand file diff' : 'Collapse file diff'"
        @click.stop="emit('toggle-collapse')"
      >
        <svg
          class="h-3.5 w-3.5 transition-transform"
          :class="{ '-rotate-90': collapsed }"
          viewBox="0 0 20 20"
          fill="currentColor"
          aria-hidden="true"
        >
          <path
            fill-rule="evenodd"
            d="M5.23 7.21a.75.75 0 011.06.02L10 11.168l3.71-3.938a.75.75 0 111.08 1.04l-4.25 4.5a.75.75 0 01-1.08 0l-4.25-4.5a.75.75 0 01.02-1.06z"
            clip-rule="evenodd"
          />
        </svg>
      </button>

      <span
        class="inline-flex h-5 w-5 shrink-0 items-center justify-center rounded font-mono text-[11px] font-bold leading-none ring-1 ring-inset"
        :class="statusBadgeClass(file.status)"
        :title="statusLabel(file.status)"
      >
        {{ statusLetter(file.status) }}
      </span>

      <div class="flex min-w-0 flex-1 items-center gap-1.5">
        <span
          v-if="isRename"
          class="hidden max-w-[35%] truncate font-mono text-[11px] text-zinc-500 sm:inline"
          :title="file.old_path"
        >
          {{ file.old_path }} →
        </span>
        <span class="truncate font-mono text-xs font-medium text-zinc-100" :title="displayPath">
          {{ displayPath }}
        </span>
        <span
          v-if="visibleThreads.length > 0"
          class="inline-flex shrink-0 items-center gap-1 rounded-full border border-amber-500/30 bg-amber-500/10 px-1.5 py-0.5 text-[10px] font-semibold leading-none text-amber-300"
          :title="`${visibleThreads.length} comment${visibleThreads.length === 1 ? '' : 's'} in this file`"
        >
          <svg class="h-2.5 w-2.5" viewBox="0 0 20 20" fill="currentColor" aria-hidden="true">
            <path
              fill-rule="evenodd"
              d="M18 10c0 3.866-3.582 7-8 7a9.06 9.06 0 01-2.347-.306c-.584.296-1.925.864-4.181 1.234.2-.425.7-1.847.91-2.6C3.23 14.19 2 12.22 2 10c0-3.866 3.582-7 8-7s8 3.134 8 7z"
              clip-rule="evenodd"
            />
          </svg>
          {{ visibleThreads.length }}
        </span>
      </div>

      <span v-if="file.is_binary" class="rounded bg-zinc-800 px-1.5 py-0.5 text-[10px] text-zinc-400">
        binary
      </span>

      <span class="inline-flex shrink-0 items-center gap-1 font-mono text-[11px]">
        <span class="text-emerald-400">+{{ file.additions }}</span>
        <span class="text-zinc-600">/</span>
        <span class="text-rose-400">-{{ file.deletions }}</span>
      </span>

      <button
        type="button"
        class="inline-flex shrink-0 items-center gap-1 rounded-md border border-zinc-700/80 bg-zinc-900 px-2 py-1 text-[11px] font-medium text-zinc-300 transition-colors hover:border-red-500/40 hover:bg-red-500/10 hover:text-red-200"
        @click.stop="toggleFileComposer"
      >
        <svg class="h-3 w-3" viewBox="0 0 20 20" fill="currentColor" aria-hidden="true">
          <path
            fill-rule="evenodd"
            d="M10 3a1 1 0 011 1v5h5a1 1 0 110 2h-5v5a1 1 0 11-2 0v-5H4a1 1 0 110-2h5V4a1 1 0 011-1z"
            clip-rule="evenodd"
          />
        </svg>
        Comment on file
      </button>
    </header>

    <div v-if="!collapsed">
      <!-- File-level threads and composer -->
      <div
        v-if="fileThreads.length > 0 || fileComposerOpen"
        class="space-y-2 border-b border-zinc-800 bg-zinc-900/25 px-3 py-3"
      >
        <div
          v-if="fileThreads.length > 0"
          class="flex items-center gap-2 text-[11px] font-semibold uppercase tracking-wider text-zinc-500"
        >
          File comments ({{ fileThreads.length }})
        </div>
        <CommentThread
          v-for="thread in fileThreads"
          :key="thread.id"
          :thread="thread"
          :current-commit="commit"
        />
        <div v-if="fileComposerOpen" class="space-y-2">
          <div class="text-[11px] text-zinc-500">
            New file comment on <code class="font-mono text-zinc-300">{{ displayPath }}</code>
          </div>
          <CommentComposer
            key="file-composer"
            placeholder="Leave a comment on this file... (Markdown supported)"
            submit-label="Comment on file"
            :loading="creating"
            autofocus
            @submit="submitFileComment"
            @cancel="toggleFileComposer"
          />
          <p
            v-if="createError"
            class="rounded-md border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-xs text-rose-300"
          >
            {{ createError }}
          </p>
        </div>
      </div>

      <!-- Binary / empty states -->
      <div
        v-if="file.is_binary"
        class="px-4 py-5 text-center text-xs italic text-zinc-500"
      >
        Binary file — diff content is not shown.
      </div>
      <div
        v-else-if="file.hunks.length === 0"
        class="px-4 py-5 text-center text-xs italic text-zinc-500"
      >
        No textual changes in this file.
      </div>

      <!-- Unified diff -->
      <div
        v-else-if="viewMode === 'unified'"
        class="overflow-x-auto rounded-b-lg"
      >
        <table class="w-full table-fixed border-collapse font-mono">
          <colgroup>
            <col class="w-10" />
            <col class="w-10" />
            <col class="w-7" />
            <col class="w-5" />
            <col />
          </colgroup>
          <tbody>
            <template v-for="(hunk, hunkIndex) in file.hunks" :key="hunkIndex">
              <tr>
                <td
                  colspan="5"
                  class="border-y border-zinc-800/80 bg-zinc-900/70 px-3 py-1 text-[11px] text-zinc-500"
                >
                  {{ hunk.header }}
                </td>
              </tr>
              <template v-for="(line, lineIndex) in hunk.lines" :key="lineIndex">
                <tr
                  v-if="line.type === 'no_newline'"
                  class="border-t border-zinc-900/50 bg-zinc-900/20"
                >
                  <td
                    colspan="5"
                    class="px-3 py-0.5 text-[11px] italic text-zinc-500"
                  >
                    \ {{ line.content }}
                  </td>
                </tr>
                <tr
                  v-else
                  class="group/line border-t border-zinc-900/50 transition-colors hover:bg-zinc-800/25"
                  :class="unifiedRowClass(hunkIndex, lineIndex, line)"
                  @click="handleLineClick(hunkIndex, lineIndex, $event)"
                >
                  <td
                    class="w-10 min-w-10 select-none px-2 py-0.5 text-right align-top text-[11px] leading-[1.55] text-zinc-600"
                  >
                    {{ line.old_line ?? '' }}
                  </td>
                  <td
                    class="w-10 min-w-10 select-none px-2 py-0.5 text-right align-top text-[11px] leading-[1.55] text-zinc-600"
                  >
                    {{ line.new_line ?? '' }}
                  </td>
                  <td class="w-7 min-w-7 select-none p-0 text-center align-top">
                    <button
                      type="button"
                      class="inline-flex h-5 w-5 items-center justify-center rounded border border-transparent text-sm font-bold leading-none text-zinc-400 opacity-0 transition-all hover:border-red-500/40 hover:bg-red-500/15 hover:text-red-300 focus:opacity-100 group-hover/line:opacity-100"
                      :class="isLineInSelection(hunkIndex, lineIndex) ? 'opacity-100' : ''"
                      title="Comment on this line"
                      @click.stop="openLineComposer(hunkIndex, lineIndex)"
                    >
                      +
                    </button>
                  </td>
                  <td
                    class="w-5 min-w-5 select-none px-0.5 text-center text-xs leading-[1.55]"
                    :class="markerClass(line)"
                  >
                    {{ lineMarker(line) }}
                  </td>
                  <td class="p-0 align-top">
                    <code
                      class="diff-code hljs block min-h-[1.2rem] px-2 py-0.5"
                      v-html="highlightLine(line.content, displayPath)"
                    ></code>
                  </td>
                </tr>

                <tr
                  v-if="
                    line.type !== 'no_newline' &&
                    (threadsForLine(line).length > 0 || lineIsComposerRow(hunkIndex, lineIndex))
                  "
                >
                  <td colspan="5" class="p-0">
                    <div class="space-y-2 border-y border-zinc-800/70 bg-zinc-900/25 px-3 py-2.5">
                      <CommentThread
                        v-for="thread in threadsForLine(line)"
                        :key="thread.id"
                        :thread="thread"
                        :current-commit="commit"
                      />
                      <div v-if="lineIsComposerRow(hunkIndex, lineIndex)" class="space-y-2">
                        <div class="flex flex-wrap items-center gap-2 text-[11px]">
                          <span
                            class="rounded bg-sky-500/15 px-1.5 py-0.5 font-mono text-sky-300 ring-1 ring-inset ring-sky-500/30"
                          >
                            {{ selectionLabel }}
                          </span>
                          <span class="truncate font-mono text-zinc-500">
                            {{ selectionPreview }}
                          </span>
                          <span class="text-zinc-600">
                            Shift+Click another line in this hunk to extend
                          </span>
                        </div>
                        <CommentComposer
                          :key="composerKey"
                          placeholder="Leave a review comment... (Markdown supported)"
                          submit-label="Add comment"
                          :loading="creating"
                          autofocus
                          @submit="submitLineComment"
                          @cancel="closeLineComposer"
                        />
                        <p
                          v-if="createError"
                          class="rounded-md border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-xs text-rose-300"
                        >
                          {{ createError }}
                        </p>
                      </div>
                    </div>
                  </td>
                </tr>
              </template>
            </template>
          </tbody>
        </table>
      </div>

      <!-- Split diff -->
      <div v-else class="overflow-x-auto rounded-b-lg">
        <table class="w-full table-fixed border-collapse font-mono text-[12.5px]">
          <colgroup>
            <col class="w-10" />
            <col class="w-7" />
            <col />
            <col class="w-10" />
            <col class="w-7" />
            <col />
          </colgroup>
          <tbody>
            <template v-for="hunkEntry in splitHunks" :key="hunkEntry.hunkIndex">
              <tr>
                <td
                  colspan="6"
                  class="border-y border-zinc-800/80 bg-zinc-900/70 px-3 py-1 text-[11px] text-zinc-500"
                >
                  {{ hunkEntry.hunk.header }}
                </td>
              </tr>
              <template v-for="row in hunkEntry.rows" :key="row.key">
                <tr v-if="row.note" class="border-t border-zinc-900/50 bg-zinc-900/20">
                  <td colspan="6" class="px-3 py-0.5 text-[11px] italic text-zinc-500">
                    \ {{ row.note.line.content }}
                  </td>
                </tr>

                <tr
                  v-else
                  class="group/line border-t border-zinc-900/50 transition-colors hover:bg-zinc-800/25"
                >
                  <!-- Left (old) side -->
                  <td
                    v-if="row.left"
                    class="w-10 min-w-10 select-none px-2 py-0.5 text-right align-top text-[11px] leading-[1.55] text-zinc-600"
                  >
                    {{ row.left.line.old_line ?? '' }}
                  </td>
                  <td v-else class="w-10 min-w-10 bg-zinc-900/30"></td>

                  <td v-if="row.left" class="w-7 min-w-7 select-none p-0 text-center align-top">
                    <button
                      type="button"
                      class="inline-flex h-5 w-5 items-center justify-center rounded border border-transparent text-sm font-bold leading-none text-zinc-400 opacity-0 transition-all hover:border-red-500/35 hover:bg-red-500/15 hover:text-red-300 focus:opacity-100 group-hover/line:opacity-100"
                      :class="isLineInSelection(hunkEntry.hunkIndex, row.left.lineIndex) ? 'opacity-100' : ''"
                      title="Comment on this line"
                      @click.stop="openLineComposer(hunkEntry.hunkIndex, row.left.lineIndex, 'old')"
                    >
                      +
                    </button>
                  </td>
                  <td v-else class="w-7 min-w-7 bg-zinc-900/30"></td>

                  <td
                    v-if="row.left"
                    class="min-w-0 p-0 align-top"
                    :class="splitCellClass(hunkEntry.hunkIndex, row.left.lineIndex, row.left.line)"
                    @click="handleLineClick(hunkEntry.hunkIndex, row.left.lineIndex, $event)"
                  >
                    <div class="flex min-w-0 items-start">
                      <span
                        class="w-4 shrink-0 select-none text-center text-xs leading-[1.55]"
                        :class="markerClass(row.left.line)"
                      >
                        {{ lineMarker(row.left.line) }}
                      </span>
                      <code
                        class="diff-code hljs block min-w-0 flex-1 min-h-[1.2rem] px-2 py-0.5"
                        v-html="highlightLine(row.left.line.content, displayPath)"
                      ></code>
                    </div>
                  </td>
                  <td v-else class="min-w-0 bg-zinc-900/25 p-0">
                    <div class="h-5"></div>
                  </td>

                  <!-- Right (new) side -->
                  <td
                    v-if="row.right"
                    class="w-10 min-w-10 border-l border-zinc-800/70 select-none px-2 py-0.5 text-right align-top text-[11px] leading-[1.55] text-zinc-600"
                  >
                    {{ row.right.line.new_line ?? '' }}
                  </td>
                  <td v-else class="w-10 min-w-10 border-l border-zinc-800/70 bg-zinc-900/30"></td>

                  <td v-if="row.right" class="w-7 min-w-7 select-none p-0 text-center align-top">
                    <button
                      type="button"
                      class="inline-flex h-5 w-5 items-center justify-center rounded border border-transparent text-sm font-bold leading-none text-zinc-400 opacity-0 transition-all hover:border-red-500/35 hover:bg-red-500/15 hover:text-red-300 focus:opacity-100 group-hover/line:opacity-100"
                      :class="isLineInSelection(hunkEntry.hunkIndex, row.right.lineIndex) ? 'opacity-100' : ''"
                      title="Comment on this line"
                      @click.stop="openLineComposer(hunkEntry.hunkIndex, row.right.lineIndex, 'new')"
                    >
                      +
                    </button>
                  </td>
                  <td v-else class="w-7 min-w-7 bg-zinc-900/30"></td>

                  <td
                    v-if="row.right"
                    class="min-w-0 p-0 align-top"
                    :class="splitCellClass(hunkEntry.hunkIndex, row.right.lineIndex, row.right.line)"
                    @click="handleLineClick(hunkEntry.hunkIndex, row.right.lineIndex, $event)"
                  >
                    <div class="flex min-w-0 items-start">
                      <span
                        class="w-4 shrink-0 select-none text-center text-xs leading-[1.55]"
                        :class="markerClass(row.right.line)"
                      >
                        {{ lineMarker(row.right.line) }}
                      </span>
                      <code
                        class="diff-code hljs block min-w-0 flex-1 min-h-[1.2rem] px-2 py-0.5"
                        v-html="highlightLine(row.right.line.content, displayPath)"
                      ></code>
                    </div>
                  </td>
                  <td v-else class="min-w-0 bg-zinc-900/25 p-0">
                    <div class="h-5"></div>
                  </td>
                </tr>

                <tr
                  v-if="
                    !row.note &&
                    (threadsForRow(row).length > 0 || rowIsComposerRow(hunkEntry.hunkIndex, row))
                  "
                >
                  <td colspan="6" class="p-0">
                    <div class="space-y-2 border-y border-zinc-800/70 bg-zinc-900/25 px-3 py-2.5">
                      <CommentThread
                        v-for="thread in threadsForRow(row)"
                        :key="thread.id"
                        :thread="thread"
                        :current-commit="commit"
                      />
                      <div v-if="rowIsComposerRow(hunkEntry.hunkIndex, row)" class="space-y-2">
                        <div class="flex flex-wrap items-center gap-2 text-[11px]">
                          <span
                            class="rounded bg-sky-500/15 px-1.5 py-0.5 font-mono text-sky-300 ring-1 ring-inset ring-sky-500/30"
                          >
                            {{ selectionLabel }}
                          </span>
                          <span class="truncate font-mono text-zinc-500">
                            {{ selectionPreview }}
                          </span>
                          <span class="text-zinc-600">
                            Shift+Click another line in this hunk to extend
                          </span>
                        </div>
                        <CommentComposer
                          :key="composerKey"
                          placeholder="Leave a review comment... (Markdown supported)"
                          submit-label="Add comment"
                          :loading="creating"
                          autofocus
                          @submit="submitLineComment"
                          @cancel="closeLineComposer"
                        />
                        <p
                          v-if="createError"
                          class="rounded-md border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-xs text-rose-300"
                        >
                          {{ createError }}
                        </p>
                      </div>
                    </div>
                  </td>
                </tr>
              </template>
            </template>
          </tbody>
        </table>
      </div>

      <!-- Threads whose anchored lines no longer appear in this diff -->
      <div
        v-if="orphanThreads.length > 0"
        class="space-y-2 border-t border-zinc-800 bg-zinc-900/25 px-3 py-3"
      >
        <div class="flex items-center gap-2 text-[11px] font-semibold uppercase tracking-wider text-amber-400/80">
          Other threads on this file
          <span class="font-normal normal-case text-zinc-500">
            (anchored lines not present in the current diff)
          </span>
        </div>
        <CommentThread
          v-for="thread in orphanThreads"
          :key="thread.id"
          :thread="thread"
          :current-commit="commit"
        />
      </div>
    </div>
  </section>
</template>
