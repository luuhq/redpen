export function fileAnchorId(path: string): string {
  return `diff-file-${encodeURIComponent(path)}`
}

export function threadAnchorId(threadId: string): string {
  return `thread-${threadId}`
}

export function scrollToFile(path: string): void {
  const element = document.getElementById(fileAnchorId(path))
  if (element) {
    element.scrollIntoView({ behavior: 'smooth', block: 'start' })
  }
}

export function scrollToThread(threadId: string): void {
  const element = document.getElementById(threadAnchorId(threadId))
  if (!element) return
  element.scrollIntoView({ behavior: 'smooth', block: 'center' })
  element.classList.remove('thread-flash')
  // Force a reflow so the highlight animation restarts on repeated jumps.
  void element.offsetWidth
  element.classList.add('thread-flash')
  window.setTimeout(() => {
    element.classList.remove('thread-flash')
  }, 2000)
}

export async function copyText(text: string): Promise<boolean> {
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(text)
      return true
    }
  } catch {
    // Fall through to the legacy path below.
  }
  try {
    const textarea = document.createElement('textarea')
    textarea.value = text
    textarea.setAttribute('readonly', '')
    textarea.style.position = 'fixed'
    textarea.style.opacity = '0'
    document.body.appendChild(textarea)
    textarea.select()
    const succeeded = document.execCommand('copy')
    textarea.remove()
    return succeeded
  } catch {
    return false
  }
}
