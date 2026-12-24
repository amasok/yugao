// The documents (../docs) as the site sees them: which files are pages, their addresses,
// the ids of their headings (the same as GitHub's, so that one link works on both) and
// where a relative link goes. The config, the search index and the tests all use this.
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

export const siteDir = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
export const docsDir = path.resolve(siteDir, '../docs')
export const repoDir = path.resolve(siteDir, '..')
export const base = '/yugao/'
export const repoURL = 'https://github.com/amasok/yugao'

/** The files of docs that are no page: indexes for GitHub and what is for developers. */
const left = [/^design\//, /^requirements\.md$/, /^README\.md$/, /^en\/README\.md$/]
export const srcExclude = ['design/**', 'requirements.md', 'README.md', 'en/README.md']

/** The page files, relative to docs, sorted. */
export function pageFiles() {
  return fs
    .readdirSync(docsDir, { recursive: true })
    .map((f) => String(f).split(path.sep).join('/'))
    .filter((f) => f.endsWith('.md') && !left.some((re) => re.test(f)))
    .sort()
}

/** docs/guide/README.md is the top page (GitHub shows it for the folder). */
export const rewrites = { 'guide/README.md': 'index.md', 'en/guide/README.md': 'en/index.md' }

/** The address of a page file, without the base: "/", "/en/", "/guide/start". */
export function urlOf(file) {
  const f = rewrites[file] ?? file
  return '/' + f.replace(/\.md$/, '').replace(/(^|\/)index$/, '$1')
}

export const langOf = (file) => (file.startsWith('en/') ? 'en' : 'ja')

/** GitHub's id of a heading. */
export function slug(text) {
  return text
    .trim()
    .toLowerCase()
    .replace(/[^\p{L}\p{M}\p{N}\p{Pc}\- ]/gu, '')
    .replace(/ /g, '-')
}

/** Gives the ids of a page's headings in order, numbering the repeated ones like GitHub. */
export function slugger() {
  const seen = new Map()
  return (text) => {
    const s = slug(text)
    const n = seen.get(s) ?? 0
    seen.set(s, n + 1)
    return n === 0 ? s : `${s}-${n}`
  }
}

/** The text of an inline token (what a reader sees). */
export function plain(token) {
  return (token.children ?? [])
    .map((t) => (t.type === 'text' || t.type === 'code_inline' ? t.content : t.type === 'softbreak' ? ' ' : t.type === 'image' ? '' : ''))
    .join('')
}

/**
 * Where href in the page file goes: a page of the site ("/tui#…"), a file of the
 * repository that is no page (its GitHub address), or as it is.
 */
export function resolveLink(file, href) {
  if (/^[a-z][a-z0-9+.-]*:|^\/\//i.test(href) || href.startsWith('#')) return href
  const [rest, hash = ''] = href.split(/(?=#)/)
  const abs = path.resolve(docsDir, path.dirname(file), decodeURI(rest))
  if (!fs.existsSync(abs)) throw new Error(`docs/${file}: ${href}: no such file`)
  const inDocs = path.relative(docsDir, abs).split(path.sep).join('/')
  if (inDocs === 'README.md') return '/' + hash
  if (inDocs === 'en/README.md') return '/en/' + hash
  if (pageFiles().includes(inDocs)) return urlOf(inDocs) + hash
  const inRepo = path.relative(repoDir, abs).split(path.sep).join('/')
  if (inRepo.startsWith('..')) throw new Error(`docs/${file}: ${href}: outside the repository`)
  const kind = fs.statSync(abs).isDirectory() ? 'tree' : 'blob'
  return `${repoURL}/${kind}/main/${inRepo}${hash}`
}
