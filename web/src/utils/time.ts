export function formatRelativeTime(iso: string | null | undefined): string {
  if (!iso) return ''
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return iso

  const diffMs = Date.now() - date.getTime()
  const future = diffMs < 0
  const seconds = Math.floor(Math.abs(diffMs) / 1000)

  const suffix = future ? '' : ' ago'
  const prefix = future ? 'in ' : ''

  if (seconds < 45) return future ? 'in a moment' : 'just now'
  const minutes = Math.floor(seconds / 60)
  if (minutes < 60) return `${prefix}${Math.max(1, minutes)}m${suffix}`
  const hours = Math.floor(minutes / 60)
  if (hours < 24) return `${prefix}${hours}h${suffix}`
  const days = Math.floor(hours / 24)
  if (days < 30) return `${prefix}${days}d${suffix}`
  const months = Math.floor(days / 30)
  if (months < 12) return `${prefix}${months}mo${suffix}`
  const years = Math.floor(days / 365)
  return `${prefix}${years}y${suffix}`
}

export function formatAbsoluteTime(iso: string | null | undefined): string {
  if (!iso) return ''
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return iso
  return date.toLocaleString(undefined, {
    year: 'numeric',
    month: 'short',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
  })
}
