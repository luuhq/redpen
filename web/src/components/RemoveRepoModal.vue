<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { getErrorMessage } from '../api/client'
import { useRepos } from '../composables/useRepos'
import type { Repository } from '../types'

const props = defineProps<{
  open: boolean
  repo?: Repository | null
}>()

const emit = defineEmits<{
  close: []
  removed: [repoId: string]
}>()

const { deleteRepo } = useRepos()

const submitting = ref(false)
const error = ref<string | null>(null)

const title = computed(() =>
  props.repo ? `Remove ${props.repo.name}` : 'Remove Repository',
)

function close(): void {
  if (submitting.value) return
  error.value = null
  emit('close')
}

async function confirmRemove(): Promise<void> {
  if (submitting.value || !props.repo) return
  error.value = null
  submitting.value = true
  try {
    const repoId = props.repo.id
    await deleteRepo(repoId)
    emit('removed', repoId)
  } catch (err) {
    error.value = getErrorMessage(err)
  } finally {
    submitting.value = false
  }
}

function onGlobalKeydown(event: KeyboardEvent): void {
  if (event.key === 'Escape' && props.open && !submitting.value) {
    close()
  }
}

watch(
  () => [props.open, props.repo?.id ?? null] as const,
  ([isOpen]) => {
    if (isOpen) {
      error.value = null
    }
  },
)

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
      enter-active-class="transition-opacity duration-150 ease-out"
      enter-from-class="opacity-0"
      enter-to-class="opacity-100"
      leave-active-class="transition-opacity duration-100 ease-in"
      leave-from-class="opacity-100"
      leave-to-class="opacity-0"
    >
      <div
        v-if="open && repo"
        class="fixed inset-0 z-50 flex items-center justify-center bg-black/65 p-4 backdrop-blur-[2px]"
        @click.self="close"
      >
        <div
          class="w-full max-w-md rounded-xl border border-zinc-700/80 bg-zinc-950 shadow-2xl shadow-black/60"
          role="dialog"
          aria-modal="true"
          aria-labelledby="remove-repo-title"
        >
          <div class="flex items-start justify-between gap-3 border-b border-zinc-800 px-5 py-4">
            <div>
              <h2 id="remove-repo-title" class="text-base font-semibold text-zinc-100">
                {{ title }}
              </h2>
              <p class="mt-1 text-xs text-zinc-500">
                Unregister this jj workspace from Redpen.
              </p>
            </div>
            <button
              type="button"
              class="rounded-md p-1 text-zinc-500 transition-colors hover:bg-zinc-800 hover:text-zinc-200 disabled:opacity-50"
              :disabled="submitting"
              aria-label="Close"
              @click="close"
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

          <div class="space-y-4 px-5 py-4">
            <div class="rounded-lg border border-zinc-800 bg-zinc-900/60 px-3 py-2.5">
              <p class="font-mono text-sm font-medium text-zinc-100">{{ repo.name }}</p>
              <p class="mt-0.5 break-all font-mono text-[11px] text-zinc-500">
                {{ repo.path }}
              </p>
              <p
                v-if="repo.unresolved_count > 0"
                class="mt-2 inline-flex items-center rounded-full bg-rose-500/20 px-2 py-0.5 text-[10px] font-semibold text-rose-300 ring-1 ring-inset ring-rose-500/40"
              >
                {{ repo.unresolved_count }} unresolved
                {{ repo.unresolved_count === 1 ? 'comment' : 'comments' }}
              </p>
            </div>

            <div class="rounded-lg border border-rose-500/30 bg-rose-500/10 px-3 py-2.5 text-xs text-rose-200">
              <p class="font-medium text-rose-100">This permanently deletes Redpen data.</p>
              <ul class="mt-1.5 list-disc space-y-1 pl-4 text-rose-200/90">
                <li>
                  Review threads and comments are shared by all registered workspaces of the same jj
                  repository and are deleted only when the last registered workspace is removed.
                </li>
                <li>This workspace will disappear from the switcher and from path-based MCP matching.</li>
                <li>
                  Files and Jujutsu history on disk are <strong>not</strong> deleted or modified.
                </li>
              </ul>
            </div>

            <div
              v-if="error"
              class="flex items-start gap-2 rounded-lg border border-rose-500/40 bg-rose-500/10 px-3 py-2.5 text-xs text-rose-200"
              role="alert"
            >
              <span class="min-w-0 break-words">{{ error }}</span>
            </div>

            <div class="flex items-center justify-end gap-2 border-t border-zinc-800 pt-4">
              <button
                type="button"
                class="rounded-md px-3 py-1.5 text-xs font-medium text-zinc-400 transition-colors hover:bg-zinc-800 hover:text-zinc-200 disabled:opacity-50"
                :disabled="submitting"
                @click="close"
              >
                Cancel
              </button>
              <button
                type="button"
                class="inline-flex items-center gap-1.5 rounded-md bg-rose-600 px-3.5 py-1.5 text-xs font-semibold text-white transition-colors hover:bg-rose-500 disabled:cursor-not-allowed disabled:opacity-50"
                :disabled="submitting"
                @click="confirmRemove"
              >
                <svg
                  v-if="submitting"
                  class="h-3.5 w-3.5 animate-spin"
                  viewBox="0 0 24 24"
                  fill="none"
                  aria-hidden="true"
                >
                  <circle class="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" stroke-width="4" />
                  <path
                    class="opacity-75"
                    fill="currentColor"
                    d="M4 12a8 8 0 018-8v4a4 4 0 00-4 4H4z"
                  />
                </svg>
                {{ submitting ? 'Removing...' : 'Remove Repository' }}
              </button>
            </div>
          </div>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>
