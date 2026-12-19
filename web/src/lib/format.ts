import DOMPurify from 'dompurify'
import { marked } from 'marked'
import hljs from 'highlight.js'

export function relativeTime(iso: string | undefined | null): string {
  if (!iso) return ''
  const date = new Date(iso)
  const time = date.getTime()
  if (Number.isNaN(time)) return iso

  const diffSeconds = Math.round((Date.now() - time) / 1000)
  const abs = Math.abs(diffSeconds)
  const suffix = diffSeconds >= 0 ? 'ago' : 'from now'

  if (abs < 10) return 'just now'
  if (abs < 60) return `${abs}s ${suffix}`
  const minutes = Math.round(abs / 60)
  if (minutes < 60) return `${minutes}m ${suffix}`
  const hours = Math.round(minutes / 60)
  if (hours < 24) return `${hours}h ${suffix}`
  const days = Math.round(hours / 24)
  if (days < 30) return `${days}d ${suffix}`
  const months = Math.round(days / 30)
  if (months < 12) return `${months}mo ${suffix}`
  const years = Math.round(months / 12)
  return `${years}y ${suffix}`
}

export function formatDateTime(iso: string | undefined | null): string {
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

export function shortId(id: string | undefined | null, length = 8): string {
  if (!id) return ''
  return id.slice(0, length)
}

export function firstLine(text: string | undefined | null): string {
  if (!text) return ''
  const trimmed = text.trim()
  if (!trimmed) return ''
  return trimmed.split(/\r?\n/, 1)[0]
}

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
      return status ? status[0].toUpperCase() : '?'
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

export function statusBadgeClasses(status: string): string {
  switch (status) {
    case 'added':
      return 'bg-emerald-500/15 text-emerald-300 border-emerald-500/30'
    case 'modified':
      return 'bg-sky-500/15 text-sky-300 border-sky-500/30'
    case 'deleted':
      return 'bg-rose-500/15 text-rose-300 border-rose-500/30'
    case 'renamed':
      return 'bg-violet-500/15 text-violet-300 border-violet-500/30'
    case 'copied':
      return 'bg-amber-500/15 text-amber-300 border-amber-500/30'
    default:
      return 'bg-slate-500/15 text-slate-300 border-slate-500/30'
  }
}

/**
 * Safely renders Markdown to sanitized HTML. Always passes marked's output
 * through DOMPurify before it is bound via v-html.
 */
export function renderMarkdown(body: string): string {
  const rawHtml = marked.parse(body ?? '', {
    async: false,
    gfm: true,
    breaks: true,
  }) as string
  return DOMPurify.sanitize(rawHtml)
}

const HIGHLIGHT_EXTENSIONS: Record<string, string> = {
  go: 'go',
  mod: 'go',
  sum: 'go',
  ts: 'typescript',
  tsx: 'typescript',
  mts: 'typescript',
  cts: 'typescript',
  vue: 'xml',
  js: 'javascript',
  jsx: 'javascript',
  mjs: 'javascript',
  cjs: 'javascript',
  json: 'json',
  css: 'css',
  scss: 'scss',
  html: 'xml',
  htm: 'xml',
  xml: 'xml',
  svg: 'xml',
  md: 'markdown',
  markdown: 'markdown',
  py: 'python',
  rb: 'ruby',
  rs: 'rust',
  java: 'java',
  kt: 'kotlin',
  c: 'c',
  h: 'c',
  cc: 'cpp',
  cpp: 'cpp',
  hpp: 'cpp',
  cs: 'csharp',
  sh: 'bash',
  bash: 'bash',
  zsh: 'bash',
  yml: 'yaml',
  yaml: 'yaml',
  toml: 'ini',
  ini: 'ini',
  sql: 'sql',
  graphql: 'graphql',
  dockerfile: 'dockerfile',
  makefile: 'makefile',
  lock: 'plaintext',
}

export function languageForPath(path: string | undefined | null): string {
  if (!path) return 'plaintext'
  const base = path.split('/').pop() ?? path
  const lowerBase = base.toLowerCase()
  if (lowerBase === 'dockerfile') return 'dockerfile'
  if (lowerBase === 'makefile') return 'makefile'
  const dot = base.lastIndexOf('.')
  if (dot < 0) return 'plaintext'
  const ext = base.slice(dot + 1).toLowerCase()
  return HIGHLIGHT_EXTENSIONS[ext] ?? 'plaintext'
}

/**
 * Returns escaped HTML with highlight.js spans for a single diff line.
 * highlight.js escapes the source text itself; for plaintext / unknown
 * languages we still run through highlight.js' escape helper.
 */
export function highlightLine(content: string, language: string): string {
  if (!content) return ''
  if (!language || language === 'plaintext') return escapeHtml(content)
  try {
    if (hljs.getLanguage(language)) {
      return hljs.highlight(content, { language, ignoreIllegals: true }).value
    }
  } catch {
    // fall through to escaped plain text
  }
  return escapeHtml(content)
}

export function escapeHtml(value: string): string {
  return value
    .replaceAll('&', '&amp;')
    .replaceAll('<', '&lt;')
    .replaceAll('>', '&gt;')
    .replaceAll('"', '&quot;')
    .replaceAll("'", '&#39;')
}

export function diffFileDomId(path: string): string {
  return `diff-file-${encodeURIComponent(path)}`
}

export function diffLineDomId(
  filePath: string,
  side: 'new' | 'old',
  line: number,
): string {
  return `diff-line-${encodeURIComponent(filePath)}-${side}-${line}`
}
