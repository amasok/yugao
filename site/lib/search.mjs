// The search of the site. It runs in the page (nothing is asked of a server) and, the same
// code, in the tests. Japanese has no spaces between its words, so a word is looked for as a
// part of the text, not as a token.
import { same } from './words.mjs'

const cjk = '\\u3040-\\u30ff\\u3400-\\u9fff\\uff66-\\uff9f'
const isCJK = new RegExp(`[${cjk}]`)

/**
 * text made even for comparing: full and half width, capitals, the long mark at the end of a
 * katakana word (エディター, エディタ) and the spaces beside Japanese. at has, for each letter
 * of s, its place in text.
 */
export function fold(text) {
  let s = ''
  const at = []
  const letters = Array.from(text)
  let from = 0
  for (let i = 0; i < letters.length; i++) {
    const c = letters[i]
    const start = from
    from += c.length
    if (/\s/.test(c)) {
      const next = letters[i + 1] ?? ' '
      if (!s || /\s/.test(next) || s.endsWith(' ') || isCJK.test(s.at(-1)) || isCJK.test(next)) continue
      s += ' '
      at.push(start)
      continue
    }
    if (c === 'ー' && /[ァ-ヺ]/.test(letters[i - 1] ?? '') && !/[ァ-ヺー]/.test(letters[i + 1] ?? '')) continue
    for (const f of c.normalize('NFKC').toLowerCase()) {
      s += f
      for (let n = 0; n < f.length; n++) at.push(start)
    }
  }
  return { s, at }
}
const even = (text) => fold(text).s

// What is said around the word looked for.
const tails =
  /(?:の?(?:やり方|仕方|しかた|方法|使い方|手順|場所|意味|一覧)|とは(?:何)?|って(?:何)?|(?:を|が|に)?(?:したい|する|します|できない|できません|できず|られない|しない|出ない|出ません|変えたい|教えて)|なに|何)[??。]*$/
const stop = new Set(['a', 'an', 'the', 'to', 'of', 'in', 'on', 'is', 'i', 'do', 'how', 'my', 'what', 'for', 'with', 'it', 'and', 'can'])

const groups = same.map((g) => g.map(even))

/** The other ways to say a word: [word, how much it counts]. */
function ways(word) {
  const w = even(word)
  const out = new Map([[w, 1]])
  const add = (x, n) => x && (out.get(x) ?? 0) < n && out.set(x, n)
  let short = w
  if (isCJK.test(w)) {
    for (let next; (next = short.replace(tails, '')) !== short && next; ) short = next
    if (short !== w) add(short, 0.8)
  } else if (/^[a-z]{4,}s$/.test(w)) add(w.slice(0, -1), 0.9)
  for (const g of groups) if (g.includes(w) || g.includes(short)) for (const x of g) add(x, 0.6)
  return [...out]
}

/** The words of a query: by spaces, and Japanese also by the particles between two nouns. */
function split(query) {
  const words = query.trim().split(/\s+/).filter(Boolean)
  const kept = words.filter((w) => !stop.has(w.toLowerCase()) || words.length === 1)
  return (kept.length ? kept : words).flatMap((w) =>
    w.split(new RegExp(`(?<=[\\u30a0-\\u30ff\\u3400-\\u9fffa-zA-Z0-9])[をがにでへのはと](?=[\\u30a0-\\u30ff\\u3400-\\u9fffa-zA-Z0-9])`)),
  )
}

/** Where w is in s, as a word when it is of Latin letters: 2 the whole, 1 the beginning, 0 no. */
function found(s, w) {
  if (!/^[a-z0-9]/.test(w)) return s.includes(w) ? 2 : 0
  let best = 0
  for (let i = s.indexOf(w); i >= 0; i = s.indexOf(w, i + 1)) {
    if (i > 0 && /[a-z0-9]/.test(s[i - 1])) continue
    if (!/[a-z0-9]/.test(s[i + w.length] ?? ' ')) return 2
    if (w.length > 2) best = 1
  }
  return best
}

const weight = { guide: 1.6, help: 1.35, words: 1.3, keys: 1.25, ref: 1 }

/** An index ready for search(). */
export function open(index) {
  return {
    pages: index.pages.map((p) => ({ ...p, s: even(p.title) })),
    items: index.items.map((it) => ({
      ...it,
      page: index.pages[it.p],
      fh: even(it.h),
      fup: (it.up ?? []).map(even).join(' / '),
      ft: even(it.t),
      falso: (it.also ?? []).map(even),
    })),
  }
}

function score(it, page, terms, whole) {
  let sum = 0
  let hit = 0
  for (const term of terms) {
    let best = 0
    for (const [w, n] of term) {
      let v = 0
      if (it.fh === w) v = 14
      else {
        const h = found(it.fh, w)
        if (h) v = 7 + (h > 1 ? 1 : 0) + (4 * w.length) / it.fh.length
      }
      if (it.falso.includes(w)) v = Math.max(v, 13)
      else if (it.falso.some((a) => found(a, w))) v = Math.max(v, 7)
      if (!v && found(it.fup, w)) v = 3
      const b = found(it.ft, w)
      if (b) v += 1.5 + b * 0.5 + Math.min(1.5, (it.ft.split(w).length - 1) * 0.2)
      if (!v && found(page.s, w)) v = 1.5
      best = Math.max(best, v * n)
    }
    if (best) hit++
    sum += best
  }
  // Several words together, as they are typed, say more than each of them.
  if (terms.length > 1 && [it.fh, ...it.falso].some((h) => whole.some(([w]) => found(h, w) > 1))) {
    sum += 12
    hit = terms.length
  }
  // The top of a page stands for all of it.
  if (sum && !it.id) sum += 0.5
  return { sum, hit }
}

/** How much of the pairs of letters of q is in s: for a word written a little differently. */
function near(q, s) {
  if (q.length < 3) return 0
  let n = 0
  for (let i = 0; i + 1 < q.length; i++) if (s.includes(q.slice(i, i + 2))) n++
  return n / (q.length - 1)
}

/** Whether the query is a key's name: "P", "ctrl+s", "]u", "gg". Capitals matter. */
export function keyMatch(keys, query) {
  const q = query.trim()
  const one = (k) => (q.length <= 2 ? k === q : k.toLowerCase() === q.toLowerCase())
  return keys.some((k) => one(k) || k.split(/[・ ]/).some(one))
}

/**
 * The entries for query, the best first: {item, page, url, words}. words are what to mark.
 */
export function search(ready, query, limit = 20) {
  const q = query.trim()
  if (!q) return []
  const terms = split(q).map(ways)
  const whole = ways(q)
  let hits = []
  for (const it of ready.items) {
    const page = ready.pages[it.p]
    let { sum, hit } = score(it, page, terms, whole)
    if (it.k && keyMatch(it.k, q)) {
      sum = 20
      hit = terms.length
    } else if (it.k && q.length <= 2 && !isCJK.test(q)) continue
    if (sum) hits.push({ item: it, page, hit, n: sum * weight[page.kind] })
  }
  const all = hits.filter((h) => h.hit === terms.length)
  hits = all.length ? all : hits.filter((h) => h.hit >= terms.length / 2)
  if (!hits.length) {
    const f = even(q)
    hits = ready.items
      .map((it) => ({ item: it, page: ready.pages[it.p], n: Math.max(near(f, it.fh) * 1.5, near(f, it.ft)) * weight[ready.pages[it.p].kind] }))
      .filter((h) => h.n >= 0.7)
  }
  hits.sort((a, b) => b.n - a.n)
  // One page does not take the whole list, and the same key is said once for its meaning.
  const seen = new Map()
  const said = new Set()
  const words = [...new Set(terms.flatMap((t) => t.map(([w]) => w)))]
  const out = []
  for (const h of hits) {
    const n = seen.get(h.page.url) ?? 0
    if (n >= (h.page.kind === 'keys' ? 6 : 4)) continue
    if (h.item.k) {
      const same = h.item.k.join() + h.item.h
      if (said.has(same)) continue
      said.add(same)
    }
    seen.set(h.page.url, n + 1)
    out.push({ item: h.item, page: h.page, url: address(h), words, n: h.n })
    if (out.length === limit) break
  }
  return out
}

function address({ item, page }) {
  const q = item.k ? '?q=' + encodeURIComponent(item.k[0]) : ''
  return page.url + q + (item.id && '#' + item.id)
}

/** text cut around the first of words, as parts: [{s, hit}]. */
export function excerpt(text, words, length = 90) {
  const { s, at } = fold(text)
  const spans = []
  for (const w of words) for (let i = s.indexOf(w); i >= 0 && w; i = s.indexOf(w, i + w.length)) {
    const from = at[i]
    spans.push([from, from + text.slice(from, at[i + w.length] ?? text.length).trimEnd().length])
  }
  spans.sort((a, b) => a[0] - b[0] || b[1] - a[1])
  const from = Math.max(0, (spans[0]?.[0] ?? 0) - Math.floor(length / 4))
  const to = Math.min(text.length, from + length)
  const parts = [{ s: from ? '…' : '', hit: false }]
  let pos = from
  for (const [a, b] of spans) {
    if (a < pos || b > to) continue
    parts.push({ s: text.slice(pos, a), hit: false }, { s: text.slice(a, b), hit: true })
    pos = b
  }
  parts.push({ s: text.slice(pos, to) + (to < text.length ? '…' : ''), hit: false })
  return parts.filter((p) => p.s)
}

/** Whether a row of the cheat sheet is for query (the box above the tables). */
export function rowMatch(keys, text, query) {
  const q = query.trim()
  if (!q) return true
  if (keyMatch(keys, q)) return true
  if (q.length <= 2 && !isCJK.test(q)) return false
  const f = even(text + ' ' + keys.join(' '))
  return split(q).every((w) => ways(w).some(([x]) => found(f, x)))
}
