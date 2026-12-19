export function statusLetter(status: string): string {
  switch (status) {
    case 'added':
      return 'A'
    case 'modified':
      return 'M'
    case 'deleted':
      return 'D'
    case 'renamed':
      return 'R'
    case 'copied':
      return 'C'
    default:
      return status ? status.charAt(0).toUpperCase() : '?'
  }
}

export function statusBadgeClass(status: string): string {
  switch (status) {
    case 'added':
      return 'bg-emerald-500/15 text-emerald-300 ring-emerald-500/40'
    case 'modified':
      return 'bg-amber-500/15 text-amber-300 ring-amber-500/40'
    case 'deleted':
      return 'bg-rose-500/15 text-rose-300 ring-rose-500/40'
    case 'renamed':
      return 'bg-cyan-500/15 text-cyan-300 ring-cyan-500/40'
    case 'copied':
      return 'bg-violet-500/15 text-violet-300 ring-violet-500/40'
    default:
      return 'bg-zinc-500/15 text-zinc-300 ring-zinc-500/40'
  }
}

export function statusLabel(status: string): string {
  switch (status) {
    case 'added':
      return 'Added'
    case 'modified':
      return 'Modified'
    case 'deleted':
      return 'Deleted'
    case 'renamed':
      return 'Renamed'
    case 'copied':
      return 'Copied'
    default:
      return status || 'Changed'
  }
}
