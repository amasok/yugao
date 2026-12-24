<script setup>
// The box above the key tables. The tables are the page's own (they are there without
// scripts, too); this only hides the rows that are not looked for.
import { nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRouter } from 'vitepress'
import { rowMatch } from '../../lib/search.mjs'
import { useWords } from './state.js'

const { w } = useWords()
const router = useRouter()
const root = ref()
const query = ref('')
const count = ref(0)

/** The screens: a heading, what follows it, and its parts with tables of their own. */
function screens() {
  const out = []
  for (let el = root.value.nextElementSibling; el; el = el.nextElementSibling) {
    if (el.matches('h2')) out.push({ title: el.innerText, parts: [{ all: [el], rows: [] }] })
    else if (out.length) {
      const s = out.at(-1)
      if (el.matches('p') && el.children.length === 1 && el.firstElementChild.matches('strong') && el.textContent === el.firstElementChild.textContent) {
        s.parts.push({ all: [], rows: [] })
      }
      const part = s.parts.at(-1)
      part.all.push(el)
      part.rows.push(...el.querySelectorAll('tbody tr'))
    }
  }
  return out
}

function narrow() {
  const q = query.value
  count.value = 0
  for (const s of screens()) {
    let any = false
    for (const [i, part] of s.parts.entries()) {
      let n = 0
      for (const tr of part.rows) {
        const keys = [...tr.cells[0].querySelectorAll('code')].map((c) => c.textContent)
        const hit = rowMatch(keys, tr.cells[1].textContent + ' ' + s.title, q)
        tr.hidden = !hit
        if (hit) n++
      }
      count.value += n
      any ||= n > 0
      for (const el of part.all) el.hidden = q.trim() !== '' && (n === 0 || el.matches('ul'))
      part.n = n
      if (i === s.parts.length - 1 && any) s.parts[0].all[0].hidden = false
    }
  }
}

function fromAddress() {
  query.value = new URLSearchParams(location.search).get('q') ?? ''
  nextTick(() => {
    narrow()
    if (query.value) document.getElementById(decodeURIComponent(location.hash.slice(1)))?.scrollIntoView()
  })
}
/** A heading chosen from the table of contents may be one the filter hides. */
function toHeading() {
  const h = document.getElementById(decodeURIComponent(location.hash.slice(1)))
  if (!h?.hidden) return
  query.value = ''
  nextTick(() => h.scrollIntoView())
}
// The page stays the same when another key is searched for from here, or on going back:
// only the router tells of it.
const before = router.onAfterRouteChange
onMounted(() => {
  router.onAfterRouteChange = async (to) => {
    await before?.(to)
    if (root.value) fromAddress()
  }
  addEventListener('hashchange', toHeading)
  fromAddress()
})
onUnmounted(() => {
  router.onAfterRouteChange = before
  removeEventListener('hashchange', toHeading)
})
watch(query, narrow)
</script>

<template>
  <div ref="root" class="key-filter" role="search">
    <label for="key-filter">{{ w.filter }}</label>
    <div>
      <input id="key-filter" type="search" :value="query" autocomplete="off" autocapitalize="off" spellcheck="false" maxlength="60" :placeholder="w.filterPlace" @input="query = $event.target.value" @keydown.esc="query = ''" />
      <button v-if="query" type="button" @click="query = ''">{{ w.clear }}</button>
    </div>
    <p role="status">{{ query.trim() && !count ? w.noRows(query.trim()) : w.rows(count) }}</p>
  </div>
</template>
