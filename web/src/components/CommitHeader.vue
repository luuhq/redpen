<script setup lang="ts">
import { computed, nextTick, onUnmounted, ref, watch } from 'vue'
import { getErrorMessage } from '../api/client'
import { useCommits } from '../composables/useCommits'
import { useRepos } from '../composables/useRepos'
import { useThreads } from '../composables/useThreads'
import type { Commit, FileSummary, ThreadWithComments } from '../types'
import { copyText, scrollToFile } from '../utils/dom'
import { statusBadgeClass, statusLetter, statusLabel } from '../utils/status'
import { formatAbsoluteTime, formatRelativeTime } from '../utils/time'
import CommentComposer from './CommentComposer.vue'
import CommentThread from './CommentThread.vue'

const props = defineProps<{
  commit: Commit
  files: FileSummary[]
  threads: ThreadWithComments[]
}>()

const { activeRepo, activeRepoId } = useRepos()
const {
  selectCommit,
  showResolved,
  setCommitTitle,
} = useCommits()
const { createThread } = useThreads()

const copiedField = ref<'change' | 'commit' | null>(null)
let copyTimer: number | null = null

const composerOpen = ref(false)
const creating = ref(false)
const createError = ref<string | null>(null)

const description = computed(() => (props.commit.description || '').trim())
const commitTitle = computed(() => description.value.split(/\r?\n/, 1)[0]?.trim() ?? '')
const hasDescriptionBody = computed(() => description.value.split(/\r?\n/).slice(1).join('\n').trim().length > 0)

const editingTitle = ref(false)
const titleInput = ref('')
const titleError = ref<string | null>(null)
const savingTitle = ref(false)
const titleInputRef = ref<HTMLInputElement | null>(null)

watch(
  () => props.commit.change_id,
  () => {
    editingTitle.value = false
    titleInput.value = ''
    titleError.value = null
    savingTitle.value = false
  },
)

function startEditTitle(): void {
  if (props.commit.immutable) return
  titleInput.value = commitTitle.value
  titleError.value = null
  editingTitle.value = true
  void nextTick(() => {
    titleInputRef.value?.focus()
    titleInputRef.value?.select()
  })
}

function cancelEditTitle(): void {
  if (savingTitle.value) return
  editingTitle.value = false
  titleError.value = null
}

async function saveCommitTitle(): Promise<void> {
  if (savingTitle.value) return
  const trimmedTitle = titleInput.value.trim()
  if (!trimmedTitle) {
    titleError.value = 'Commit title cannot be empty.'
    return
  }
  const repoId = activeRepoId.value
  if (!repoId) return
  savingTitle.value = true
  titleError.value = null
  try {
    await setCommitTitle(
      repoId,
      props.commit.change_id || props.commit.commit_id,
      trimmedTitle,
      props.commit.change_id,
    )
    editingTitle.value = false
  } catch (error) {
    titleError.value = getErrorMessage(error)
  } finally {
    savingTitle.value = false
  }
}

const commitThreads = computed(() =>
  props.threads.filter((thread) => {
    const isCommitThread =
      thread.side === 'commit' || (!thread.file_path && thread.start_line == null)
    if (!isCommitThread) return false
    if (!showResolved.value && thread.status === 'resolved') return false
    return true
  }),
)

async function copyField(field: 'change' | 'commit', value: string): Promise<void> {
  const ok = await copyText(value)
  if (!ok) return
  copiedField.value = field
  if (copyTimer !== null) {
    window.clearTimeout(copyTimer)
  }
  copyTimer = window.setTimeout(() => {
    copiedField.value = null
    copyTimer = null
  }, 1500)
}

function openParent(parentCommitId: string): void {
  const repoId = activeRepoId.value
  if (!repoId) return
  void selectCommit(repoId, parentCommitId)
}

function openComposer(): void {
  composerOpen.value = !composerOpen.value
  createError.value = null
}

async function submitCommitComment(body: string): Promise<void> {
  const repoId = activeRepoId.value
  if (!repoId || creating.value) return
  creating.value = true
  createError.value = null
  try {
    await createThread(repoId, {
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
    })
    composerOpen.value = false
  } catch (error) {
    createError.value = getErrorMessage(error)
  } finally {
    creating.value = false
  }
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

function summaryDisplayPath(file: FileSummary): string {
  if ((file.status === 'renamed' || file.status === 'copied') && file.old_path) {
    return `${file.old_path} → ${file.path}`
  }
  return file.path
}

onUnmounted(() => {
  if (copyTimer !== null) {
    window.clearTimeout(copyTimer)
  }
})
</script>

<template>
  <section class="border-b border-zinc-800 bg-zinc-950 px-4 py-4 sm:px-6">
    <div class="space-y-3">
      <!-- IDs, badges, and author metadata -->
      <div class="flex flex-wrap items-start justify-between gap-3">
        <div class="min-w-0 flex-1 space-y-1.5">
          <div class="flex flex-wrap items-center gap-1.5">
            <span
              v-if="commit.current_working_copy"
              class="inline-flex items-center rounded bg-amber-500/15 px-1.5 py-0.5 text-[10px] font-semibold text-amber-300 ring-1 ring-inset ring-amber-500/30"
            >
              @ working copy
              <template v-if="activeRepo?.workspace_name">
                · {{ activeRepo.workspace_name }}
              </template>
            </span>
            <span
              v-for="workspace in otherWorkingCopyWorkspaces(commit)"
              :key="`hwc-${workspace}`"
              class="rounded border border-zinc-700 bg-zinc-800/70 px-1.5 py-0.5 font-mono text-[10px] font-medium text-zinc-300"
              :title="`Working copy of workspace ${workspace}`"
            >
              {{ workspace }}@ working copy
            </span>
            <span
              v-if="commit.empty"
              class="rounded bg-zinc-800 px-1.5 py-0.5 text-[10px] font-medium text-zinc-400"
            >
              empty
            </span>
            <span
              v-if="commit.conflict"
              class="rounded bg-rose-500/15 px-1.5 py-0.5 text-[10px] font-semibold text-rose-300 ring-1 ring-inset ring-rose-500/30"
            >
              conflict
            </span>
            <span
              v-if="commit.immutable"
              class="rounded bg-zinc-800 px-1.5 py-0.5 text-[10px] font-medium text-zinc-500"
            >
              immutable
            </span>
            <span
              v-for="bookmark in commit.bookmarks"
              :key="`hb-${bookmark}`"
              class="rounded border border-sky-500/30 bg-sky-500/10 px-1.5 py-0.5 text-[10px] font-medium text-sky-300"
              :title="`Bookmark: ${bookmark}`"
            >
              {{ bookmark }}
            </span>
            <span
              v-for="remoteBookmark in commit.remote_bookmarks"
              :key="`hrb-${remoteBookmark}`"
              class="rounded border border-teal-500/30 bg-teal-500/10 px-1.5 py-0.5 text-[10px] font-medium text-teal-300"
              :title="`Remote bookmark: ${remoteBookmark}`"
            >
              {{ remoteBookmark }}
            </span>
            <span
              v-for="tag in commit.tags"
              :key="`ht-${tag}`"
              class="rounded border border-violet-500/30 bg-violet-500/10 px-1.5 py-0.5 text-[10px] font-medium text-violet-300"
            >
              {{ tag }}
            </span>
          </div>

          <div class="flex flex-wrap items-center gap-x-2 gap-y-1 text-[11px]">
            <span class="text-zinc-500">change</span>
            <button
              type="button"
              class="group inline-flex max-w-full items-center gap-1.5 rounded border border-zinc-800 bg-zinc-900/70 px-1.5 py-0.5 font-mono text-[11px] text-rose-300 transition-colors hover:border-rose-500/40 hover:bg-rose-500/10"
              :title="`Click to copy change ID: ${commit.change_id}`"
              @click="copyField('change', commit.change_id)"
            >
              <span class="break-all">{{ commit.change_id }}</span>
              <span class="shrink-0 text-[10px] text-zinc-500 group-hover:text-rose-300">
                {{ copiedField === 'change' ? 'Copied' : 'Copy' }}
              </span>
            </button>
            <span class="text-zinc-500">commit</span>
            <button
              type="button"
              class="group inline-flex max-w-full items-center gap-1.5 rounded border border-zinc-800 bg-zinc-900/70 px-1.5 py-0.5 font-mono text-[11px] text-zinc-300 transition-colors hover:border-sky-500/40 hover:bg-sky-500/10"
              :title="`Click to copy commit ID: ${commit.commit_id}`"
              @click="copyField('commit', commit.commit_id)"
            >
              <span class="break-all">{{ commit.commit_id }}</span>
              <span class="shrink-0 text-[10px] text-zinc-500 group-hover:text-sky-300">
                {{ copiedField === 'commit' ? 'Copied' : 'Copy' }}
              </span>
            </button>
          </div>
        </div>

        <div class="shrink-0 space-y-0.5 text-right text-[11px] text-zinc-500">
          <div class="text-xs text-zinc-300">
            {{ commit.author_name }}
            <span v-if="commit.author_email" class="text-zinc-500">&lt;{{ commit.author_email }}&gt;</span>
          </div>
          <div :title="formatAbsoluteTime(commit.author_timestamp)">
            {{ formatAbsoluteTime(commit.author_timestamp) }}
            <span class="text-zinc-600">· {{ formatRelativeTime(commit.author_timestamp) }}</span>
          </div>
        </div>
      </div>

      <!-- Full commit description -->
      <div class="rounded-lg border border-zinc-800/80 bg-zinc-900/40 px-4 py-3">
        <div class="mb-2 flex items-center justify-between gap-2">
          <span class="text-[11px] font-semibold uppercase tracking-wider text-zinc-500">
            Commit title
          </span>
          <button
            v-if="!editingTitle"
            type="button"
            class="inline-flex items-center gap-1 rounded border border-zinc-700/80 bg-zinc-900 px-2 py-1 text-[11px] font-medium text-zinc-300 transition-colors hover:border-zinc-600 hover:bg-zinc-800 hover:text-zinc-100 disabled:cursor-not-allowed disabled:opacity-50"
            :disabled="commit.immutable"
            :title="
              commit.immutable
                ? 'Immutable commits cannot be edited'
                : commitTitle
                  ? 'Edit commit title'
                  : 'Set commit title'
            "
            @click="startEditTitle"
          >
            <svg class="h-3 w-3" viewBox="0 0 20 20" fill="currentColor" aria-hidden="true">
              <path
                d="M13.586 3.586a2 2 0 112.828 2.828l-.793.793-2.828-2.828.793-.793zM11.379 5.793L3 14.172V17h2.828l8.38-8.379-2.83-2.828z"
              />
            </svg>
            {{ commitTitle ? 'Edit title' : 'Set title' }}
          </button>
        </div>

        <form
          v-if="editingTitle"
          class="space-y-2"
          @submit.prevent="saveCommitTitle"
        >
          <input
            ref="titleInputRef"
            v-model="titleInput"
            type="text"
            placeholder="Commit title"
            autocomplete="off"
            spellcheck="false"
            class="block w-full rounded-md border border-zinc-700 bg-zinc-950 px-3 py-2 text-sm text-zinc-100 placeholder:text-zinc-600 focus:border-red-500/70 focus:outline-none focus:ring-1 focus:ring-red-500/40 disabled:opacity-60"
            :disabled="savingTitle"
            @keydown.esc.prevent="cancelEditTitle"
          />
          <p v-if="hasDescriptionBody" class="text-[11px] text-zinc-500">
            Only the first line changes; the existing description body is preserved.
          </p>
          <p
            v-if="titleError"
            class="rounded-md border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-xs text-rose-300"
            role="alert"
          >
            {{ titleError }}
          </p>
          <div class="flex items-center justify-end gap-2">
            <button
              type="button"
              class="rounded-md px-2.5 py-1 text-[11px] font-medium text-zinc-400 transition-colors hover:bg-zinc-800 hover:text-zinc-200 disabled:opacity-50"
              :disabled="savingTitle"
              @click="cancelEditTitle"
            >
              Cancel
            </button>
            <button
              type="submit"
              class="inline-flex items-center gap-1.5 rounded-md bg-red-600 px-3 py-1 text-[11px] font-semibold text-white transition-colors hover:bg-red-500 disabled:cursor-not-allowed disabled:opacity-50"
              :disabled="savingTitle || !titleInput.trim()"
            >
              {{ savingTitle ? 'Saving...' : 'Save title' }}
            </button>
          </div>
        </form>
        <template v-else>
          <pre
            v-if="description"
            class="whitespace-pre-wrap break-words font-sans text-sm leading-relaxed text-zinc-100"
          >{{ description }}</pre>
          <p v-else class="text-sm italic text-zinc-500">(no title set)</p>
        </template>
      </div>

      <!-- Parents & actions -->
      <div class="flex flex-wrap items-center gap-2">
        <div class="flex flex-wrap items-center gap-1.5 text-[11px] text-zinc-500">
          <span>Parents:</span>
          <template v-if="commit.parents.length > 0">
            <button
              v-for="parent in commit.parents"
              :key="parent"
              type="button"
              class="inline-flex items-center gap-1 rounded border border-zinc-800 bg-zinc-900/70 px-1.5 py-0.5 font-mono text-[11px] text-zinc-300 transition-colors hover:border-red-500/40 hover:bg-red-500/10 hover:text-red-200"
              :title="`View parent commit ${parent}`"
              @click="openParent(parent)"
            >
              <svg class="h-3 w-3 text-zinc-500" viewBox="0 0 20 20" fill="currentColor" aria-hidden="true">
                <path
                  fill-rule="evenodd"
                  d="M12.707 5.293a1 1 0 010 1.414L9.414 10l3.293 3.293a1 1 0 01-1.414 1.414l-4-4a1 1 0 010-1.414l4-4a1 1 0 011.414 0z"
                  clip-rule="evenodd"
                />
              </svg>
              {{ parent.slice(0, 8) }}
            </button>
          </template>
          <span v-else class="text-zinc-600">(root)</span>
        </div>

        <div class="ml-auto flex flex-wrap items-center gap-2">
          <button
            type="button"
            class="inline-flex items-center gap-1.5 rounded-md border border-red-500/40 bg-red-500/10 px-2.5 py-1.5 text-xs font-medium text-red-200 transition-colors hover:border-red-500/60 hover:bg-red-500/20"
            @click="openComposer"
          >
            <svg class="h-3.5 w-3.5" viewBox="0 0 20 20" fill="currentColor" aria-hidden="true">
              <path
                fill-rule="evenodd"
                d="M18 10c0 3.866-3.582 7-8 7a9.06 9.06 0 01-2.347-.306c-.584.296-1.925.864-4.181 1.234.2-.425.7-1.847.91-2.6C3.23 14.19 2 12.22 2 10c0-3.866 3.582-7 8-7s8 3.134 8 7z"
                clip-rule="evenodd"
              />
            </svg>
            {{ composerOpen ? 'Close commit comment' : 'Comment on commit' }}
          </button>
        </div>
      </div>

      <!-- Commit-level composer -->
      <div v-if="composerOpen" class="space-y-2">
        <CommentComposer
          placeholder="Leave a comment on this commit... (Markdown supported)"
          submit-label="Comment on commit"
          :loading="creating"
          autofocus
          @submit="submitCommitComment"
          @cancel="composerOpen = false"
        />
        <p
          v-if="createError"
          class="rounded-md border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-xs text-rose-300"
        >
          {{ createError }}
        </p>
      </div>

      <!-- Commit-level threads -->
      <div v-if="commitThreads.length > 0" class="space-y-2">
        <h3 class="text-[11px] font-semibold uppercase tracking-wider text-zinc-500">
          Commit comments ({{ commitThreads.length }})
        </h3>
        <CommentThread
          v-for="thread in commitThreads"
          :key="thread.id"
          :thread="thread"
          :current-commit="commit"
        />
      </div>

      <!-- Changed files summary -->
      <div class="pt-1">
        <div class="mb-1.5 flex items-center justify-between gap-2">
          <h3 class="text-[11px] font-semibold uppercase tracking-wider text-zinc-500">
            Changed files ({{ files.length }})
          </h3>
          <span v-if="files.length > 0" class="text-[10px] text-zinc-600">
            Click a file to jump to its diff
          </span>
        </div>
        <div
          v-if="files.length === 0"
          class="rounded-md border border-dashed border-zinc-800 px-3 py-2 text-xs italic text-zinc-500"
        >
          No file changes in this commit.
        </div>
        <div
          v-else
          class="grid max-h-56 gap-1 overflow-y-auto rounded-lg border border-zinc-800/80 bg-zinc-900/30 p-1.5 sm:grid-cols-2"
        >
          <button
            v-for="file in files"
            :key="`${file.status}:${file.old_path ?? ''}:${file.path}`"
            type="button"
            class="flex min-w-0 items-center gap-2 rounded px-1.5 py-1 text-left transition-colors hover:bg-zinc-800/80"
            :title="`${statusLabel(file.status)} — click to scroll to diff`"
            @click="scrollToFile(file.path)"
          >
            <span
              class="inline-flex h-4 w-4 shrink-0 items-center justify-center rounded font-mono text-[10px] font-bold leading-none ring-1 ring-inset"
              :class="statusBadgeClass(file.status)"
            >
              {{ statusLetter(file.status) }}
            </span>
            <span class="truncate font-mono text-[11px] text-zinc-300">
              {{ summaryDisplayPath(file) }}
            </span>
          </button>
        </div>
      </div>
    </div>
  </section>
</template>
