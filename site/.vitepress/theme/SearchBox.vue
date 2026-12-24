<script setup>
import { computed, nextTick, onMounted, ref, shallowRef, watch } from 'vue'
import { useRouter, withBase } from 'vitepress'
import { excerpt, open, search } from '../../lib/search.mjs'
import { searching, useWords } from './state.js'

const { l, w } = useWords()
const router = useRouter()
const dialog = ref()
const input = ref()
const list = ref()
const query = ref('')
const at = ref(0)
const ready = shallowRef(null)
const failed = ref(false)

const load = { ja: () => import('virtual:search-ja'), en: () => import('virtual:search-en') }

onMounted(async () => {
  dialog.value.showModal()
  input.value.focus()
  try {
    ready.value = open((await load[l.value]()).default)
  } catch {
    failed.value = true
  }
})

const hits = computed(() =>
  ready.value
    ? search(ready.value, query.value).map((h) => ({
        ...h,
        kind: w.value.kinds[h.page.kind],
        where: [h.item.id || h.item.k ? h.page.title : '', ...(h.item.up ?? [])].filter(Boolean).join(' › '),
        title: excerpt(h.item.h, h.words, 200),
        text: h.item.k || !h.item.t ? [] : excerpt(h.item.t, h.words),
      }))
    : [],
)
watch(query, () => (at.value = 0))
watch(at, () => nextTick(() => list.value?.querySelector('[aria-selected=true]')?.scrollIntoView({ block: 'nearest' })))

// The dialog tells of its closing a moment later. A / pressed in between has opened the
// next one by then, which that word is not for.
let closed = false
function gone() {
  if (closed) return
  closed = true
  searching.value = false
}
function close() {
  dialog.value.close()
  gone()
}
function go(h) {
  close()
  router.go(withBase(h.url))
}
function key(e) {
  // The enter that ends a Japanese conversion is not one for the list.
  if (e.isComposing || e.keyCode === 229) return
  const n = hits.value.length
  if (e.key === 'ArrowDown' || (e.ctrlKey && e.key === 'n')) at.value = n ? (at.value + 1) % n : 0
  else if (e.key === 'ArrowUp' || (e.ctrlKey && e.key === 'p')) at.value = n ? (at.value + n - 1) % n : 0
  // A search box clears itself on the first esc.
  else if (e.key === 'Escape') close()
  else if (e.key === 'Enter') hits.value[at.value] && go(hits.value[at.value])
  else return
  e.preventDefault()
}
</script>

<template>
  <dialog ref="dialog" class="search-box" :aria-label="w.search" @close="gone" @click.self="close">
    <div class="inside">
      <div class="top">
        <input
          ref="input" v-model="query" type="search" role="combobox" autocomplete="off" autocapitalize="off" spellcheck="false" maxlength="100"
          :placeholder="w.place" :aria-label="w.open" aria-controls="search-list" :aria-expanded="hits.length > 0" aria-autocomplete="list"
          :aria-activedescendant="hits.length ? `search-${at}` : undefined" @keydown="key"
          @input="query = $event.target.value"
        />
        <button type="button" @click="close">{{ w.close }}</button>
      </div>
      <p v-if="failed" class="note" role="alert">{{ w.failed }}</p>
      <template v-else-if="!query.trim()">
        <p class="note">{{ w.tries }}</p>
        <p class="tries"><button v-for="e in w.examples" :key="e" type="button" @click="((query = e), input.focus())">{{ e }}</button></p>
      </template>
      <p v-else-if="!ready" class="note">{{ w.loading }}</p>
      <p v-else class="note" role="status">{{ hits.length ? w.count(hits.length) : w.none(query.trim()) }}</p>
      <ul v-show="hits.length" id="search-list" ref="list" role="listbox" :aria-label="w.search">
        <li v-for="(h, i) in hits" :id="`search-${i}`" :key="h.url + i" role="option" :aria-selected="i === at" @mousemove="at = i">
          <a :href="withBase(h.url)" tabindex="-1" @click.exact.prevent.stop="go(h)">
            <span class="where"><b :class="h.page.kind">{{ h.kind }}</b>{{ h.where }}</span>
            <span class="title"><kbd v-for="k in h.item.k" :key="k">{{ k }}</kbd><template v-for="(p, n) in h.title" :key="n"><mark v-if="p.hit">{{ p.s }}</mark><template v-else>{{ p.s }}</template></template></span>
            <span v-if="h.text.length" class="text"><template v-for="(p, n) in h.text" :key="n"><mark v-if="p.hit">{{ p.s }}</mark><template v-else>{{ p.s }}</template></template></span>
          </a>
        </li>
      </ul>
      <p class="hints" aria-hidden="true"><kbd>↑</kbd><kbd>↓</kbd>{{ w.hints[0] }} <kbd>enter</kbd>{{ w.hints[1] }} <kbd>esc</kbd>{{ w.hints[2] }}</p>
    </div>
  </dialog>
</template>
