<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted } from 'vue'
import type { ThreadWithComments } from '../types'
import { firstLine, relativeTime, shortId } from '../lib/format'

const props = defineProps<{
  open: boolean
  threads: ThreadWithComments[]
  loading?: boolean
  error?: string | null
}>()

const emit = defineEmits<{
  close: []
  jump: [thread: ThreadWithComments]
}>()

interface ThreadGroup {
  changeId: string
  commitId: string
  threads: ThreadWithComments[]
}

const groups = computed<ThreadGroup[]>(() => {
  const map = new Map<string, ThreadGroup>()
  for (const thread of props.threads) {
    let group = map.get(thread.change_id)
    if (!group) {
      group = {
        changeId: thread.change_id,
        commitId: thread.commit_id,
        threads: [],
      }
      map.set(thread.change_id, group)
    }
    group.threads.push(thread)
  }
  return Array.from(map.values())
})

function locationLabel(thread: ThreadWithComments): string {
  if (thread.side === 'commit' || !thread.file_path) return 'Commit comment'
  if (thread.side === 'file' || !thread.start_line) return thread.file_path
  const range =
    thread.end_line && thread.end_line !== thread.start_line
      ? `${thread.start_line}–${thread.end_line}`
      : `${thread.start_line}`
  return `${thread.file_path}:${range}`
}

function handleKeydown(event: KeyboardEvent) {
  if (props.open && event.key === 'Escape') {
    emit('close')
  }
}

onMounted(() => {
  window.addEventListener('keydown', handleKeydown)
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', handleKeydown)
})
</script>

<template>
  <Teleport to="body">
    <div v-if="open" class="fixed inset-0 z-40 flex justify-end">
      <div
        class="fixed inset-0 bg-black/50 backdrop-blur-[1px]"
        aria-hidden="true"
        @click="emit('close')"
      ></div>

      <aside
        class="relative z-10 flex h-full w-full max-w-md flex-col border-l border-slate-700/80 bg-[#0f131c] shadow-2xl shadow-black/50"
        role="dialog"
        aria-modal="true"
        aria-label="Unresolved comments"
      >
        <header class="flex shrink-0 items-center justify-between border-b border-slate-800/80 px-4 py-3">
          <div class="flex items-center gap-2">
            <h2 class="text-sm font-semibold text-slate-100">Unresolved Comments</h2>
            <span
              class="rounded-full border border-amber-500/35 bg-amber-500/15 px-2 py-0.5 font-mono text-[10px] font-semibold text-amber-200"
            >
              {{ threads.length }}
            </span>
          </div>
          <button
            type="button"
            class="rounded-md p-1 text-slate-400 transition hover:bg-slate-800 hover:text-slate-100"
            aria-label="Close drawer"
            @click="emit('close')"
          >
            <svg class="h-4 w-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
              <path stroke-linecap="round" stroke-linejoin="round" d="M6 18 18 6M6 6l12 12" />
            </svg>
          </button>
        </header>

        <div class="min-h-0 flex-1 overflow-y-auto p-3">
          <div v-if="loading && threads.length === 0" class="space-y-2.5">
            <div
              v-for="i in 4"
              :key="i"
              class="h-20 animate-pulse rounded-lg border border-slate-800/60 bg-slate-800/25"
            ></div>
          </div>

          <div
            v-else-if="error"
            class="rounded-lg border border-rose-500/35 bg-rose-500/10 p-3 text-xs text-rose-200"
          >
            {{ error }}
          </div>

          <div
            v-else-if="groups.length === 0"
            class="flex flex-col items-center justify-center py-16 text-center"
          >
            <span class="mb-2 flex h-10 w-10 items-center justify-center rounded-full border border-emerald-500/30 bg-emerald-500/10 text-emerald-300">
              <svg class="h-5 w-5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
                <path stroke-linecap="round" stroke-linejoin="round" d="m5 13 4 4L19 7" />
              </svg>
            </span>
            <p class="text-sm font-medium text-slate-200">All caught up</p>
            <p class="mt-1 text-xs text-slate-500">No unresolved threads in this repository.</p>
          </div>

          <div v-else class="space-y-4">
            <section
              v-for="group in groups"
              :key="group.changeId"
              class="overflow-hidden rounded-lg border border-slate-800/80 bg-[#121722]"
            >
              <div class="flex items-center justify-between border-b border-slate-800/70 bg-[#161c2a] px-3 py-1.5 font-mono text-[11px]">
                <span class="font-semibold text-indigo-300">
                  change {{ shortId(group.changeId, 8) }}
                </span>
                <span class="text-slate-500">
                  {{ group.threads.length }} thread{{ group.threads.length === 1 ? '' : 's' }}
                </span>
              </div>

              <ul class="divide-y divide-slate-800/60">
                <li v-for="thread in group.threads" :key="thread.id">
                  <button
                    type="button"
                    class="flex w-full flex-col gap-1 px-3 py-2.5 text-left transition hover:bg-slate-800/45"
                    @click="emit('jump', thread)"
                  >
                    <div class="flex items-center justify-between gap-2">
                      <span class="min-w-0 truncate font-mono text-[11px] font-medium text-sky-300">
                        {{ locationLabel(thread) }}
                      </span>
                      <span class="shrink-0 text-[10px] text-slate-500">
                        {{ relativeTime(thread.updated_at || thread.created_at) }}
                      </span>
                    </div>

                    <p
                      v-if="thread.comments && thread.comments.length > 0"
                      class="line-clamp-2 text-xs text-slate-300"
                    >
                      {{ firstLine(thread.comments[0].body) }}
                    </p>

                    <div class="flex items-center gap-2 text-[10px] text-slate-500">
                      <span v-if="thread.comments && thread.comments.length > 1">
                        {{ thread.comments.length }} messages
                      </span>
                      <span
                        v-if="thread.line_snippet"
                        class="min-w-0 truncate rounded bg-[#0b0e14] px-1.5 py-0.5 font-mono text-[10px] text-slate-400"
                      >
                        {{ firstLine(thread.line_snippet) }}
                      </span>
                    </div>
                  </button>
                </li>
              </ul>
            </section>
          </div>
        </div>
      </aside>
    </div>
  </Teleport>
</template>
