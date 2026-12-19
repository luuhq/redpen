import hljs from 'highlight.js'

const languageByExtension: Record<string, string> = {
  bash: 'bash',
  c: 'c',
  cc: 'cpp',
  cjs: 'javascript',
  clj: 'clojure',
  cljs: 'clojure',
  cpp: 'cpp',
  cs: 'csharp',
  css: 'css',
  cxx: 'cpp',
  dart: 'dart',
  diff: 'diff',
  dockerfile: 'dockerfile',
  ex: 'elixir',
  exs: 'elixir',
  go: 'go',
  gradle: 'gradle',
  graphql: 'graphql',
  gql: 'graphql',
  h: 'c',
  hpp: 'cpp',
  hs: 'haskell',
  htm: 'xml',
  html: 'xml',
  ini: 'ini',
  java: 'java',
  js: 'javascript',
  json: 'json',
  jsonc: 'json',
  jsx: 'javascript',
  kt: 'kotlin',
  kts: 'kotlin',
  less: 'less',
  lua: 'lua',
  m: 'objectivec',
  markdown: 'markdown',
  md: 'markdown',
  mjs: 'javascript',
  mm: 'objectivec',
  php: 'php',
  pl: 'perl',
  proto: 'protobuf',
  py: 'python',
  r: 'r',
  rb: 'ruby',
  rs: 'rust',
  sass: 'scss',
  scala: 'scala',
  scss: 'scss',
  sh: 'bash',
  sql: 'sql',
  svg: 'xml',
  swift: 'swift',
  toml: 'ini',
  ts: 'typescript',
  tsx: 'typescript',
  vue: 'xml',
  xml: 'xml',
  yaml: 'yaml',
  yml: 'yaml',
  zsh: 'bash',
}

function languageForPath(filePath: string): string | null {
  const normalized = filePath.toLowerCase()
  const base = normalized.split('/').pop() ?? normalized
  if (base === 'dockerfile' || base.startsWith('dockerfile.')) return 'dockerfile'
  if (base === 'makefile' || base === 'gnumakefile') return 'makefile'
  const dot = base.lastIndexOf('.')
  if (dot < 0) return null
  return languageByExtension[base.slice(dot + 1)] ?? null
}

function escapeHtml(input: string): string {
  return input
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;')
}

const cache = new Map<string, string>()

/**
 * Syntax-highlights a single diff line and returns escaped HTML suitable for
 * `v-html`. The value comes only from highlight.js (which escapes source
 * text), never from raw unescaped code.
 */
export function highlightLine(content: string, filePath: string): string {
  if (content === '') return ''
  const language = languageForPath(filePath)
  const key = `${language ?? 'plaintext'}\u0000${content}`
  const cached = cache.get(key)
  if (cached !== undefined) return cached

  let html: string
  try {
    if (language && hljs.getLanguage(language)) {
      html = hljs.highlight(content, { language, ignoreIllegals: true }).value
    } else {
      html = hljs.highlight(content, { language: 'plaintext', ignoreIllegals: true }).value
    }
  } catch {
    html = escapeHtml(content)
  }

  if (cache.size > 8000) cache.clear()
  cache.set(key, html)
  return html
}
