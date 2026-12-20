import { computed, ref, watch } from 'vue'
import {
  createRepo as apiCreateRepo,
  deleteRepo as apiDeleteRepo,
  fetchRepos,
  getErrorMessage,
  updateRepo as apiUpdateRepo,
} from '../api/client'
import type { CreateRepoInput, Repository, UpdateRepoInput } from '../types'

const STORAGE_KEY = 'redpen.activeRepoId'

function readStoredRepoId(): string | null {
  try {
    return window.localStorage.getItem(STORAGE_KEY)
  } catch {
    return null
  }
}

function writeStoredRepoId(id: string | null): void {
  try {
    if (id) {
      window.localStorage.setItem(STORAGE_KEY, id)
    } else {
      window.localStorage.removeItem(STORAGE_KEY)
    }
  } catch {
    // localStorage may be unavailable (private mode / quota); ignore.
  }
}

const repos = ref<Repository[]>([])
const activeRepoId = ref<string | null>(readStoredRepoId())
const loading = ref(false)
const error = ref<string | null>(null)
let loadSequence = 0

watch(activeRepoId, (id) => {
  writeStoredRepoId(id)
})

const activeRepo = computed<Repository | null>(
  () => repos.value.find((repo) => repo.id === activeRepoId.value) ?? null,
)

const totalUnresolved = computed(() =>
  repos.value.reduce((sum, repo) => sum + (repo.unresolved_count || 0), 0),
)

function selectRepo(id: string | null): void {
  if (id !== null && !repos.value.some((repo) => repo.id === id)) return
  activeRepoId.value = id
}

async function loadRepos(): Promise<void> {
  const sequence = ++loadSequence
  loading.value = true
  error.value = null
  try {
    const list = await fetchRepos()
    if (sequence !== loadSequence) return
    repos.value = list
    if (activeRepoId.value && !list.some((repo) => repo.id === activeRepoId.value)) {
      activeRepoId.value = list.length > 0 ? list[0].id : null
    } else if (!activeRepoId.value && list.length > 0) {
      activeRepoId.value = list[0].id
    }
  } catch (err) {
    if (sequence === loadSequence) {
      error.value = getErrorMessage(err)
    }
  } finally {
    if (sequence === loadSequence) {
      loading.value = false
    }
  }
}

async function createRepo(input: CreateRepoInput): Promise<Repository> {
  const repo = await apiCreateRepo(input)
  await loadRepos()
  activeRepoId.value = repo.id
  return repo
}

async function updateRepo(id: string, input: UpdateRepoInput): Promise<Repository> {
  const updated = await apiUpdateRepo(id, input)
  const index = repos.value.findIndex((repo) => repo.id === id)
  if (index >= 0) {
    const next = repos.value.slice()
    next[index] = updated
    next.sort((a, b) => {
      const byName = a.name.localeCompare(b.name, undefined, { sensitivity: 'base' })
      return byName !== 0 ? byName : a.path.localeCompare(b.path)
    })
    repos.value = next
  } else {
    await loadRepos()
  }
  return updated
}

async function deleteRepo(id: string): Promise<void> {
  await apiDeleteRepo(id)
  const remaining = repos.value.filter((repo) => repo.id !== id)
  repos.value = remaining
  if (activeRepoId.value === id) {
    activeRepoId.value = remaining.length > 0 ? remaining[0].id : null
  }
}

export function useRepos() {
  return {
    repos,
    activeRepoId,
    activeRepo,
    totalUnresolved,
    loading,
    error,
    loadRepos,
    selectRepo,
    createRepo,
    updateRepo,
    deleteRepo,
  }
}
