<script setup lang="ts">
import { computed, onMounted, onUnmounted, watch } from 'vue'
import { useRepos } from '../composables/useRepos'
import { useThreads } from '../composables/useThreads'
import type { Comment, ThreadWithComments } from '../types'
import { formatAbsoluteTime, formatRelativeTime } from '../utils/time'

const props = defineProps<{
  open: boolean
}>()

const emit = defineEmits<{
  close: []
  jump: [thread: ThreadWithComments]
}>()

const { activeRepo, activeRepoId } = useRepos()
const {
  unresolvedThreads,
  unresolvedLoading,
  unresolvedError,
  loadUnresolvedThreads,
} = useThreads()

watch(
  () => [props.open, activeRepoId.value] as const,
  ([isOpen, repoId]) => {
    if (isOpen && repoId) {
      void loadUnresolvedThreads(repoId)
    }
  },
  { immediate: true },
)

interface ThreadGroup {
  changeId: string
  threads: ThreadWithComments[]
}

const groups = computed<ThreadGroup[]>(() => {
  const map = new Map<string, ThreadWithComments[]>()
  for (const thread of unresolvedThreads.value) {
    const key = thread.change_id || 'unknown'
    const existing = map.get(key)
    if (existing) {
      existing.push(thread)
    } else {
      map.set(key, [thread])
    }
  }
  return Array.from(map.entries()).map(([changeId, threads]) => ({ changeId, threads }))
})

function shortId(id: string): string {
  return id.length > 8 ? id.slice(0, 8) : id
}

function anchorLabel(thread: ThreadWithComments): string {
  if (thread.side === 'commit') return 'Commit'
  if (thread.side === 'file' || thread.start_line == null) return 'File'
  const start = thread.start_line
  const end = thread.end_line ?? start
  const side = thread.side === 'old' ? 'old ' : 'new '
  return end !== start ? `${side}lines ${start}–${end}` : `${side}line ${start}`
}

function latestComment(thread: ThreadWithComments): Comment | null {
  if (!thread.comments || thread.comments.length === 0) return null
  return thread.comments[thread.comments.length - 1]
}

function isAgent(comment: Comment): boolean {
  return comment.author_type === 'agent'
}

function jump(thread: ThreadWithComments): void {
  emit('jump', thread)
  emit('close')
}

function onGlobalKeydown(event: KeyboardEvent): void {
  if (event.key === 'Escape' && props.open) {
    emit('close')
  }
}

onMounted(() => {
  window.addEventListener('keydown', onGlobalKeydown)
})

onUnmounted(() => {
  window.removeEventListener('keydown', onGlobalKeydown)
})
</script>

<template>
  <Teleport to="body">
    <Transition
      enter-active-class="transition-opacity duration-200 ease-out"
      enter-from-class="opacity-0"
      enter-to-class="opacity-100"
      leave-active-class="transition-opacity duration-150 ease-in"
      leave-from-class="opacity-100"
      leave-to-class="opacity-0"
    >
      <div
        v-if="open"
        class="fixed inset-0 z-40 bg-black/60 backdrop-blur-[2px]"
        @click="emit('close')"
      ></div>
    </Transition>

    <Transition
      enter-active-class="transition-transform duration-200 ease-out"
      enter-from-class="translate-x-full"
      enter-to-class="translate-x-0"
      leave-active-class="transition-transform duration-150 ease-in"
      leave-from-class="translate-x-0"
      leave-to-class="translate-x-full"
    >
      <aside
        v-if="open"
        class="fixed inset-y-0 right-0 z-50 flex w-full max-w-md flex-col border-l border-zinc-800 bg-zinc-950 shadow-2xl shadow-black/70"
        role="dialog"
        aria-modal="true"
        aria-label="Unresolved comments"
      >
        <div class="flex shrink-0 items-center gap-2 border-b border-zinc-800 px-4 py-3.5">
          <div class="min-w-0">
            <h2 class="flex items-center gap-2 text-sm font-semibold text-zinc-100">
              Unresolved Comments
              <span
                class="inline-flex min-w-5 items-center justify-center rounded-full bg-rose-500/20 px-1.5 py-0.5 text-[11px] font-semibold leading-none text-rose-300 ring-1 ring-inset ring-rose-500/40"
              >
                {{ unresolvedThreads.length }}
              </span>
            </h2>
            <p v-if="activeRepo" class="mt-0.5 truncate font-mono text-[11px] text-zinc-500">
              {{ activeRepo.name }}
            </p>
          </div>
          <button
            type="button"
            class="ml-auto rounded-md p-1 text-zinc-500 transition-colors hover:bg-zinc-800 hover:text-zinc-200"
            aria-label="Close unresolved comments"
            @click="emit('close')"
          >
            <svg class="h-4 w-4" viewBox="0 0 20 20" fill="currentColor" aria-hidden="true">
              <path
                fill-rule="evenodd"
                d="M4.293 4.293a1 1 0 011.414 0L10 8.586l4.293-4.293a1 1 0 111.414 1.414L11.414 10l4.293 4.293a1 1 0 01-1.414 1.414L10 11.414l-4.293 4.293a1 1 0 01-1.414-1.414L8.586 10 4.293 5.707a1 1 0 010-1.414z"
                clip-rule="evenodd"
              />
            </svg>
          </button>
        </div>

        <div class="min-h-0 flex-1 overflow-y-auto">
          <div
            v-if="unresolvedLoading && unresolvedThreads.length === 0"
            class="space-y-2 p-4"
          >
            <div
              v-for="n in 4"
              :key="n"
              class="animate-pulse rounded-lg border border-zinc-900 bg-zinc-900/40 p-3"
            >
              <div class="h-3 w-24 rounded bg-zinc-800"></div>
              <div class="mt-2 h-3 w-4/5 rounded bg-zinc-800/70"></div>
              <div class="mt-2 h-2.5 w-32 rounded bg-zinc-900"></div>
            </div>
          </div>

          <div
            v-else-if="unresolvedError"
            class="m-4 rounded-lg border border-rose-500/30 bg-rose-500/10 px-3 py-2.5 text-xs text-rose-200"
            role="alert"
          >
            {{ unresolvedError }}
          </div>

          <div
            v-else-if="unresolvedThreads.length === 0"
            class="flex h-full flex-col items-center justify-center gap-2 px-6 py-10 text-center"
          >
            <span class="flex h-10 w-10 items-center justify-center rounded-full bg-emerald-500/10 text-emerald-400">
              <svg class="h-5 w-5" viewBox="0 0 20 20" fill="currentColor" aria-hidden="true">
                <path
                  fill-rule="evenodd"
                  d="M16.707 5.293a1 1 0 010 1.414l-8 8a1 1 0 01-1.414 0l-4-4a1 1 0 011.414-1.414L8 12.586l7.293-7.293a1 1 0 011.414 0z"
                  clip-rule="evenodd"
                />
              </svg>
            </span>
            <p class="text-sm font-medium text-zinc-300">All caught up</p>
            <p class="max-w-xs text-xs text-zinc-500">
              There are no unresolved review comments in this repository.
            </p>
          </div>

          <div v-else class="space-y-4 p-3">
            <div v-for="group in groups" :key="group.changeId" class="space-y-2">
              <div class="flex items-center gap-2 px-1">
                <span
                  class="rounded border border-zinc-800 bg-zinc-900 px-1.5 py-0.5 font-mono text-[11px] font-semibold text-rose-300"
                  :title="`Change ID: ${group.changeId}`"
                >
                  {{ shortId(group.changeId) }}
                </span>
                <span class="text-[11px] text-zinc-500">
                  {{ group.threads.length }} unresolved
                </span>
              </div>

              <button
                v-for="thread in group.threads"
                :key="thread.id"
                type="button"
                class="block w-full rounded-lg border border-zinc-800 bg-zinc-900/55 p-3 text-left transition-colors hover:border-red-500/40 hover:bg-zinc-900"
                :title="`Jump to change ${group.changeId}${thread.file_path ? ` · ${thread.file_path}` : ''}`"
                @click="jump(thread)"
              >
                <div class="flex flex-wrap items-center gap-1.5">
                  <span
                    v-if="thread.side !== 'commit' && thread.file_path"
                    class="min-w-0 truncate font-mono text-[11px] font-medium text-zinc-200"
                  >
                    {{ thread.file_path }}
                  </span>
                  <span
                    v-else
                    class="font-mono text-[11px] font-medium text-zinc-200"
                  >
                    Commit comment
                  </span>
                  <span
                    class="rounded bg-zinc-800 px-1.5 py-0.5 font-mono text-[10px] text-zinc-400"
                  >
                    {{ anchorLabel(thread) }}
                  </span>
                </div>

                <pre
                  v-if="thread.line_snippet"
                  class="diff-code mt-1.5 max-h-16 overflow-hidden whitespace-pre-wrap rounded border border-zinc-800/80 bg-zinc-950/70 px-2 py-1 text-[11px] text-zinc-400"
                >{{ thread.line_snippet }}</pre>

                <div v-if="latestComment(thread)" class="mt-2">
                  <div class="flex items-center gap-1.5 text-[10px]">
                    <span
                      class="inline-flex items-center rounded px-1 py-0.5 font-semibold"
                      :class="
                        isAgent(latestComment(thread)!)
                          ? 'bg-violet-500/15 text-violet-300'
                          : 'bg-sky-500/15 text-sky-300'
                      "
                    >
                      {{
                        isAgent(latestComment(thread)!)
                          ? latestComment(thread)!.author_name && latestComment(thread)!.author_name !== 'agent'
                            ? `Agent · ${latestComment(thread)!.author_name}`
                            : 'Agent'
                          : 'You'
                      }}
                    </span>
                    <span
                      class="text-zinc-600"
                      :title="formatAbsoluteTime(latestComment(thread)!.created_at)"
                    >
                      {{ formatRelativeTime(latestComment(thread)!.created_at) }}
                    </span>
                    <span v-if="thread.comments.length > 1" class="text-zinc-600">
                      · {{ thread.comments.length }} comments
                    </span>
                  </div>
                  <p class="mt-1 line-clamp-2 whitespace-pre-wrap break-words text-xs leading-relaxed text-zinc-300">
                    {{ latestComment(thread)!.body }}
                  </p>
                </div>

                <div class="mt-2 flex items-center justify-end gap-1 text-[10px] text-zinc-500">
                  <span class="transition-colors group-hover:text-red-300">Jump to thread</span>
                  <svg class="h-3 w-3" viewBox="0 0 20 20" fill="currentColor" aria-hidden="true">
                    <path
                      fill-rule="evenodd"
                      d="M7.293 14.707a1 1 0 010-1.414L10.586 10 7.293 6.707a1 1 0 011.414-1.414l4 4a1 1 0 010 1.414l-4 4a1 1 0 01-1.414 0z"
                      clip-rule="evenodd"
                    />
                  </svg>
                </div>
              </button>
            </div>
          </div>
        </div>
      </aside>
    </Transition>
  </Teleport>
</template>
