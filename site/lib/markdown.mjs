// What the site adds to markdown-it: the links and headings of the documents as GitHub has
// them, the pictures of the mermaid blocks, and the few places a component goes.
import fs from 'node:fs'
import path from 'node:path'
import { docsDir, langOf, resolveLink } from './docs.mjs'
import { figure } from './mermaid.mjs'

/** The places in a document where a component goes: a comment GitHub does not show. */
const components = [
  [/^<!-- search -->/, '<SearchOpen />\n'],
  [/^<!-- helpkeys:start/, '<KeyFilter />\n'],
]

/** The page file being drawn. VitePress gives the path after rewrites, and the real one. */
const fileOf = (env) => path.relative(docsDir, env.realPath ?? env.path).split(path.sep).join('/')

/** Whether the block at i is only the link to the same page in the other language. */
export function isLanguageLink(tokens, i) {
  return (
    tokens[i].type === 'paragraph_open' &&
    tokens[i + 1]?.type === 'inline' &&
    /^\[(English|日本語)\]\([^)]*\)$/.test(tokens[i + 1].content.trim())
  )
}

/** Width and height of a picture of docs/images (PNG and GIF), so the page does not jump. */
function size(file) {
  const b = fs.readFileSync(file)
  if (b.toString('latin1', 1, 4) === 'PNG') return [b.readUInt32BE(16), b.readUInt32BE(20)]
  if (b.toString('latin1', 0, 3) === 'GIF') return [b.readUInt16LE(6), b.readUInt16LE(8)]
  return null
}

export function plugin(md) {
  md.core.ruler.push('yugao', (state) => {
    if (!state.env.path && !state.env.realPath) return
    const file = fileOf(state.env)
    const out = []
    for (let i = 0; i < state.tokens.length; i++) {
      const t = state.tokens[i]
      // The bar at the top has the switch of languages.
      if (isLanguageLink(state.tokens, i)) {
        i += 2
        continue
      }
      if (t.type === 'html_block') {
        const c = components.find(([re]) => re.test(t.content))
        if (c) t.content = c[1]
        else if (/^<!--/.test(t.content)) t.content = ''
      }
      for (const c of t.children ?? []) {
        if (c.type === 'link_open') c.attrSet('href', resolveLink(file, c.attrGet('href')))
        // <owner/name> in a sentence is what to put there, not a tag.
        if (c.type === 'html_inline' && c.content.startsWith('<') && !/^<\/?(br|kbd|sub|sup)\b/i.test(c.content)) {
          throw new Error(`docs/${file}: ${c.content}: a tag, or a word in <> that needs \`\`: ${t.content.slice(0, 80)}`)
        }
        if (c.type === 'image') {
          const src = c.attrGet('src')
          // Layout.vue shows it larger, by a click or by enter.
          c.attrSet('tabindex', '0')
          c.attrSet('role', 'button')
          if (/^[a-z]+:/i.test(src)) throw new Error(`docs/${file}: ${src}: a picture of another site`)
          const wh = size(path.resolve(docsDir, path.dirname(file), src))
          if (wh) {
            c.attrSet('width', String(wh[0]))
            c.attrSet('height', String(wh[1]))
          }
        }
      }
      out.push(t)
    }
    state.tokens = out
  })

  const fence = md.renderer.rules.fence
  md.renderer.rules.fence = (tokens, i, options, env, self) =>
    tokens[i].info.trim() === 'mermaid' ? figure(tokens[i].content, langOf(fileOf(env))) : fence(tokens, i, options, env, self)
}
