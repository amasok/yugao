<script setup>
import { searching, useWords } from './state.js'
defineProps({ small: Boolean })
const { w } = useWords()
</script>

<template>
  <button type="button" class="search-open" :class="{ small }" :aria-label="w.search" aria-keyshortcuts="/ Control+K Meta+K" @click="searching = true">
    <svg viewBox="0 0 24 24" aria-hidden="true"><circle cx="11" cy="11" r="6.5" /><path d="m16 16 4.5 4.5" /></svg>
    <span class="says">{{ small ? w.search : w.open }}</span>
    <kbd>/</kbd>
  </button>
</template>
