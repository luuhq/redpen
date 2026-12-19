<script setup lang="ts">
import { computed, ref } from 'vue'
import type {
  CreateThreadRequest,
  DiffFile,
  DiffHunk,
  DiffLine,
  ThreadWithComments,
  ViewMode,
} from '../types'
import {
  diffFileDomId,
  diffLineDomId,
  highlightLine,
  languageForPath,
  statusBadgeClasses,
  statusLabel,
  statusLetter,
} from '../lib/format'
import CommentComposer from './CommentComposer.vue'
import CommentThread from './CommentThread.vue'

interface LineSelection {
  hunkIndex: number
  side: 'new' | 'old'
  anchorLine: number
  focusLine: number
  startLine: number
  endLine: number
  snippet: string
}

interface SplitRow {
  key: string
  left: DiffLine | null
  right: DiffLine | null
  isNoNewline?: boolean
}

const props = defineProps<{
  file: DiffFile
  viewMode: ViewMode
  collapsed: boolean
  currentCommitId: string
  currentChangeId: string
  threads: ThreadWithComments[]
  showResolved: boolean
  highlightedLineKey?: string | null
  creatingThread?: boolean
}>()

const emit = defineEmits<{
  'toggle-collapse': []
  'create-thread': [payload: CreateThreadRequest, onDone: () => void]
}>()

const filePath = computed(() => props.file.new_path || props.file.old_path)
const language = computed(() => languageForPath(filePath.value))
const fileDomId = computed(() => diffFileDomId(filePath.value))

const visibleThreads = computed(() =>
  props.showResolved
    ? props.threads
    : props.threads.filter((thread) => thread.status !== 'resolved'),
)

const fileLevelThreads = computed(() =>
  visibleThreads.value.filter((thread) => thread.side === 'file' || !thread.start_line),
)

const unresolvedFileCount = computed(
  () => props.threads.filter((thread) => thread.status === 'unresolved').length,
)

const fileComposerOpen = ref(false)
const selection = ref<LineSelection | null>(null)

function lineNumberForSide(line: DiffLine, side: 'new' | 'old'): number | null {
  const num = side === 'old' ? line.old_line : line.new_line
  return typeof num === 'number' ? num : null
}

function defaultSideForLine(line: DiffLine): 'new' | 'old' | null {
  if (line.type === 'no_newline') return null
  if (line.type === 'delete') return line.old_line !== undefined ? 'old' : null
  if (line.new_line !== undefined) return 'new'
  if (line.old_line !== undefined) return 'old'
  return null
}

function collectSnippet(
  hunk: DiffHunk,
  side: 'new' | 'old',
  startLine: number,
  endLine: number,
): string {
  const lines: string[] = []
  for (const line of hunk.lines) {
    if (line.type === 'no_newline') continue
    const num = lineNumberForSide(line, side)
    if (num !== null && num >= startLine && num <= endLine) {
      lines.push(line.content)
    }
  }
  return lines.join('\n')
}

function openLineComposer(
  hunkIndex: number,
  line: DiffLine,
  forcedSide?: 'new' | 'old',
  shiftKey = false,
) {
  const side = forcedSide ?? defaultSideForLine(line)
  if (!side) return
  const lineNum = lineNumberForSide(line, side)
  if (lineNum === null) return

  const hunk = props.file.hunks[hunkIndex]
  if (!hunk) return

  fileComposerOpen.value = false

  if (
    shiftKey &&
    selection.value &&
    selection.value.hunkIndex === hunkIndex &&
    selection.value.side === side
  ) {
    const startLine = Math.min(selection.value.anchorLine, lineNum)
    const endLine = Math.max(selection.value.anchorLine, lineNum)
    selection.value = {
      hunkIndex,
      side,
      anchorLine: selection.value.anchorLine,
      focusLine: lineNum,
      startLine,
      endLine,
      snippet: collectSnippet(hunk, side, startLine, endLine),
    }
    return
  }

  selection.value = {
    hunkIndex,
    side,
    anchorLine: lineNum,
    focusLine: lineNum,
    startLine: lineNum,
    endLine: lineNum,
    snippet: collectSnippet(hunk, side, lineNum, lineNum),
  }
}

function isLineSelected(hunkIndex: number, line: DiffLine, side?: 'new' | 'old'): boolean {
  const sel = selection.value
  if (!sel || sel.hunkIndex !== hunkIndex) return false
  if (side && sel.side !== side) return false
  const num = lineNumberForSide(line, sel.side)
  if (num === null) return false
  return num >= sel.startLine && num <= sel.endLine
}

function isComposerAnchorUnified(hunkIndex: number, line: DiffLine): boolean {
  const sel = selection.value
  if (!sel || sel.hunkIndex !== hunkIndex) return false
  if (sel.side === 'old') {
    return line.type !== 'add' && line.old_line === sel.focusLine
  }
  return line.type !== 'delete' && line.new_line === sel.focusLine
}

function isComposerAnchorSplit(hunkIndex: number, row: SplitRow): boolean {
  const sel = selection.value
  if (!sel || sel.hunkIndex !== hunkIndex) return false
  if (sel.side === 'old') {
    return row.left !== null && row.left.old_line === sel.focusLine
  }
  return row.right !== null && row.right.new_line === sel.focusLine
}

function threadsForUnifiedLine(line: DiffLine): ThreadWithComments[] {
  if (line.type === 'no_newline') return []
  return visibleThreads.value.filter((thread) => {
    if (thread.side === 'file' || thread.side === 'commit') return false
    const anchor = thread.end_line ?? thread.start_line
    if (anchor === undefined || anchor === null) return false
    if (thread.side === 'old') {
      return line.old_line === anchor && line.type !== 'add'
    }
    return line.new_line === anchor && line.type !== 'delete'
  })
}

function threadsForSplitSide(line: DiffLine | null, side: 'new' | 'old'): ThreadWithComments[] {
  if (!line || line.type === 'no_newline') return []
  const num = side === 'old' ? line.old_line : line.new_line
  if (num === undefined) return []
  return visibleThreads.value.filter((thread) => {
    if (thread.side !== side) return false
    const anchor = thread.end_line ?? thread.start_line
    return anchor === num
  })
}

function lineHighlightKey(line: DiffLine, side?: 'new' | 'old'): string | null {
  const resolvedSide = side ?? defaultSideForLine(line)
  if (!resolvedSide) return null
  const num = lineNumberForSide(line, resolvedSide)
  if (num === null) return null
  return `${resolvedSide}:${num}`
}

function isRowHighlighted(line: DiffLine | null, side?: 'new' | 'old'): boolean {
  if (!line || !props.highlightedLineKey) return false
  if (side) {
    return lineHighlightKey(line, side) === props.highlightedLineKey
  }
  const newKey = line.new_line !== undefined ? `new:${line.new_line}` : null
  const oldKey = line.old_line !== undefined ? `old:${line.old_line}` : null
  return props.highlightedLineKey === newKey || props.highlightedLineKey === oldKey
}

function rowDomId(line: DiffLine): string | undefined {
  const side = defaultSideForLine(line)
  if (!side) return undefined
  const num = lineNumberForSide(line, side)
  if (num === null) return undefined
  return diffLineDomId(filePath.value, side, num)
}

function splitCellDomId(line: DiffLine | null, side: 'new' | 'old'): string | undefined {
  if (!line) return undefined
  const num = lineNumberForSide(line, side)
  if (num === null) return undefined
  return diffLineDomId(filePath.value, side, num)
}

function unifiedRowClasses(line: DiffLine, hunkIndex: number): string {
  if (isRowHighlighted(line)) return 'bg-indigo-500/20'
  if (isLineSelected(hunkIndex, line)) return 'bg-indigo-500/15'
  if (line.type === 'add') return 'bg-emerald-500/10'
  if (line.type === 'delete') return 'bg-rose-500/10'
  if (line.type === 'no_newline') return 'bg-slate-900/60 text-slate-500 italic'
  return ''
}

function splitCellClasses(line: DiffLine | null, hunkIndex: number, side: 'new' | 'old'): string {
  if (!line) return 'bg-[#0b0e14]/70'
  if (isRowHighlighted(line, side)) return 'bg-indigo-500/20'
  if (isLineSelected(hunkIndex, line, side)) return 'bg-indigo-500/15'
  if (line.type === 'add') return 'bg-emerald-500/10'
  if (line.type === 'delete') return 'bg-rose-500/10'
  return ''
}

function gutterPrefix(line: DiffLine): string {
  if (line.type === 'add') return '+'
  if (line.type === 'delete') return '-'
  return ' '
}

function prefixColor(line: DiffLine): string {
  if (line.type === 'add') return 'text-emerald-400'
  if (line.type === 'delete') return 'text-rose-400'
  return 'text-slate-600'
}

function buildSplitRows(hunk: DiffHunk, hunkIndex: number): SplitRow[] {
  const rows: SplitRow[] = []
  const lines = hunk.lines
  let i = 0
  while (i < lines.length) {
    const line = lines[i]
    if (line.type === 'context') {
      rows.push({
        key: `${hunkIndex}:c:${i}`,
        left: line,
        right: line,
      })
      i += 1
    } else if (line.type === 'no_newline') {
      rows.push({
        key: `${hunkIndex}:nn:${i}`,
        left: line,
        right: null,
        isNoNewline: true,
      })
      i += 1
    } else {
      const deletes: DiffLine[] = []
      const adds: DiffLine[] = []
      while (i < lines.length && lines[i].type === 'delete') {
        deletes.push(lines[i])
        i += 1
      }
      while (i < lines.length && lines[i].type === 'add') {
        adds.push(lines[i])
        i += 1
      }
      const pairCount = Math.max(deletes.length, adds.length)
      for (let j = 0; j < pairCount; j += 1) {
        rows.push({
          key: `${hunkIndex}:p:${i}:${j}`,
          left: deletes[j] ?? null,
          right: adds[j] ?? null,
        })
      }
    }
  }
  return rows
}

function selectionContextLabel(): string {
  const sel = selection.value
  if (!sel) return ''
  const sideLabel = sel.side === 'old' ? 'old' : 'new'
  if (sel.startLine === sel.endLine) {
    return `Comment on ${sideLabel} line ${sel.startLine} · Shift+click another line to extend`
  }
  return `Comment on ${sideLabel} lines ${sel.startLine}–${sel.endLine}`
}

function submitLineComment(body: string) {
  const sel = selection.value
  if (!sel) return
  emit(
    'create-thread',
    {
      change_id: props.currentChangeId,
      commit_id: props.currentCommitId,
      file_path: filePath.value,
      side: sel.side,
      start_line: sel.startLine,
      end_line: sel.endLine,
      line_snippet: sel.snippet,
      body,
      author_type: 'user',
      author_name: 'user',
    },
    () => {
      selection.value = null
    },
  )
}

function submitFileComment(body: string) {
  emit(
    'create-thread',
    {
      change_id: props.currentChangeId,
      commit_id: props.currentCommitId,
      file_path: filePath.value,
      side: 'file',
      start_line: null,
      end_line: null,
      line_snippet: '',
      body,
      author_type: 'user',
      author_name: 'user',
    },
    () => {
      fileComposerOpen.value = false
    },
  )
}

function openFileComment() {
  selection.value = null
  fileComposerOpen.value = true
  if (props.collapsed) emit('toggle-collapse')
}

function handleUnifiedRowClick(
  event: MouseEvent,
  hunkIndex: number,
  line: DiffLine,
) {
  if (!event.shiftKey || !selection.value) return
  if (line.type === 'no_newline') return
  event.preventDefault()
  let forcedSide: 'new' | 'old' | undefined
  if (
    selection.value.hunkIndex === hunkIndex &&
    lineNumberForSide(line, selection.value.side) !== null
  ) {
    forcedSide = selection.value.side
  }
  openLineComposer(hunkIndex, line, forcedSide, true)
}

function handleSplitCellClick(
  event: MouseEvent,
  hunkIndex: number,
  line: DiffLine | null,
  side: 'new' | 'old',
) {
  if (!event.shiftKey || !selection.value || !line) return
  if (line.type === 'no_newline') return
  event.preventDefault()
  openLineComposer(hunkIndex, line, side, true)
}
</script>

<template>
  <article
    :id="fileDomId"
    class="overflow-hidden rounded-lg border border-slate-800/80 bg-[#0d1119] shadow-sm shadow-black/25"
    :data-file-path="filePath"
  >
    <header
      class="sticky top-0 z-10 flex items-center justify-between gap-2 border-b border-slate-800/80 bg-[#131823]/95 px-3 py-2 backdrop-blur-xs"
    >
      <div class="flex min-w-0 items-center gap-2">
        <button
          type="button"
          class="flex h-5 w-5 shrink-0 items-center justify-center rounded text-slate-400 transition hover:bg-slate-800 hover:text-slate-100"
          :aria-expanded="!collapsed"
          :aria-label="collapsed ? `Expand ${filePath}` : `Collapse ${filePath}`"
          @click="emit('toggle-collapse')"
        >
          <svg
            class="h-3.5 w-3.5 transition-transform"
            :class="collapsed ? '-rotate-90' : ''"
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            stroke-width="2"
          >
            <path stroke-linecap="round" stroke-linejoin="round" d="m6 9 6 6 6-6" />
          </svg>
        </button>

        <span
          class="inline-flex h-4 w-4 shrink-0 items-center justify-center rounded border font-mono text-[10px] font-bold"
          :class="statusBadgeClasses(file.status)"
          :title="statusLabel(file.status)"
        >
          {{ statusLetter(file.status) }}
        </span>

        <span class="min-w-0 truncate font-mono text-xs font-medium text-slate-100" :title="filePath">
          <template v-if="file.old_path && file.new_path && file.old_path !== file.new_path">
            <span class="text-slate-500">{{ file.old_path }}</span>
            <span class="mx-1 text-slate-600">→</span>
          </template>
          {{ filePath }}
        </span>

        <span
          v-if="unresolvedFileCount > 0"
          class="shrink-0 rounded-full border border-amber-500/35 bg-amber-500/15 px-1.5 py-0.2 text-[10px] font-semibold text-amber-200"
        >
          {{ unresolvedFileCount }}
        </span>
      </div>

      <div class="flex shrink-0 items-center gap-2.5">
        <div class="flex items-center gap-1.5 font-mono text-[11px]">
          <span v-if="file.additions > 0" class="text-emerald-400">+{{ file.additions }}</span>
          <span v-if="file.deletions > 0" class="text-rose-400">-{{ file.deletions }}</span>
          <span v-if="file.additions === 0 && file.deletions === 0" class="text-slate-500">0</span>
        </div>

        <button
          type="button"
          class="rounded-md border border-slate-700/80 bg-[#0d1119] px-2 py-0.5 text-[11px] font-medium text-slate-300 transition hover:border-indigo-500/40 hover:bg-indigo-500/10 hover:text-indigo-200"
          @click="openFileComment"
        >
          Comment on file
        </button>
      </div>
    </header>

    <div v-show="!collapsed">
      <!-- File-level threads & composer -->
      <div
        v-if="fileLevelThreads.length > 0 || fileComposerOpen"
        class="space-y-2.5 border-b border-slate-800/70 bg-[#0b0f17] p-3"
      >
        <CommentThread
          v-for="thread in fileLevelThreads"
          :key="thread.id"
          :thread="thread"
          :current-commit-id="currentCommitId"
          compact
        />
        <CommentComposer
          v-if="fileComposerOpen"
          :context-label="`Comment on file ${filePath}`"
          placeholder="Leave a file-level comment (Markdown supported)"
          submit-label="Comment"
          autofocus
          :busy="creatingThread"
          @submit="submitFileComment"
          @cancel="fileComposerOpen = false"
        />
      </div>

      <div v-if="file.is_binary" class="px-4 py-6 text-center text-xs text-slate-500">
        Binary file changed — inline diff unavailable.
      </div>

      <div v-else-if="file.hunks.length === 0" class="px-4 py-5 text-center text-xs text-slate-500">
        No textual diff hunks.
      </div>

      <!-- Unified Diff View -->
      <div v-else-if="viewMode === 'unified'" class="overflow-x-auto">
        <table class="w-full border-collapse font-mono text-[12px] leading-5">
          <tbody>
            <template v-for="(hunk, hunkIndex) in file.hunks" :key="`${hunkIndex}:${hunk.header}`">
              <tr class="border-y border-slate-800/70 bg-[#131926] text-[11px] text-sky-300/80">
                <td colspan="4" class="px-3 py-1 select-none">{{ hunk.header }}</td>
              </tr>

              <template v-for="(line, lineIndex) in hunk.lines" :key="`${hunkIndex}:${lineIndex}`">
                <tr
                  :id="rowDomId(line)"
                  class="group"
                  :class="unifiedRowClasses(line, hunkIndex)"
                  @click="handleUnifiedRowClick($event, hunkIndex, line)"
                >
                  <td
                    class="w-11 select-none border-r border-slate-800/50 pr-2 text-right text-[11px] text-slate-600 align-top"
                  >
                    {{ line.type === 'no_newline' ? '' : (line.old_line ?? '') }}
                  </td>
                  <td
                    class="w-11 select-none border-r border-slate-800/50 pr-2 text-right text-[11px] text-slate-600 align-top"
                  >
                    {{ line.type === 'no_newline' ? '' : (line.new_line ?? '') }}
                  </td>
                  <td class="w-7 select-none px-0.5 text-center align-top relative">
                    <button
                      v-if="line.type !== 'no_newline'"
                      type="button"
                      class="inline-flex h-4 w-4 items-center justify-center rounded bg-indigo-500 text-[11px] font-bold leading-none text-white opacity-0 shadow-sm transition group-hover:opacity-100 focus:opacity-100 hover:bg-indigo-400"
                      title="Click to comment · Shift+click to extend range"
                      aria-label="Add inline comment"
                      @click.stop="openLineComposer(hunkIndex, line, undefined, $event.shiftKey)"
                    >
                      +
                    </button>
                  </td>
                  <td class="whitespace-pre pr-4 align-top">
                    <template v-if="line.type === 'no_newline'">
                      <span class="text-slate-500">{{ line.content }}</span>
                    </template>
                    <template v-else>
                      <span class="mr-1.5 inline-block w-2.5 select-none" :class="prefixColor(line)">{{ gutterPrefix(line) }}</span>
                      <!-- highlightLine uses highlight.js escaped output -->
                      <span v-html="highlightLine(line.content, language)"></span>
                    </template>
                  </td>
                </tr>

                <tr
                  v-if="threadsForUnifiedLine(line).length > 0 || isComposerAnchorUnified(hunkIndex, line)"
                >
                  <td colspan="4" class="border-y border-slate-800/60 bg-[#0b0f17] px-3 py-2.5">
                    <div class="max-w-3xl space-y-2.5">
                      <CommentThread
                        v-for="thread in threadsForUnifiedLine(line)"
                        :key="thread.id"
                        :thread="thread"
                        :current-commit-id="currentCommitId"
                      />
                      <CommentComposer
                        v-if="isComposerAnchorUnified(hunkIndex, line) && selection"
                        :context-label="selectionContextLabel()"
                        :snippet="selection.snippet"
                        placeholder="Leave an inline comment (Markdown supported)"
                        submit-label="Comment"
                        autofocus
                        :busy="creatingThread"
                        @submit="submitLineComment"
                        @cancel="selection = null"
                      />
                    </div>
                  </td>
                </tr>
              </template>
            </template>
          </tbody>
        </table>
      </div>

      <!-- Split Diff View -->
      <div v-else class="overflow-x-auto">
        <table class="w-full table-fixed border-collapse font-mono text-[12px] leading-5">
          <colgroup>
            <col class="w-11" />
            <col class="w-6" />
            <col class="w-[calc(50%-4.25rem)]" />
            <col class="w-11" />
            <col class="w-6" />
            <col class="w-[calc(50%-4.25rem)]" />
          </colgroup>
          <tbody>
            <template v-for="(hunk, hunkIndex) in file.hunks" :key="`${hunkIndex}:${hunk.header}`">
              <tr class="border-y border-slate-800/70 bg-[#131926] text-[11px] text-sky-300/80">
                <td colspan="6" class="px-3 py-1 select-none">{{ hunk.header }}</td>
              </tr>

              <template v-for="row in buildSplitRows(hunk, hunkIndex)" :key="row.key">
                <tr v-if="row.isNoNewline" class="bg-slate-900/60 italic text-slate-500">
                  <td colspan="6" class="px-3 py-0.5 text-[11px]">{{ row.left?.content }}</td>
                </tr>
                <tr v-else>
                  <!-- Left (old) side -->
                  <td
                    :id="splitCellDomId(row.left, 'old')"
                    class="select-none border-r border-slate-800/50 pr-2 text-right text-[11px] text-slate-600 align-top"
                    :class="splitCellClasses(row.left, hunkIndex, 'old')"
                    @click="handleSplitCellClick($event, hunkIndex, row.left, 'old')"
                  >
                    {{ row.left?.old_line ?? '' }}
                  </td>
                  <td
                    class="group/left select-none px-0.5 text-center align-top"
                    :class="splitCellClasses(row.left, hunkIndex, 'old')"
                  >
                    <button
                      v-if="row.left && row.left.old_line !== undefined"
                      type="button"
                      class="inline-flex h-4 w-4 items-center justify-center rounded bg-indigo-500 text-[11px] font-bold leading-none text-white opacity-0 transition group-hover/left:opacity-100 focus:opacity-100 hover:bg-indigo-400"
                      title="Comment on old line · Shift+click to extend range"
                      aria-label="Add comment on old line"
                      @click.stop="openLineComposer(hunkIndex, row.left, 'old', $event.shiftKey)"
                    >
                      +
                    </button>
                  </td>
                  <td
                    class="overflow-x-auto whitespace-pre border-r border-slate-800/80 pr-3 align-top"
                    :class="splitCellClasses(row.left, hunkIndex, 'old')"
                    @click="handleSplitCellClick($event, hunkIndex, row.left, 'old')"
                  >
                    <template v-if="row.left">
                      <span class="mr-1 inline-block w-2.5 select-none" :class="row.left.type === 'delete' ? 'text-rose-400' : 'text-slate-600'">{{ row.left.type === 'delete' ? '-' : ' ' }}</span>
                      <!-- highlightLine uses highlight.js escaped output -->
                      <span v-html="highlightLine(row.left.content, language)"></span>
                    </template>
                  </td>

                  <!-- Right (new) side -->
                  <td
                    :id="splitCellDomId(row.right, 'new')"
                    class="select-none border-r border-slate-800/50 pr-2 text-right text-[11px] text-slate-600 align-top"
                    :class="splitCellClasses(row.right, hunkIndex, 'new')"
                    @click="handleSplitCellClick($event, hunkIndex, row.right, 'new')"
                  >
                    {{ row.right?.new_line ?? '' }}
                  </td>
                  <td
                    class="group/right select-none px-0.5 text-center align-top"
                    :class="splitCellClasses(row.right, hunkIndex, 'new')"
                  >
                    <button
                      v-if="row.right && row.right.new_line !== undefined"
                      type="button"
                      class="inline-flex h-4 w-4 items-center justify-center rounded bg-indigo-500 text-[11px] font-bold leading-none text-white opacity-0 transition group-hover/right:opacity-100 focus:opacity-100 hover:bg-indigo-400"
                      title="Comment on new line · Shift+click to extend range"
                      aria-label="Add comment on new line"
                      @click.stop="openLineComposer(hunkIndex, row.right, 'new', $event.shiftKey)"
                    >
                      +
                    </button>
                  </td>
                  <td
                    class="overflow-x-auto whitespace-pre pr-3 align-top"
                    :class="splitCellClasses(row.right, hunkIndex, 'new')"
                    @click="handleSplitCellClick($event, hunkIndex, row.right, 'new')"
                  >
                    <template v-if="row.right">
                      <span class="mr-1 inline-block w-2.5 select-none" :class="row.right.type === 'add' ? 'text-emerald-400' : 'text-slate-600'">{{ row.right.type === 'add' ? '+' : ' ' }}</span>
                      <!-- highlightLine uses highlight.js escaped output -->
                      <span v-html="highlightLine(row.right.content, language)"></span>
                    </template>
                  </td>
                </tr>

                <tr
                  v-if="
                    threadsForSplitSide(row.left, 'old').length > 0 ||
                    threadsForSplitSide(row.right, 'new').length > 0 ||
                    isComposerAnchorSplit(hunkIndex, row)
                  "
                >
                  <td colspan="6" class="border-y border-slate-800/60 bg-[#0b0f17] px-3 py-2.5">
                    <div class="max-w-3xl space-y-2.5">
                      <CommentThread
                        v-for="thread in threadsForSplitSide(row.left, 'old')"
                        :key="thread.id"
                        :thread="thread"
                        :current-commit-id="currentCommitId"
                      />
                      <CommentThread
                        v-for="thread in threadsForSplitSide(row.right, 'new')"
                        :key="thread.id"
                        :thread="thread"
                        :current-commit-id="currentCommitId"
                      />
                      <CommentComposer
                        v-if="isComposerAnchorSplit(hunkIndex, row) && selection"
                        :context-label="selectionContextLabel()"
                        :snippet="selection.snippet"
                        placeholder="Leave an inline comment (Markdown supported)"
                        submit-label="Comment"
                        autofocus
                        :busy="creatingThread"
                        @submit="submitLineComment"
                        @cancel="selection = null"
                      />
                    </div>
                  </td>
                </tr>
              </template>
            </template>
          </tbody>
        </table>
      </div>
    </div>
  </article>
</template>
