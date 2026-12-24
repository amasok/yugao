import { computed, ref } from 'vue'
import { useData } from 'vitepress'

/** Whether the search is open. */
export const searching = ref(false)

const words = {
  ja: {
    search: '検索', open: 'したいこと・キー・エラーの文で探す', place: '例: 返信、ctrl+s、ログインできない',
    none: (q) => `「${q}」は見つかりませんでした。短い言葉にするか、別の言い方で試してください。`, failed: '検索を読み込めませんでした。ページを読み直してください。',
    loading: '読み込んでいます…', count: (n) => `${n} 件`, close: '閉じる', hints: ['選ぶ', '開く', '閉じる'], tries: 'よく探すもの',
    examples: ['PR を出す', 'マージ', 'ショートカット', '前回から', 'エージェントに見えない', 'ログインできない'],
    kinds: { guide: '手引き', keys: 'キー', words: '用語', help: '困ったとき', ref: 'くわしい説明' },
    filter: 'キーか、したいことで絞る', filterPlace: '例: P、ctrl+s、返信', clear: '消す', rows: (n) => `${n} 個のキー`, noRows: (q) => `「${q}」のキーはありません。`,
    big: '画像を大きく見る',
  },
  en: {
    search: 'Search', open: 'Search a task, a key or an error', place: 'e.g. reply, ctrl+s, cannot log in',
    none: (q) => `Nothing found for “${q}”. Try a shorter word, or another one.`, failed: 'The search could not be loaded. Reload the page.',
    loading: 'Loading…', count: (n) => (n === 1 ? '1 result' : `${n} results`), close: 'Close', hints: ['choose', 'open', 'close'], tries: 'Often looked for',
    examples: ['open a PR', 'merge', 'shortcuts', 'since last time', 'agent cannot see', 'not logged in'],
    kinds: { guide: 'Guide', keys: 'Key', words: 'Glossary', help: 'Trouble', ref: 'In detail' },
    filter: 'Narrow by a key or by what it does', filterPlace: 'e.g. P, ctrl+s, reply', clear: 'Clear', rows: (n) => (n === 1 ? '1 key' : `${n} keys`), noRows: (q) => `No key for “${q}”.`,
    big: 'See the picture larger',
  },
}

export function useWords() {
  const { lang } = useData()
  const l = computed(() => (lang.value === 'en' ? 'en' : 'ja'))
  return { l, w: computed(() => words[l.value]) }
}
