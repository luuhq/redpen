<script setup lang="ts">
import { computed, ref } from 'vue'
import { getErrorMessage } from '../api/client'
import { useThreads } from '../composables/useThreads'
import type { Comment, Commit, ThreadWithComments } from '../types'
import { threadAnchorId } from '../utils/dom'
import { renderMarkdown } from '../utils/markdown'
import { formatAbsoluteTime, formatRelativeTime } from '../utils/time'
import CommentComposer from './CommentComposer.vue'

const props = defineProps<{
  thread: ThreadWithComments
  currentCommit: Commit
}>()

const {
  addReply,
  setThreadStatus,
  deleteThread,
  updateComment,
  deleteComment,
} = useThreads()

const isStale = computed(
  () => !!props.currentCommit?.commit_id && props.thread.commit_id !== props.currentCommit.commit_id,
)
const shortThreadCommit = computed(() => props.thread.commit_id.slice(0, 8))
const isResolved = computed(() => props.thread.status === 'resolved')
const snippetOpen = ref(true)

const replyOpen = ref(false)
const replyLoading = ref(false)
const statusLoading = ref(false)
const deleteLoading = ref(false)
const actionError = ref<string | null>(null)

const editingCommentId = ref<string | null>(null)
const editLoading = ref(false)

const anchorLabel = computed(() => {
  const thread = props.thread
  if (thread.side === 'commit') return 'Commit'
  if (thread.side === 'file' || thread.start_line == null) return 'File'
  const start = thread.start_line
  const end = thread.end_line ?? start
  if (end !== start) return `Lines ${start}–${end}`
  return `Line ${start}`
})

const anchorSideLabel = computed(() => {
  if (props.thread.side === 'old') return 'old'
  if (props.thread.side === 'new') return 'new'
  return ''
})

function isAgent(comment: Comment): boolean {
  return comment.author_type === 'agent'
}

function authorLabel(comment: Comment): string {
  if (comment.author_type === 'agent') {
    return comment.author_name && comment.author_name !== 'agent'
      ? `Agent · ${comment.author_name}`
      : 'Agent'
  }
  return 'You'
}

function commentMarkdown(comment: Comment): string {
  return renderMarkdown(comment.body)
}

function clearError(): void {
  actionError.value = null
}

async function submitReply(body: string): Promise<void> {
  if (replyLoading.value) return
  replyLoading.value = true
  clearError()
  try {
    await addReply(props.thread.id, body)
    replyOpen.value = false
  } catch (error) {
    actionError.value = getErrorMessage(error)
  } finally {
    replyLoading.value = false
  }
}

async function toggleResolved(): Promise<void> {
  if (statusLoading.value) return
  statusLoading.value = true
  clearError()
  try {
    const nextStatus = isResolved.value ? 'unresolved' : 'resolved'
    await setThreadStatus(props.thread.id, nextStatus, 'user')
  } catch (error) {
    actionError.value = getErrorMessage(error)
  } finally {
    statusLoading.value = false
  }
}

async function removeThread(): Promise<void> {
  if (deleteLoading.value) return
  if (!window.confirm('Delete this comment thread and all of its comments?')) return
  deleteLoading.value = true
  clearError()
  try {
    await deleteThread(props.thread.id)
  } catch (error) {
    actionError.value = getErrorMessage(error)
  } finally {
    deleteLoading.value = false
  }
}

function startEdit(comment: Comment): void {
  clearError()
  editingCommentId.value = comment.id
}

async function saveEdit(commentId: string, body: string): Promise<void> {
  if (editLoading.value) return
  editLoading.value = true
  clearError()
  try {
    await updateComment(commentId, body)
    editingCommentId.value = null
  } catch (error) {
    actionError.value = getErrorMessage(error)
  } finally {
    editLoading.value = false
  }
}

async function removeComment(comment: Comment): Promise<void> {
  if (props.thread.comments.length <= 1) return
  if (!window.confirm('Delete this comment?')) return
  clearError()
  try {
    await deleteComment(comment.id)
  } catch (error) {
    actionError.value = getErrorMessage(error)
  }
}
</script>

<template>
  <div
    :id="threadAnchorId(thread.id)"
    class="rounded-lg border bg-zinc-900/85 shadow-sm transition-colors"
    :class="
      isResolved
        ? 'border-emerald-700/40 bg-emerald-950/15'
        : 'border-zinc-700/80 hover:border-zinc-600/80'
    "
  >
    <div
      class="flex flex-wrap items-center gap-x-2 gap-y-1 rounded-t-lg border-b px-3 py-2 text-[11px]"
      :class="
        isResolved
          ? 'border-emerald-800/30 bg-emerald-950/30'
          : 'border-zinc-800/80 bg-zinc-900/60'
      "
    >
      <span
        class="inline-flex items-center rounded px-1.5 py-0.5 font-semibold uppercase tracking-wide"
        :class="
          isResolved
            ? 'bg-emerald-500/15 text-emerald-300'
            : 'bg-amber-500/15 text-amber-300'
        "
      >
        {{ isResolved ? 'Resolved' : 'Unresolved' }}
      </span>
      <span class="rounded bg-zinc-800 px-1.5 py-0.5 font-mono text-zinc-300">
        {{ anchorLabel }}
      </span>
      <span v-if="anchorSideLabel" class="text-zinc-500">
        {{ anchorSideLabel }}
      </span>
      <span v-if="isResolved && thread.resolved_by" class="text-emerald-400/80">
        by {{ thread.resolved_by }}
      </span>
      <span class="ml-auto text-zinc-500" :title="formatAbsoluteTime(thread.created_at)">
        {{ formatRelativeTime(thread.created_at) }}
      </span>
    </div>

    <div
      v-if="isStale"
      class="border-b border-amber-500/15 bg-amber-500/[0.06] px-3 py-2 text-[11px]"
    >
      <div class="flex flex-wrap items-center gap-2">
        <span
          class="inline-flex items-center gap-1 rounded bg-amber-500/15 px-1.5 py-0.5 font-medium text-amber-300 ring-1 ring-inset ring-amber-500/30"
        >
          <svg class="h-3 w-3" viewBox="0 0 20 20" fill="currentColor" aria-hidden="true">
            <path
              fill-rule="evenodd"
              d="M10 18a8 8 0 100-16 8 8 0 000 16zm1-11a1 1 0 10-2 0v4a1 1 0 102 0V7zm-1 8a1 1 0 100-2 1 1 0 000 2z"
              clip-rule="evenodd"
            />
          </svg>
          Reviewed on earlier revision
          <code class="font-mono text-amber-200">{{ shortThreadCommit }}</code>
        </span>
        <button
          v-if="thread.line_snippet"
          type="button"
          class="text-amber-400/80 underline decoration-amber-500/40 underline-offset-2 hover:text-amber-200"
          @click="snippetOpen = !snippetOpen"
        >
          {{ snippetOpen ? 'Hide snippet' : 'Show snippet' }}
        </button>
      </div>
      <pre
        v-if="thread.line_snippet && snippetOpen"
        class="diff-code mt-1.5 max-h-28 overflow-auto whitespace-pre-wrap rounded border border-amber-500/15 bg-zinc-950/70 px-2 py-1.5 text-zinc-300"
      >{{ thread.line_snippet }}</pre>
    </div>

    <div class="divide-y divide-zinc-800/70">
      <div v-for="comment in thread.comments" :key="comment.id" class="group px-3 py-2.5">
        <div class="mb-1.5 flex flex-wrap items-center gap-2 text-[11px]">
          <span
            class="inline-flex items-center gap-1 rounded px-1.5 py-0.5 font-semibold"
            :class="
              isAgent(comment)
                ? 'bg-violet-500/15 text-violet-300 ring-1 ring-inset ring-violet-500/30'
                : 'bg-sky-500/15 text-sky-300 ring-1 ring-inset ring-sky-500/30'
            "
          >
            <span
              class="h-1.5 w-1.5 rounded-full"
              :class="isAgent(comment) ? 'bg-violet-400' : 'bg-sky-400'"
            ></span>
            {{ authorLabel(comment) }}
          </span>
          <span
            class="text-zinc-500"
            :title="formatAbsoluteTime(comment.created_at)"
          >
            {{ formatRelativeTime(comment.created_at) }}
          </span>
          <span
            v-if="comment.updated_at && comment.updated_at !== comment.created_at"
            class="text-zinc-600"
            :title="`Edited ${formatAbsoluteTime(comment.updated_at)}`"
          >
            edited
          </span>
          <div
            v-if="editingCommentId !== comment.id"
            class="ml-auto flex items-center gap-1 opacity-0 transition-opacity group-hover:opacity-100 focus-within:opacity-100"
          >
            <button
              type="button"
              class="rounded px-1.5 py-0.5 text-zinc-500 hover:bg-zinc-800 hover:text-zinc-200"
              @click="startEdit(comment)"
            >
              Edit
            </button>
            <button
              v-if="thread.comments.length > 1"
              type="button"
              class="rounded px-1.5 py-0.5 text-zinc-500 hover:bg-rose-500/10 hover:text-rose-300"
              @click="removeComment(comment)"
            >
              Delete
            </button>
          </div>
        </div>

        <CommentComposer
          v-if="editingCommentId === comment.id"
          :key="`edit-${comment.id}`"
          :initial-body="comment.body"
          submit-label="Save"
          :loading="editLoading"
          autofocus
          @submit="saveEdit(comment.id, $event)"
          @cancel="editingCommentId = null"
        />
        <!-- eslint-disable-next-line vue/no-v-html -->
        <div
          v-else
          class="comment-markdown"
          v-html="commentMarkdown(comment)"
        ></div>
      </div>
    </div>

    <div v-if="actionError" class="border-t border-rose-500/20 bg-rose-500/10 px-3 py-2 text-xs text-rose-300">
      {{ actionError }}
    </div>

    <div class="border-t border-zinc-800/80 px-3 py-2">
      <div class="flex flex-wrap items-center gap-1.5">
        <button
          type="button"
          class="inline-flex items-center gap-1.5 rounded-md border border-zinc-700/80 bg-zinc-900 px-2 py-1 text-xs font-medium text-zinc-300 transition-colors hover:border-zinc-600 hover:bg-zinc-800 hover:text-zinc-100"
          @click="replyOpen = !replyOpen"
        >
          <svg class="h-3.5 w-3.5" viewBox="0 0 20 20" fill="currentColor" aria-hidden="true">
            <path
              fill-rule="evenodd"
              d="M3 5a2 2 0 012-2h10a2 2 0 012 2v7a2 2 0 01-2 2H9.414l-3.707 3.707A1 1 0 014 17v-3H5a2 2 0 01-2-2V5zm6 3a1 1 0 112 0v1h1a1 1 0 110 2h-1v1a1 1 0 11-2 0v-1H8a1 1 0 110-2h1V8z"
              clip-rule="evenodd"
            />
          </svg>
          {{ replyOpen ? 'Close reply' : 'Reply' }}
        </button>

        <button
          type="button"
          class="inline-flex items-center gap-1.5 rounded-md border px-2 py-1 text-xs font-medium transition-colors disabled:opacity-50"
          :class="
            isResolved
              ? 'border-amber-600/50 bg-amber-500/10 text-amber-300 hover:bg-amber-500/20'
              : 'border-emerald-600/50 bg-emerald-500/10 text-emerald-300 hover:bg-emerald-500/20'
          "
          :disabled="statusLoading"
          @click="toggleResolved"
        >
          <svg
            v-if="isResolved"
            class="h-3.5 w-3.5"
            viewBox="0 0 20 20"
            fill="currentColor"
            aria-hidden="true"
          >
            <path
              fill-rule="evenodd"
              d="M4.293 4.293a1 1 0 011.414 0L10 8.586l4.293-4.293a1 1 0 111.414 1.414L11.414 10l4.293 4.293a1 1 0 01-1.414 1.414L10 11.414l-4.293 4.293a1 1 0 01-1.414-1.414L8.586 10 4.293 5.707a1 1 0 010-1.414z"
              clip-rule="evenodd"
            />
          </svg>
          <svg
            v-else
            class="h-3.5 w-3.5"
            viewBox="0 0 20 20"
            fill="currentColor"
            aria-hidden="true"
          >
            <path
              fill-rule="evenodd"
              d="M16.707 5.293a1 1 0 010 1.414l-8 8a1 1 0 01-1.414 0l-4-4a1 1 0 011.414-1.414L8 12.586l7.293-7.293a1 1 0 011.414 0z"
              clip-rule="evenodd"
            />
          </svg>
          {{ statusLoading ? 'Saving...' : isResolved ? 'Reopen' : 'Resolve' }}
        </button>

        <button
          type="button"
          class="ml-auto inline-flex items-center gap-1.5 rounded-md border border-transparent px-2 py-1 text-xs font-medium text-zinc-500 transition-colors hover:border-rose-500/30 hover:bg-rose-500/10 hover:text-rose-300 disabled:opacity-50"
          :disabled="deleteLoading"
          @click="removeThread"
        >
          <svg class="h-3.5 w-3.5" viewBox="0 0 20 20" fill="currentColor" aria-hidden="true">
            <path
              fill-rule="evenodd"
              d="M9 2a1 1 0 00-.894.553L7.382 4H4a1 1 0 000 2v10a2 2 0 002 2h8a2 2 0 002-2V6a1 1 0 100-2h-3.382l-.724-1.447A1 1 0 0011 2H9zM7 8a1 1 0 012 0v6a1 1 0 11-2 0V8zm5-1a1 1 0 00-1 1v6a1 1 0 102 0V8a1 1 0 00-1-1z"
              clip-rule="evenodd"
            />
          </svg>
          {{ deleteLoading ? 'Deleting...' : 'Delete' }}
        </button>
      </div>

      <div v-if="replyOpen" class="mt-2">
        <CommentComposer
          placeholder="Write a reply... (Markdown supported)"
          submit-label="Reply"
          :loading="replyLoading"
          autofocus
          @submit="submitReply"
          @cancel="replyOpen = false"
        />
      </div>
    </div>
  </div>
</template>
