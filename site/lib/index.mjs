// Makes the search index of a language from the documents: one entry for each heading, and
// one for each key of the cheat sheet.
import fs from 'node:fs'
import path from 'node:path'
import MarkdownIt from 'markdown-it'
import { docsDir, langOf, pageFiles, plain, slugger, urlOf } from './docs.mjs'
import { isLanguageLink } from './markdown.mjs'
import { also } from './words.mjs'

const md = new MarkdownIt({ html: true })

/** guide: what to do, keys, words (glossary), help (when it does not work), ref: the rest. */
function kindOf(url) {
  const u = url.replace(/^\/en/, '')
  if (u === '/guide/keys') return 'keys'
  if (u === '/guide/glossary') return 'words'
  if (u === '/guide/trouble' || u === '/troubleshooting') return 'help'
  return u === '/' || u.startsWith('/guide/') ? 'guide' : 'ref'
}

/**
 * {pages: [{url, title, kind}], items: [{p, id, h, up, t, also, k}]}: p is the page's number,
 * h the heading, up the headings above it, t the text below it, k the keys of a row.
 */
export function buildIndex(lang) {
  const pages = []
  const items = []
  const left = new Set(Object.keys(also[lang]))
  for (const file of pageFiles().filter((f) => langOf(f) === lang)) {
    const url = urlOf(file)
    const page = { url, title: '', kind: kindOf(url) }
    const p = pages.push(page) - 1
    const tokens = md.parse(fs.readFileSync(path.join(docsDir, file), 'utf8'), {})
    const id = slugger()
    let item = null
    let above = []
    let keys = false
    let row = null
    for (let i = 0; i < tokens.length; i++) {
      const t = tokens[i]
      if (isLanguageLink(tokens, i)) {
        i += 2
        continue
      }
      if (t.type === 'html_block' && page.kind === 'keys') keys = keys || /helpkeys:start/.test(t.content)
      if (t.type === 'heading_open') {
        const h = plain(tokens[i + 1])
        const level = Number(t.tag[1])
        const hid = id(h)
        above = above.filter((a) => a.level < level)
        if (level === 1) page.title = h
        item = { p, id: level === 1 ? '' : hid, h, up: above.filter((a) => a.level > 1).map((a) => a.h), t: '' }
        const at = url + (item.id && '#' + item.id)
        if (also[lang][at]) {
          item.also = also[lang][at]
          left.delete(at)
        }
        items.push(item)
        above.push({ level, h })
        i += 2
        continue
      }
      if (!item) continue
      if (t.type === 'tr_open') row = []
      if (t.type === 'tr_close') {
        // The head of a table has no code in its first cell.
        if (keys && row.length === 2 && row[0].code.length) {
          items.push({ p, id: item.id, h: row[1].text, up: [item.h], t: '', k: row[0].code })
        } else item.t += ' ' + row.map((c) => c.text).join(' ')
        row = null
      }
      if (t.type === 'inline') {
        const text = plain(t)
        if (row) row.push({ text, code: t.children.filter((c) => c.type === 'code_inline').map((c) => c.content) })
        else item.t += ' ' + text
      } else if (t.type === 'fence' && t.info.trim() !== 'mermaid') item.t += ' ' + t.content
    }
  }
  if (left.size) throw new Error(`site/lib/words.mjs: no such heading: ${[...left].join(', ')}`)
  for (const it of items) {
    it.t = it.t.replace(/\s+/g, ' ').trim()
    if (!it.up.length) delete it.up
  }
  return { pages, items }
}
