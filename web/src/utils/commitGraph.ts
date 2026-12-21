import type { Commit } from '../types'

export interface CommitGraphEdge {
  from: number
  to: number
}

export interface CommitGraphRow {
  commitId: string
  nodeLane: number
  laneCount: number
  /** Edges entering the node from the top of the row. */
  incoming: CommitGraphEdge[]
  /** Edges leaving the node toward parents at the bottom of the row. */
  outgoing: CommitGraphEdge[]
  /** Lanes that pass straight through this row without touching its node. */
  through: number[]
}

export interface CommitGraph {
  rows: CommitGraphRow[]
  maxLanes: number
}

/**
 * Builds lane assignments and connectors for a jj log ordered with children
 * before parents. Each lane tracks the next commit ID expected on that lane,
 * so branches start new lanes and merged parent lines join existing ones.
 */
export function buildCommitGraph(commits: Commit[]): CommitGraph {
  const knownIds = new Set(commits.map((commit) => commit.commit_id))
  const rows: CommitGraphRow[] = []
  let slots: (string | null)[] = []
  let maxLanes = 1

  for (const commit of commits) {
    const before = slots.slice()
    const matchedLanes: number[] = []
    for (let i = 0; i < before.length; i += 1) {
      if (before[i] === commit.commit_id) matchedLanes.push(i)
    }

    let nodeLane: number
    if (matchedLanes.length > 0) {
      nodeLane = matchedLanes[0]
    } else {
      const freeLane = before.indexOf(null)
      if (freeLane >= 0) {
        nodeLane = freeLane
      } else {
        nodeLane = before.length
        before.push(null)
      }
    }
    while (slots.length <= nodeLane) slots.push(null)

    // Consume the expected commit on every lane that was waiting for it.
    for (const lane of matchedLanes) {
      slots[lane] = null
    }

    const through: number[] = []
    for (let i = 0; i < before.length; i += 1) {
      if (before[i] !== null && !matchedLanes.includes(i)) {
        through.push(i)
      }
    }

    const incoming: CommitGraphEdge[] = matchedLanes.map((from) => ({
      from,
      to: nodeLane,
    }))

    const parentIds: string[] = []
    const seenParents = new Set<string>()
    for (const parent of commit.parents ?? []) {
      if (!parent || !knownIds.has(parent) || seenParents.has(parent)) continue
      seenParents.add(parent)
      parentIds.push(parent)
    }

    const outgoing: CommitGraphEdge[] = []
    parentIds.forEach((parentId, parentIndex) => {
      let targetLane = slots.findIndex((slot) => slot === parentId)
      if (targetLane < 0) {
        if (parentIndex === 0 && slots[nodeLane] === null) {
          targetLane = nodeLane
        } else {
          const freeLane = slots.indexOf(null)
          if (freeLane >= 0) {
            targetLane = freeLane
          } else {
            targetLane = slots.length
            slots.push(null)
          }
        }
        slots[targetLane] = parentId
      }
      outgoing.push({ from: nodeLane, to: targetLane })
    })

    while (slots.length > 0 && slots[slots.length - 1] === null) {
      slots.pop()
    }

    const laneCount = Math.max(before.length, slots.length, nodeLane + 1, 1)
    maxLanes = Math.max(maxLanes, laneCount)
    rows.push({
      commitId: commit.commit_id,
      nodeLane,
      laneCount,
      incoming,
      outgoing,
      through,
    })
  }

  return { rows, maxLanes }
}
