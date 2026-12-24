// What people type, and a page that has to be among the first three. It uses the search and
// the index of the site itself.
import assert from 'node:assert/strict'
import test from 'node:test'
import { pageFiles, langOf, urlOf } from '../lib/docs.mjs'
import { buildIndex } from '../lib/index.mjs'
import { excerpt, fold, open, rowMatch, search } from '../lib/search.mjs'

const ready = { ja: open(buildIndex('ja')), en: open(buildIndex('en')) }

/** [what is typed, the pages (or page#heading) of which one has to be in the first three] */
const table = {
  ja: [
    ['返信', '/guide/respond-merge'],
    ['返信を送る', '/guide/respond-merge'],
    ['承認', '/guide/web-approve', '/guide/glossary#承認'],
    ['マージ', '/guide/respond-merge'],
    ['merge', '/guide/respond-merge'],
    ['マージしたい', '/guide/respond-merge'],
    ['プルリク', '/guide/open-pr'],
    ['PR を出す', '/guide/open-pr'],
    ['プルリクの出し方', '/guide/open-pr'],
    ['インストール', '/guide/start'],
    ['入れ方', '/guide/start', '/install'],
    ['ショートカット', '/guide/keys'],
    ['キーボードショートカット', '/guide/keys'],
    ['ログインできない', '/guide/trouble#github-にログインしていませんと出る'],
    ['GitHub にログインしていません', '/guide/trouble#github-にログインしていませんと出る'],
    ['前回から', '/guide/glossary#前回から', '/guide/self-review'],
    ['sandbox', '/guide/sandbox'],
    ['サンドボックス', '/guide/sandbox'],
    ['ctrl+s', '/guide/keys'],
    ['P', '/guide/keys'],
    ['つながりません', '/guide/trouble#chrome-で-yugao-につながりませんと出る', '/troubleshooting#サイドパネルに-yugao-につながりませんと出る', '/guide/trouble#chrome-でyugao-につながりませんと出る'],
    ['yugao review wait', '/cli', '/troubleshooting#yugao-review-wait-がすぐ終わる終了コード-3-で終わる'],
    ['エージェントの番です', '/guide/trouble#エージェントの番ですと出る'],
    ['エージェントに見えない', '/troubleshooting#エージェントに書いたコメントが見えない', '/guide/trouble#エージェントがコメントに気づかない'],
    ['保留', '/guide/glossary#保留', '/guide/trouble'],
    ['Claude Code', '/guide/claude-code'],
    ['MCP', '/guide/claude-code'],
    ['複数リポジトリ', '/guide/many-repos'],
    ['他人のPR', '/guide/review-others'],
    ['レーンとは', '/guide/glossary#レーン'],
    ['日本語にする', '/getting-started#表示の言語', '/guide/trouble'],
    ['アンインストール', '/troubleshooting', '/chrome'],
    ['指紋', '/guide/web-approve'],
    ['使い方', '/guide/start', '/'],
    ['ローカルのストアが、この yugao より新しい版で作られています', '/guide/trouble#この-yugao-より新しい版で作られていますと出る', '/troubleshooting'],
    // The texts of the screen as they are, and the ways people say things.
    ['エージェントの番です。取り戻してから PR を出してください', '/guide/trouble#エージェントの番ですと出る'],
    ['GitHub が計算中です。少し待ってから', '/guide/respond-merge#うまくいかないとき'],
    ['大きすぎる PR です。GitHub で読んでください', '/guide/review-others#うまくいかないとき'],
    ['PR をマージ', '/guide/respond-merge'],
    ['PRをマージする方法', '/guide/respond-merge'],
    ['コメントの書き方', '/guide/self-review'],
    ['返信の書き方', '/guide/respond-merge'],
    ['コンフリクト', '/guide/respond-merge#5-merge-する'],
    ['コピー', '/tui#pr-を写す-yy'],
    ['リベース', '/guide/respond-merge#5-merge-する', '/guide/keys#merge'],
    ['範囲選択', '/guide/keys#差分'],
    ['コメントを消す', '/guide/trouble#間違えて渡した書いた'],
    ['コメントを削除', '/guide/trouble#間違えて渡した書いた'],
    ['バックアップ', '/github#ローカルの-store-の写し'],
    ['ctrl-s', '/guide/keys'],
    ['^S', '/guide/keys'],
    ['エンター', '/guide/keys'],
    ['キーを変えたい', '/tui#入力欄のキーの設定-keys'],
  ],
  en: [
    ['reply', '/en/guide/respond-merge'],
    ['approve', '/en/guide/web-approve', '/en/guide/glossary#approve'],
    ['merge', '/en/guide/respond-merge'],
    ['how to merge', '/en/guide/respond-merge'],
    ['open a PR', '/en/guide/open-pr'],
    ['create a pull request', '/en/guide/open-pr'],
    ['install', '/en/guide/start', '/en/install'],
    ['shortcuts', '/en/guide/keys'],
    ['cannot log in', '/en/guide/trouble#not-logged-in-to-github'],
    ['Not logged in to GitHub', '/en/guide/trouble#not-logged-in-to-github'],
    ['since last time', '/en/guide/glossary#since-last-time', '/en/guide/self-review'],
    ['sandbox', '/en/guide/sandbox'],
    ['ctrl+s', '/en/guide/keys'],
    ['yugao is not connected', '/en/guide/trouble#chrome-says-yugao-is-not-connected'],
    ['yugao review wait', '/en/cli', '/en/troubleshooting#yugao-review-wait-ends-right-away-or-with-exit-code-3'],
    ['multiple repositories', '/en/guide/many-repos'],
    ['held', '/en/guide/glossary#held', '/en/guide/trouble#it-says--held'],
    ['fingerprint', '/en/guide/web-approve'],
    ['Claude Code', '/en/guide/claude-code'],
    ['lane', '/en/guide/glossary#lane'],
    ['run it inside a git repository', '/en/guide/trouble#run-it-inside-a-git-repository'],
    ['the local store was made by a newer version of yugao; update yugao to the latest version', '/en/guide/trouble#the-local-store-was-made-by-a-newer-version-of-yugao'],
    ['merge a PR', '/en/guide/respond-merge'],
    ['delete a comment', '/en/guide/trouble#i-handed-over-or-wrote-something-by-mistake'],
    ['copy', '/en/tui#copying-a-pr-y-y', '/en/guide/keys'],
    ['uninstall', '/en/troubleshooting', '/en/chrome'],
  ],
}

const place = (h) => h.page.url + (h.item.id && '#' + h.item.id)

for (const lang of ['ja', 'en']) {
  test(`the search finds what is typed (${lang})`, () => {
    const bad = []
    for (const [q, ...want] of table[lang]) {
      const top = search(ready[lang], q).slice(0, 3)
      const ok = top.some((h) => want.some((w) => (w.includes('#') ? place(h) === w : h.page.url === w)))
      if (process.env.SHOW) console.log(ok ? 'ok ' : 'NG ', q, '→', top.map((h) => `${place(h)}${h.item.k ? ' ' + h.item.k : ''} ${h.n.toFixed(1)}`).join(' | '))
      if (!ok) bad.push(`${q}: ${top.map(place).join(', ') || 'nothing'}`)
    }
    assert.deepEqual(bad, [])
  })
}

test('a key is looked for with its capitals', () => {
  const keys = (q) => search(ready.ja, q).filter((h) => h.item.k).map((h) => h.item.k.join())
  assert.ok(keys('P').length > 0)
  assert.ok(keys('P').every((k) => k.split(/[,・ ]/).includes('P')), keys('P').join(' '))
  assert.match(search(ready.ja, 'ctrl+s')[0].url, /^\/guide\/keys\?q=ctrl%2Bs#/)
})

test('the cheat sheet narrows by a key and by a word', () => {
  assert.ok(rowMatch(['ctrl+s'], '保存', 'Ctrl+S'))
  assert.ok(rowMatch(['S'], '返信を送る', '返事'))
  assert.ok(rowMatch(['M'], 'merge (条件がそろったとき)', 'マージ'))
  assert.ok(!rowMatch(['s'], '渡す', 'S'))
  assert.ok(!rowMatch(['d'], '差分を開く', '返信'))
})

test('folding keeps the place of each letter', () => {
  assert.equal(fold('ＰＲ を 出す').s, 'prを出す')
  assert.equal(fold('エディター').s, fold('エディタ').s)
  const parts = excerpt('概要で PR を出す', ['prを出す'])
  assert.deepEqual(parts.filter((p) => p.hit).map((p) => p.s), ['PR を出す'])
})

test('nothing is found for nonsense, and nothing breaks', () => {
  for (const q of ['', ' ', 'ぬるぽがっ', 'zzzqqq', '(((', '\\', 'の', '%']) assert.ok(Array.isArray(search(ready.ja, q)))
  assert.equal(search(ready.ja, 'zzzqqq').length, 0)
})

test('every page has the same page in the other language, with as many headings', () => {
  const ja = pageFiles().filter((f) => langOf(f) === 'ja')
  const en = pageFiles().filter((f) => langOf(f) === 'en')
  assert.deepEqual(en, ja.map((f) => 'en/' + f))
  const count = (lang, url) => ready[lang].items.filter((it) => it.page.url === url).length
  for (const f of ja.filter((f) => f.startsWith('guide/'))) assert.equal(count('en', urlOf('en/' + f)), count('ja', urlOf(f)), f)
})
