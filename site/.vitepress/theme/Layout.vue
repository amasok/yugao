<script setup>
import { onMounted, onUnmounted, ref } from 'vue'
import DefaultTheme from 'vitepress/theme-without-fonts'
import SearchBox from './SearchBox.vue'
import SearchOpen from './SearchOpen.vue'
import { searching, useWords } from './state.js'

const { w } = useWords()
const picture = ref(null)
const big = ref()

function key(e) {
  if (e.key === 'Enter' && e.target.matches?.('.vp-doc img[role=button]')) {
    e.preventDefault()
    click(e)
    return
  }
  const typing = e.target.closest?.('input, textarea, select, [contenteditable]')
  if (((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') || (e.key === '/' && !typing && !e.metaKey && !e.ctrlKey && !e.altKey)) {
    e.preventDefault()
    searching.value = true
  }
}
/** A picture of the screen is small in the page, so a click shows it whole. */
function click(e) {
  const img = e.target.closest?.('.vp-doc img:not(.mermaid-figure img)')
  if (!img || img.closest('a')) return
  picture.value = { src: img.src, alt: img.alt }
  big.value.showModal()
}
onMounted(() => {
  addEventListener('keydown', key)
  addEventListener('click', click)
})
onUnmounted(() => {
  removeEventListener('keydown', key)
  removeEventListener('click', click)
})
</script>

<template>
  <DefaultTheme.Layout>
    <template #nav-bar-title-before>
      <svg class="flower" viewBox="0 0 32 32" aria-hidden="true">
        <rect width="32" height="32" rx="7" fill="#2b2450" />
        <g fill="#fff"><circle cx="16" cy="9.6" r="4.7" /><circle cx="22.1" cy="14" r="4.7" /><circle cx="19.8" cy="21.2" r="4.7" /><circle cx="12.2" cy="21.2" r="4.7" /><circle cx="9.9" cy="14" r="4.7" /></g>
        <circle cx="16" cy="16" r="3" fill="#f2c84b" />
      </svg>
    </template>
    <template #nav-bar-content-before><SearchOpen small /></template>
    <template #layout-bottom>
      <SearchBox v-if="searching" />
      <dialog ref="big" class="big-picture" :aria-label="picture?.alt" @click="big.close()" @close="picture = null">
        <img v-if="picture" :src="picture.src" :alt="picture.alt" />
        <button type="button">{{ w.close }}</button>
      </dialog>
    </template>
  </DefaultTheme.Layout>
</template>
