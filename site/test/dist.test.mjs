// Looks at the site that npm run build made: every link goes somewhere, and no page asks
// another site for anything.
import assert from 'node:assert/strict'
import fs from 'node:fs'
import path from 'node:path'
import test from 'node:test'
import zlib from 'node:zlib'
import { base, pageFiles, repoDir, siteDir, urlOf } from '../lib/docs.mjs'

const dist = path.join(siteDir, '.vitepress/dist')
assert.ok(fs.existsSync(dist), 'run npm run build first')
const files = fs.readdirSync(dist, { recursive: true }).map((f) => String(f).split(path.sep).join('/'))
const read = (f) => fs.readFileSync(path.join(dist, f), 'utf8')
const unescape = (s) => s.replace(/&quot;/g, '"').replace(/&#39;/g, "'").replace(/&lt;/g, '<').replace(/&gt;/g, '>').replace(/&amp;/g, '&')

const pages = new Map(
  files
    .filter((f) => f.endsWith('.html') && f !== '404.html')
    .map((f) => {
      const html = read(f)
      const url = '/' + f.replace(/\.html$/, '').replace(/(^|\/)index$/, '$1')
      return [url, { html, ids: new Set([...html.matchAll(/\sid="([^"]*)"/g)].map((m) => unescape(m[1]))) }]
    }),
)

test('every document is a page', () => {
  assert.deepEqual([...pages.keys()].sort(), pageFiles().map(urlOf).sort())
})

test('every link of a page goes to a page and to a heading there', () => {
  const bad = new Set()
  for (const [from, { html }] of pages) {
    for (const m of html.matchAll(/<a\b[^>]*?\shref="([^"]*)"/g)) {
      const href = unescape(m[1])
      if (/^(https?:|mailto:)/.test(href)) continue
      const [to, hash] = href.split('#')
      let url = from
      if (to) {
        if (!to.startsWith(base)) {
          bad.add(`${from}: ${href}: not under ${base}`)
          continue
        }
        url = '/' + to.slice(base.length)
      }
      if (!pages.has(url)) bad.add(`${from}: ${href}: no such page`)
      else if (hash && !pages.get(url).ids.has(decodeURIComponent(hash))) bad.add(`${from}: ${href}: no such heading`)
    }
  }
  assert.deepEqual([...bad], [])
})

test('no page asks another site for a script, a style, a font or a picture', () => {
  const bad = []
  for (const f of files.filter((f) => /\.(html|css)$/.test(f))) {
    const text = read(f)
    for (const m of text.matchAll(/<(?:script|img|iframe|source|video|audio|embed)\b[^>]*?\ssrc="((?:https?:)?\/\/[^"]*)"/g)) bad.push(`${f}: ${m[1]}`)
    for (const m of text.matchAll(/<link\b[^>]*?\shref="((?:https?:)?\/\/[^"]*)"/g)) bad.push(`${f}: ${m[1]}`)
    if (f.endsWith('.css')) for (const m of text.matchAll(/(?:url\(|@import\s+)["']?((?:https?:)?\/\/[^"')]*)/g)) bad.push(`${f}: ${m[1]}`)
    for (const m of text.matchAll(/data:image\/svg\+xml;base64,([A-Za-z0-9+/=]+)/g)) {
      if (/(?:url\(|href=|@import)[^>;]*https?:/.test(Buffer.from(m[1], 'base64').toString())) bad.push(`${f}: a picture of a diagram`)
    }
  }
  assert.deepEqual(bad, [])
})

test('the search index is read only when it is needed, and stays small', () => {
  for (const lang of ['ja', 'en']) {
    const [f] = files.filter((f) => f.includes(`virtual_search-${lang}`) && f.endsWith('.js'))
    assert.ok(f, lang)
    const size = zlib.gzipSync(fs.readFileSync(path.join(dist, f))).length
    if (process.env.SHOW) console.log(lang, Math.round(size / 1024), 'KiB (gzip)')
    assert.ok(size < 300 * 1024, `${f}: ${size} bytes`)
    for (const [url, { html }] of pages) assert.ok(!html.includes(path.basename(f)), `${url} reads ${f} at once`)
  }
})

test('the Go version told is the one go.mod asks for', () => {
  const [, need] = fs.readFileSync(path.join(repoDir, 'go.mod'), 'utf8').match(/^go (\S+)$/m)
  const from = ['README.md', 'README.ja.md', ...pageFiles().map((f) => 'docs/' + f)]
  const told = from.flatMap((f) => [...fs.readFileSync(path.join(repoDir, f), 'utf8').matchAll(/\bGo (1\.\d+\.\d+)/g)].map((m) => `${f}: ${m[1]}`))
  assert.ok(told.length > 0)
  assert.deepEqual(told.filter((t) => !t.endsWith(': ' + need)), [])
})

test('the mermaid blocks are pictures', () => {
  for (const url of ['/agents', '/cli', '/usecases', '/workflow']) {
    assert.match(pages.get(url).html, /class="mermaid-figure"/, url)
    assert.doesNotMatch(pages.get(url).html, /language-mermaid/, url)
  }
})

test('the parts of a page a component makes are there', () => {
  assert.match(pages.get('/').html, /class="search-open"/)
  assert.match(pages.get('/guide/keys').html, /id="key-filter"/)
})
