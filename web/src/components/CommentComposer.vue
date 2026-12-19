<script setup lang="ts">
import { computed, nextTick, onMounted, ref } from 'vue'

const props = withDefaults(
  defineProps<{
    placeholder?: string
    submitLabel?: string
    cancelLabel?: string
    autofocus?: boolean
    loading?: boolean
    initialBody?: string
  }>(),
  {
    placeholder: 'Write a comment... (Markdown supported)',
    submitLabel: 'Comment',
    cancelLabel: 'Cancel',
    autofocus: false,
    loading: false,
    initialBody: '',
  },
)

const emit = defineEmits<{
  submit: [body: string]
  cancel: []
}>()

const body = ref(props.initialBody)
const textarea = ref<HTMLTextAreaElement | null>(null)
const canSubmit = computed(() => body.value.trim().length > 0 && !props.loading)

function resizeTextarea(): void {
  const element = textarea.value
  if (!element) return
  element.style.height = 'auto'
  element.style.height = `${Math.min(element.scrollHeight, 320)}px`
}

function submit(): void {
  if (!canSubmit.value) return
  emit('submit', body.value.trim())
}

function onKeydown(event: KeyboardEvent): void {
  if ((event.metaKey || event.ctrlKey) && event.key === 'Enter') {
    event.preventDefault()
    submit()
  } else if (event.key === 'Escape') {
    event.preventDefault()
    emit('cancel')
  }
}

onMounted(() => {
  if (props.autofocus) {
    void nextTick(() => {
      textarea.value?.focus()
      resizeTextarea()
    })
  }
})
</script>

<template>
  <div class="rounded-lg border border-zinc-700/90 bg-zinc-900/80 p-2.5 shadow-inner">
    <textarea
      ref="textarea"
      v-model="body"
      rows="3"
      :placeholder="placeholder"
      class="block w-full resize-none rounded-md border border-zinc-700/70 bg-zinc-950/80 px-3 py-2 font-sans text-sm text-zinc-100 placeholder:text-zinc-600 focus:border-red-500/70 focus:outline-none focus:ring-1 focus:ring-red-500/40"
      @input="resizeTextarea"
      @keydown="onKeydown"
    ></textarea>
    <div class="mt-2 flex items-center justify-between gap-2">
      <span class="hidden text-[11px] text-zinc-500 sm:inline">
        Markdown supported · Ctrl+Enter to submit
      </span>
      <div class="ml-auto flex items-center gap-1.5">
        <button
          type="button"
          class="rounded-md px-2.5 py-1.5 text-xs font-medium text-zinc-400 transition-colors hover:bg-zinc-800 hover:text-zinc-200"
          :disabled="loading"
          @click="emit('cancel')"
        >
          {{ cancelLabel }}
        </button>
        <button
          type="button"
          class="inline-flex items-center gap-1.5 rounded-md bg-red-600 px-3 py-1.5 text-xs font-semibold text-white transition-colors hover:bg-red-500 disabled:cursor-not-allowed disabled:opacity-50"
          :disabled="!canSubmit"
          @click="submit"
        >
          <svg
            v-if="loading"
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
          {{ loading ? 'Saving...' : submitLabel }}
        </button>
      </div>
    </div>
  </div>
</template>
