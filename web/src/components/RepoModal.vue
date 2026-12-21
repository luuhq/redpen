<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { getErrorMessage } from '../api/client'
import { useRepos } from '../composables/useRepos'
import type { Repository } from '../types'

const props = defineProps<{
  open: boolean
  repo?: Repository | null
}>()

const emit = defineEmits<{
  close: []
  saved: [repo: Repository]
}>()

const { createRepo, updateRepo } = useRepos()

const path = ref('')
const name = ref('')
const defaultRevset = ref('')
const submitting = ref(false)
const error = ref<string | null>(null)
const pathInput = ref<HTMLInputElement | null>(null)

const isEdit = computed(() => Boolean(props.repo))
const title = computed(() =>
  isEdit.value ? 'Edit Jujutsu Repository' : 'Add Jujutsu Workspace',
)
const subtitle = computed(() =>
  isEdit.value
    ? 'Update the registered workspace details. Editing the path revalidates it on the server; review comments are shared across registered workspaces of the same jj repository.'
    : 'Register a jj workspace or main repository checkout that exists on the Redpen server. Comments are shared across registered workspaces of the same jj repository.',
)
const submitLabel = computed(() =>
  submitting.value
    ? isEdit.value
      ? 'Saving...'
      : 'Validating...'
    : isEdit.value
      ? 'Save Changes'
      : 'Add Repository',
)

function resetForm(): void {
  path.value = ''
  name.value = ''
  defaultRevset.value = ''
  error.value = null
}

function close(): void {
  if (submitting.value) return
  error.value = null
  emit('close')
}

async function handleSubmit(): Promise<void> {
  if (submitting.value) return
  error.value = null
  const trimmedPath = path.value.trim()
  if (!trimmedPath) {
    error.value = 'Repository path is required. Enter the absolute path to a JJ repository on the server.'
    return
  }
  if (!trimmedPath.startsWith('/')) {
    error.value = 'Enter an absolute server-side path, for example /home/luu/repos/myproj.'
    return
  }
  const trimmedName = name.value.trim()
  if (isEdit.value && !trimmedName) {
    error.value = 'Display name is required.'
    return
  }
  submitting.value = true
  try {
    if (props.repo) {
      const updated = await updateRepo(props.repo.id, {
        path: trimmedPath,
        name: trimmedName,
        default_revset: defaultRevset.value.trim(),
      })
      resetForm()
      emit('saved', updated)
    } else {
      const created = await createRepo({
        path: trimmedPath,
        name: trimmedName || undefined,
        default_revset: defaultRevset.value.trim(),
      })
      resetForm()
      emit('saved', created)
    }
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
    if (!isOpen) return
    if (props.repo) {
      path.value = props.repo.path
      name.value = props.repo.name
      defaultRevset.value = props.repo.default_revset
      error.value = null
    } else {
      resetForm()
    }
    void nextTick(() => pathInput.value?.focus())
  },
  { immediate: true },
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
        v-if="open"
        class="fixed inset-0 z-50 flex items-center justify-center bg-black/65 p-4 backdrop-blur-[2px]"
        @click.self="close"
      >
        <div
          class="w-full max-w-lg rounded-xl border border-zinc-700/80 bg-zinc-950 shadow-2xl shadow-black/60"
          role="dialog"
          aria-modal="true"
          aria-labelledby="repo-modal-title"
        >
          <div class="flex items-start justify-between gap-3 border-b border-zinc-800 px-5 py-4">
            <div>
              <h2 id="repo-modal-title" class="text-base font-semibold text-zinc-100">
                {{ title }}
              </h2>
              <p class="mt-1 text-xs text-zinc-500">
                {{ subtitle }}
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

          <form class="space-y-4 px-5 py-4" @submit.prevent="handleSubmit">
            <div>
              <label for="repo-path" class="mb-1.5 block text-xs font-medium text-zinc-300">
                Workspace / repository path <span class="text-rose-400">*</span>
              </label>
              <input
                id="repo-path"
                ref="pathInput"
                v-model="path"
                type="text"
                required
                spellcheck="false"
                autocomplete="off"
                placeholder="/home/luu/repos/myproj"
                class="block w-full rounded-md border border-zinc-700 bg-zinc-900 px-3 py-2 font-mono text-sm text-zinc-100 placeholder:text-zinc-600 focus:border-red-500/70 focus:outline-none focus:ring-1 focus:ring-red-500/40"
                :disabled="submitting"
              />
              <p class="mt-1 text-[11px] text-zinc-500">
                Absolute path to a jj workspace root on the server (main checkout or linked workspace). The directory must contain a <code class="font-mono text-zinc-400">.jj</code> directory.
              </p>
              <p
                v-if="isEdit && repo?.shared_repo_path"
                class="mt-1 break-all font-mono text-[10px] text-zinc-600"
                :title="'Shared jj repository storage path'"
              >
                shared repo: {{ repo.shared_repo_path }}
              </p>
            </div>

            <div>
              <label for="repo-name" class="mb-1.5 block text-xs font-medium text-zinc-300">
                Display name
                <span v-if="isEdit" class="text-rose-400">*</span>
                <span v-else class="font-normal text-zinc-500">(optional)</span>
              </label>
              <input
                id="repo-name"
                v-model="name"
                type="text"
                :required="isEdit"
                autocomplete="off"
                :placeholder="
                  isEdit ? 'Repository display name' : 'Defaults to the repository directory name'
                "
                class="block w-full rounded-md border border-zinc-700 bg-zinc-900 px-3 py-2 text-sm text-zinc-100 placeholder:text-zinc-600 focus:border-red-500/70 focus:outline-none focus:ring-1 focus:ring-red-500/40"
                :disabled="submitting"
              />
            </div>

            <div>
              <label for="repo-revset" class="mb-1.5 block text-xs font-medium text-zinc-300">
                Default revset
                <span class="font-normal text-zinc-500">(optional)</span>
              </label>
              <input
                id="repo-revset"
                v-model="defaultRevset"
                type="text"
                spellcheck="false"
                autocomplete="off"
                placeholder="ancestors(@, 50) | heads(all())"
                class="block w-full rounded-md border border-zinc-700 bg-zinc-900 px-3 py-2 font-mono text-sm text-zinc-100 placeholder:text-zinc-600 focus:border-red-500/70 focus:outline-none focus:ring-1 focus:ring-red-500/40"
                :disabled="submitting"
              />
              <p class="mt-1 text-[11px] text-zinc-500">
                Revset used when no filter is applied in the commit list.
              </p>
            </div>

            <div
              v-if="error"
              class="flex items-start gap-2 rounded-lg border border-rose-500/40 bg-rose-500/10 px-3 py-2.5 text-xs text-rose-200"
              role="alert"
            >
              <svg
                class="mt-0.5 h-4 w-4 shrink-0 text-rose-400"
                viewBox="0 0 20 20"
                fill="currentColor"
                aria-hidden="true"
              >
                <path
                  fill-rule="evenodd"
                  d="M18 10a8 8 0 11-16 0 8 8 0 0116 0zm-8-4a.75.75 0 01.75.75v3.5a.75.75 0 01-1.5 0v-3.5A.75.75 0 0110 6zm0 8a1 1 0 100-2 1 1 0 000 2z"
                  clip-rule="evenodd"
                />
              </svg>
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
                type="submit"
                class="inline-flex items-center gap-1.5 rounded-md bg-red-600 px-3.5 py-1.5 text-xs font-semibold text-white transition-colors hover:bg-red-500 disabled:cursor-not-allowed disabled:opacity-50"
                :disabled="submitting"
              >
                <svg
                  v-if="submitting"
                  class="h-3.5 w-3.5 animate-spin"
                  viewBox="0 0 24 24"
                  fill="none"
                  aria-hidden="true"
                >
                  <circle class="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" stroke-width="4" />
                  <path class="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8v4a4 4 0 00-4 4H4z" />
                </svg>
                {{ submitLabel }}
              </button>
            </div>
          </form>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>
