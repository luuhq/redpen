<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'
import { useEvents } from '../composables/useEvents'
import { useRepos } from '../composables/useRepos'
import type { Repository } from '../types'

defineProps<{
  unresolvedCount: number
  drawerOpen: boolean
  sidebarOpen: boolean
  refreshing?: boolean
  fetching?: boolean
}>()

const emit = defineEmits<{
  'toggle-drawer': []
  'toggle-sidebar': []
  'open-add-repo': []
  'edit-repo': [repo: Repository]
  'remove-repo': [repo: Repository]
  refresh: []
  fetch: []
}>()

const { repos, activeRepo, activeRepoId, selectRepo } = useRepos()
const { connected, reconnecting } = useEvents()

const dropdownOpen = ref(false)
const dropdownRef = ref<HTMLElement | null>(null)

function toggleDropdown(): void {
  dropdownOpen.value = !dropdownOpen.value
}

function chooseRepo(id: string): void {
  selectRepo(id)
  dropdownOpen.value = false
}

function editRepo(repo: Repository): void {
  dropdownOpen.value = false
  emit('edit-repo', repo)
}

function removeRepo(repo: Repository): void {
  dropdownOpen.value = false
  emit('remove-repo', repo)
}

function onDocumentClick(event: MouseEvent): void {
  if (!dropdownOpen.value) return
  const target = event.target
  if (target instanceof Node && dropdownRef.value && !dropdownRef.value.contains(target)) {
    dropdownOpen.value = false
  }
}

function onDocumentKeydown(event: KeyboardEvent): void {
  if (event.key === 'Escape') {
    dropdownOpen.value = false
  }
}

onMounted(() => {
  document.addEventListener('click', onDocumentClick)
  document.addEventListener('keydown', onDocumentKeydown)
})

onUnmounted(() => {
  document.removeEventListener('click', onDocumentClick)
  document.removeEventListener('keydown', onDocumentKeydown)
})
</script>

<template>
  <header
    class="relative z-40 flex h-14 shrink-0 items-center gap-2 border-b border-zinc-800 bg-zinc-950/95 px-3 backdrop-blur sm:gap-3 sm:px-4"
  >
    <div class="flex shrink-0 items-center gap-2">
      <img
        src="/redpen-icon.png"
        alt=""
        aria-hidden="true"
        class="h-7 w-7 rounded-md shadow-sm shadow-red-950/40"
      />
      <span class="text-base font-semibold tracking-tight text-zinc-100">Redpen</span>
    </div>

    <div class="mx-1 hidden h-6 w-px bg-zinc-800 sm:block"></div>

    <!-- Repository switcher dropdown -->
    <div ref="dropdownRef" class="relative min-w-0">
      <button
        type="button"
        class="flex max-w-[13rem] items-center gap-2 rounded-md border border-zinc-800 bg-zinc-900/80 px-2.5 py-1.5 text-left text-xs font-medium text-zinc-200 transition-colors hover:border-zinc-700 hover:bg-zinc-900 sm:max-w-[18rem]"
        :aria-expanded="dropdownOpen"
        aria-haspopup="listbox"
        @click="toggleDropdown"
      >
        <span class="flex min-w-0 items-center gap-1.5">
          <span
            v-if="activeRepo && !activeRepo.exists"
            class="h-1.5 w-1.5 shrink-0 rounded-full bg-amber-400"
            title="Repository path is missing on the server"
          ></span>
          <span class="truncate font-mono">
            {{ activeRepo ? activeRepo.name : 'No repository' }}
          </span>
          <span
            v-if="activeRepo?.workspace_name"
            class="hidden shrink-0 rounded bg-zinc-800 px-1 py-0.5 font-mono text-[10px] text-zinc-400 sm:inline"
            :title="`jj workspace: ${activeRepo.workspace_name}`"
          >
            {{ activeRepo.workspace_name }}
          </span>
        </span>
        <span
          v-if="activeRepo && activeRepo.unresolved_count > 0"
          class="inline-flex shrink-0 items-center rounded-full bg-rose-500/20 px-1.5 py-0.5 text-[10px] font-semibold leading-none text-rose-300 ring-1 ring-inset ring-rose-500/40"
          :title="`${activeRepo.unresolved_count} unresolved comments`"
        >
          {{ activeRepo.unresolved_count }}
        </span>
        <svg
          class="h-3.5 w-3.5 shrink-0 text-zinc-500 transition-transform"
          :class="{ 'rotate-180': dropdownOpen }"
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

      <div
        v-if="dropdownOpen"
        class="absolute left-0 mt-1.5 w-80 max-w-[calc(100vw-1.5rem)] overflow-hidden rounded-lg border border-zinc-700/80 bg-zinc-900 shadow-2xl shadow-black/50"
        role="listbox"
      >
        <div
          v-if="repos.length === 0"
          class="px-3 py-4 text-xs text-zinc-500"
        >
          No repositories registered yet.
        </div>
        <div v-else class="max-h-80 overflow-y-auto py-1">
          <div
            v-for="repo in repos"
            :key="repo.id"
            class="flex items-center gap-0.5 px-1.5 transition-colors hover:bg-zinc-800/80"
            :class="repo.id === activeRepoId ? 'bg-zinc-800/60' : ''"
          >
            <button
              type="button"
              role="option"
              :aria-selected="repo.id === activeRepoId"
              class="flex min-w-0 flex-1 items-center gap-2 rounded px-1.5 py-2 text-left"
              @click="chooseRepo(repo.id)"
            >
              <span class="min-w-0 flex-1">
                <span class="flex items-center gap-1.5">
                  <span class="truncate font-mono text-xs font-medium text-zinc-100">
                    {{ repo.name }}
                  </span>
                  <span
                    v-if="repo.workspace_name"
                    class="rounded bg-zinc-800 px-1 py-0.5 font-mono text-[10px] font-medium text-zinc-400"
                    :title="`jj workspace: ${repo.workspace_name}`"
                  >
                    {{ repo.workspace_name }}
                  </span>
                  <span
                    v-if="!repo.exists"
                    class="rounded bg-amber-500/15 px-1 py-0.5 text-[10px] font-medium text-amber-300"
                    title="Path missing on server"
                  >
                    missing
                  </span>
                </span>
                <span class="mt-0.5 block truncate text-[11px] text-zinc-500" :title="repo.path">
                  {{ repo.path }}
                </span>
              </span>
              <span
                v-if="repo.unresolved_count > 0"
                class="inline-flex shrink-0 items-center rounded-full bg-rose-500/20 px-1.5 py-0.5 text-[10px] font-semibold leading-none text-rose-300 ring-1 ring-inset ring-rose-500/40"
              >
                {{ repo.unresolved_count }}
              </span>
              <svg
                v-if="repo.id === activeRepoId"
                class="h-4 w-4 shrink-0 text-red-400"
                viewBox="0 0 20 20"
                fill="currentColor"
                aria-hidden="true"
              >
                <path
                  fill-rule="evenodd"
                  d="M16.704 5.29a1 1 0 010 1.42l-7.5 7.5a1 1 0 01-1.42 0l-3.5-3.5a1 1 0 111.42-1.42l2.79 2.79 6.79-6.79a1 1 0 011.42 0z"
                  clip-rule="evenodd"
                />
              </svg>
            </button>
            <button
              type="button"
              class="shrink-0 rounded p-1.5 text-zinc-500 transition-colors hover:bg-zinc-700 hover:text-zinc-100"
              title="Edit repository"
              :aria-label="`Edit repository ${repo.name}`"
              @click.stop="editRepo(repo)"
            >
              <svg class="h-3.5 w-3.5" viewBox="0 0 20 20" fill="currentColor" aria-hidden="true">
                <path
                  d="M13.586 3.586a2 2 0 112.828 2.828l-.793.793-2.828-2.828.793-.793zM11.379 5.793L3 14.172V17h2.828l8.38-8.379-2.83-2.828z"
                />
              </svg>
            </button>
            <button
              type="button"
              class="shrink-0 rounded p-1.5 text-zinc-500 transition-colors hover:bg-rose-500/15 hover:text-rose-300"
              title="Remove repository"
              :aria-label="`Remove repository ${repo.name}`"
              @click.stop="removeRepo(repo)"
            >
              <svg class="h-3.5 w-3.5" viewBox="0 0 20 20" fill="currentColor" aria-hidden="true">
                <path
                  fill-rule="evenodd"
                  d="M8.75 1A2.75 2.75 0 006 3.75v.443c-.795.077-1.584.176-2.365.298a.75.75 0 10.23 1.482l.149-.022.841 10.518A2.75 2.75 0 007.596 19h4.807a2.75 2.75 0 002.742-2.53l.841-10.52.149.023a.75.75 0 00.23-1.482A41.03 41.03 0 0014 4.193V3.75A2.75 2.75 0 0011.25 1h-2.5zM10 4c.84 0 1.673.025 2.5.075V3.75c0-.69-.56-1.25-1.25-1.25h-2.5c-.69 0-1.25.56-1.25 1.25v.325C8.327 4.025 9.16 4 10 4zM8.58 7.72a.75.75 0 00-1.5.06l.3 7.5a.75.75 0 101.5-.06l-.3-7.5zm4.34.06a.75.75 0 10-1.5-.06l-.3 7.5a.75.75 0 101.5.06l.3-7.5z"
                  clip-rule="evenodd"
                />
              </svg>
            </button>
          </div>
        </div>
      </div>
    </div>

    <div class="ml-auto flex items-center gap-1.5 sm:gap-2">
      <!-- Live SSE status indicator -->
      <span
        class="hidden items-center gap-1.5 rounded-md px-1.5 py-1 text-[11px] text-zinc-500 sm:inline-flex"
        :title="
          connected
            ? 'Live updates connected'
            : reconnecting
              ? 'Live updates reconnecting...'
              : 'Live updates disconnected'
        "
      >
        <span
          class="h-1.5 w-1.5 rounded-full"
          :class="
            connected
              ? 'bg-emerald-400 shadow-[0_0_6px_rgba(52,211,153,0.7)]'
              : reconnecting
                ? 'animate-pulse bg-amber-400'
                : 'bg-zinc-600'
          "
        ></span>
        <span class="hidden lg:inline">{{ connected ? 'Live' : reconnecting ? 'Reconnecting' : 'Offline' }}</span>
      </span>

      <button
        type="button"
        class="inline-flex items-center gap-1.5 rounded-md border border-zinc-700/80 bg-zinc-900 px-2.5 py-1.5 text-xs font-medium text-zinc-200 transition-colors hover:border-zinc-600 hover:bg-zinc-800"
        @click="emit('open-add-repo')"
      >
        <svg class="h-3.5 w-3.5" viewBox="0 0 20 20" fill="currentColor" aria-hidden="true">
          <path
            fill-rule="evenodd"
            d="M10 3a1 1 0 011 1v5h5a1 1 0 110 2h-5v5a1 1 0 11-2 0v-5H4a1 1 0 110-2h5V4a1 1 0 011-1z"
            clip-rule="evenodd"
          />
        </svg>
        <span class="hidden sm:inline">Add Repo</span>
        <span class="sm:hidden">Add</span>
      </button>

      <button
        type="button"
        class="inline-flex items-center gap-1.5 rounded-md border px-2.5 py-1.5 text-xs font-medium transition-colors"
        :class="
          drawerOpen
            ? 'border-rose-500/50 bg-rose-500/15 text-rose-200'
            : 'border-zinc-700/80 bg-zinc-900 text-zinc-200 hover:border-zinc-600 hover:bg-zinc-800'
        "
        :aria-expanded="drawerOpen"
        @click="emit('toggle-drawer')"
      >
        <svg class="h-3.5 w-3.5" viewBox="0 0 20 20" fill="currentColor" aria-hidden="true">
          <path
            fill-rule="evenodd"
            d="M18 10a8 8 0 11-16 0 8 8 0 0116 0zM8.5 8.5a1.5 1.5 0 113 0 1.5 1.5 0 01-3 0zm1.5 3.25a.75.75 0 01.75.75v1.75a.75.75 0 01-1.5 0V12.5a.75.75 0 01.75-.75z"
            clip-rule="evenodd"
          />
        </svg>
        <span>
          Unresolved
          <span
            class="ml-0.5 inline-flex min-w-4 items-center justify-center rounded-full px-1 py-0.5 text-[10px] font-semibold leading-none"
            :class="
              unresolvedCount > 0
                ? 'bg-rose-500/25 text-rose-200'
                : 'bg-zinc-800 text-zinc-400'
            "
          >
            {{ unresolvedCount }}
          </span>
        </span>
      </button>

      <button
        type="button"
        class="inline-flex items-center gap-1.5 rounded-md border border-zinc-700/80 bg-zinc-900 px-2.5 py-1.5 text-xs font-medium text-zinc-200 transition-colors hover:border-zinc-600 hover:bg-zinc-800 disabled:cursor-wait disabled:opacity-60"
        :disabled="fetching || !activeRepoId"
        title="Fetch from Git remotes"
        @click="emit('fetch')"
      >
        <svg
          class="h-3.5 w-3.5"
          :class="{ 'animate-bounce': fetching }"
          viewBox="0 0 20 20"
          fill="currentColor"
          aria-hidden="true"
        >
          <path
            fill-rule="evenodd"
            d="M2.75 10a.75.75 0 01.75.75v4.5c0 .138.112.25.25.25h12.5a.25.25 0 00.25-.25v-4.5a.75.75 0 011.5 0v4.5A1.75 1.75 0 0116.25 17H3.75A1.75 1.75 0 012 15.25v-4.5a.75.75 0 01.75-.75zm7.25-8a.75.75 0 011.5 0v8.19l2.47-2.47a.75.75 0 111.06 1.06l-3.75 3.75a.75.75 0 01-1.06 0L6.72 8.78a.75.75 0 011.06-1.06L10.25 10.19V2z"
            clip-rule="evenodd"
          />
        </svg>
        <span class="hidden sm:inline">{{ fetching ? 'Fetching...' : 'Fetch' }}</span>
      </button>

      <button
        type="button"
        class="inline-flex items-center gap-1.5 rounded-md border border-zinc-700/80 bg-zinc-900 px-2.5 py-1.5 text-xs font-medium text-zinc-200 transition-colors hover:border-zinc-600 hover:bg-zinc-800 disabled:cursor-wait disabled:opacity-60"
        :disabled="refreshing"
        title="Refresh commits, diffs, and threads"
        @click="emit('refresh')"
      >
        <svg
          class="h-3.5 w-3.5"
          :class="{ 'animate-spin': refreshing }"
          viewBox="0 0 20 20"
          fill="currentColor"
          aria-hidden="true"
        >
          <path
            fill-rule="evenodd"
            d="M4 2a1 1 0 011 1v2.101a7.002 7.002 0 0111.601 2.566 1 1 0 11-1.885.666A5.002 5.002 0 005.999 7H9a1 1 0 010 2H4a1 1 0 01-1-1V3a1 1 0 011-1zm.008 9.057a1 1 0 011.276.61A5.002 5.002 0 0014.001 13H11a1 1 0 110-2h5a1 1 0 011 1v5a1 1 0 11-2 0v-2.101a7.002 7.002 0 01-11.601-2.566 1 1 0 01.61-1.276z"
            clip-rule="evenodd"
          />
        </svg>
        <span class="hidden sm:inline">{{ refreshing ? 'Refreshing...' : 'Refresh' }}</span>
      </button>

      <button
        type="button"
        class="rounded-md border p-1.5 transition-colors"
        :class="
          sidebarOpen
            ? 'border-zinc-700/80 bg-zinc-900 text-zinc-200 hover:border-zinc-600 hover:bg-zinc-800'
            : 'border-zinc-800 bg-zinc-950 text-zinc-500 hover:border-zinc-700 hover:bg-zinc-900 hover:text-zinc-300'
        "
        :aria-expanded="sidebarOpen"
        :title="sidebarOpen ? 'Hide commit sidebar' : 'Show commit sidebar'"
        :aria-label="sidebarOpen ? 'Hide commit sidebar' : 'Show commit sidebar'"
        @click="emit('toggle-sidebar')"
      >
        <svg
          class="h-4 w-4"
          viewBox="0 0 20 20"
          fill="none"
          stroke="currentColor"
          stroke-width="1.5"
          aria-hidden="true"
        >
          <rect x="3" y="3.5" width="14" height="13" rx="2" />
          <path d="M8 3.5v13" />
        </svg>
      </button>
    </div>
  </header>
</template>
