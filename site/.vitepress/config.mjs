import path from 'node:path'
import { defineConfig } from 'vitepress'
import { base, docsDir, langOf, repoURL, rewrites, slug, siteDir, srcExclude } from '../lib/docs.mjs'
import { buildIndex } from '../lib/index.mjs'
import { plugin } from '../lib/markdown.mjs'

const flower =
  '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32"><rect width="32" height="32" rx="7" fill="#2b2450"/><g fill="#fff"><circle cx="16" cy="9.6" r="4.7"/><circle cx="22.1" cy="14" r="4.7"/><circle cx="19.8" cy="21.2" r="4.7"/><circle cx="12.2" cy="21.2" r="4.7"/><circle cx="9.9" cy="14" r="4.7"/></g><circle cx="16" cy="16" r="3" fill="#f2c84b"/></svg>'

/** The search index of a language, read by the page only when the search opens. */
const searchIndex = {
  name: 'yugao-search-index',
  resolveId: (id) => (id.startsWith('virtual:search-') ? '\0' + id : null),
  load(id) {
    if (!id.startsWith('\0virtual:search-')) return null
    return `export default JSON.parse(${JSON.stringify(JSON.stringify(buildIndex(id.slice(-2))))})`
  },
}

const node = (name) => path.join(siteDir, 'node_modules', name)

const texts = {
  ja: {
    guides: [
      ['はじめる', [['はじめて使う (5 分)', '/guide/start'], ['Claude Code につなぐ', '/guide/claude-code']]],
      ['したいこと', [
        ['PR の前に変更を読む', '/guide/self-review'],
        ['PR を出す', '/guide/open-pr'],
        ['レビューに対応して merge する', '/guide/respond-merge'],
        ['積んだ PR を扱う', '/guide/stacked-prs'],
        ['ほかの人の PR を読む', '/guide/review-others'],
        ['複数のリポジトリをまとめて見る', '/guide/many-repos'],
        ['ブラウザで承認する', '/guide/web-approve'],
        ['Chrome から聞く', '/guide/chrome'],
        ['sandbox で使う', '/guide/sandbox'],
      ]],
      ['引く', [['キーの早見表', '/guide/keys'], ['用語集', '/guide/glossary'], ['困ったとき', '/guide/trouble']]],
      ['くわしい説明', [
        ['はじめる (全部の手順)', '/getting-started'], ['入れ方', '/install'], ['利用シーン', '/usecases'], ['使い方の流れ', '/workflow'],
        ['TUI', '/tui'], ['CLI', '/cli'], ['MCP サーバー', '/mcp'], ['エージェントに渡す進め方', '/agents'],
        ['ブラウザで承認する', '/web'], ['Chrome の拡張', '/chrome'], ['GitHub とのやりとり', '/github'], ['困ったとき (全部)', '/troubleshooting'],
      ]],
    ],
    nav: [['はじめて使う', '/guide/start'], ['キー', '/guide/keys'], ['困ったとき', '/guide/trouble']],
    ui: {
      outline: { label: 'このページの中', level: [2, 3] },
      docFooter: { prev: '前', next: '次' },
      editLink: 'GitHub でこのページを見る',
      darkModeSwitchLabel: '明るさ', lightModeSwitchTitle: '明るい画面にする', darkModeSwitchTitle: '暗い画面にする',
      sidebarMenuLabel: '目次', returnToTopLabel: '上に戻る', langMenuLabel: 'Language', skipToContentLabel: '本文へ',
      notFound: { title: 'ページがありません', quote: '上の検索 ( / ) で探すか、入口に戻ってください。', linkLabel: '入口へ', linkText: '入口に戻る' },
    },
    description: 'yugao の使い方。GitHub の PR レビューを、まず手元で行う道具です。',
  },
  en: {
    guides: [
      ['Start', [['First run (5 minutes)', '/en/guide/start'], ['Connect Claude Code', '/en/guide/claude-code']]],
      ['What you want to do', [
        ['Read a change before the PR', '/en/guide/self-review'],
        ['Open a pull request', '/en/guide/open-pr'],
        ['Answer reviews and merge', '/en/guide/respond-merge'],
        ['Work with stacked PRs', '/en/guide/stacked-prs'],
        ["Read someone else's PR", '/en/guide/review-others'],
        ['See many repositories at once', '/en/guide/many-repos'],
        ['Approve in the browser', '/en/guide/web-approve'],
        ['Ask from Chrome', '/en/guide/chrome'],
        ['Use it with a sandbox', '/en/guide/sandbox'],
      ]],
      ['Look up', [['Key cheat sheet', '/en/guide/keys'], ['Glossary', '/en/guide/glossary'], ['When something goes wrong', '/en/guide/trouble']]],
      ['In detail', [
        ['Getting started (every step)', '/en/getting-started'], ['Install', '/en/install'], ['Use cases', '/en/usecases'], ['Workflow', '/en/workflow'],
        ['TUI', '/en/tui'], ['CLI', '/en/cli'], ['MCP server', '/en/mcp'], ['Working with agents', '/en/agents'],
        ['Approving in the browser', '/en/web'], ['The Chrome extension', '/en/chrome'], ['Working with GitHub', '/en/github'], ['Troubleshooting (all)', '/en/troubleshooting'],
      ]],
    ],
    nav: [['First run', '/en/guide/start'], ['Keys', '/en/guide/keys'], ['Trouble', '/en/guide/trouble']],
    ui: {
      outline: { label: 'On this page', level: [2, 3] },
      docFooter: { prev: 'Previous', next: 'Next' },
      editLink: 'See this page on GitHub',
      notFound: { quote: 'Look for it with the search above ( / ), or go back to the start.', linkText: 'Back to the start' },
    },
    description: 'How to use yugao, a tool to review GitHub pull requests on your computer first.',
  },
}

const themeFor = (l) => {
  const { editLink, ...ui } = texts[l].ui
  return {
    ...ui,
    nav: texts[l].nav.map(([text, link]) => ({ text, link })),
    sidebar: texts[l].guides.map(([text, items], i, all) => ({
      text,
      collapsed: i === all.length - 1 ? false : undefined,
      items: items.map(([text, link]) => ({ text, link })),
    })),
    editLink: { pattern: `${repoURL}/blob/main/docs/:path`, text: editLink },
  }
}

export default defineConfig({
  title: 'yugao',
  base,
  srcDir: docsDir,
  srcExclude,
  rewrites,
  cleanUrls: true,
  outDir: path.join(siteDir, '.vitepress/dist'),
  cacheDir: path.join(siteDir, '.vitepress/cache'),
  head: [
    ['link', { rel: 'icon', type: 'image/svg+xml', href: 'data:image/svg+xml,' + encodeURIComponent(flower) }],
    ['meta', { name: 'theme-color', content: '#5a47c4' }],
  ],
  locales: {
    root: { label: '日本語', lang: 'ja', description: texts.ja.description, themeConfig: themeFor('ja') },
    en: { label: 'English', lang: 'en', description: texts.en.description, themeConfig: themeFor('en') },
  },
  themeConfig: {
    socialLinks: [{ icon: 'github', link: repoURL }],
  },
  markdown: {
    anchor: { slugify: slug },
    image: { lazyLoading: true },
    config: (md) => md.use(plugin),
  },
  transformPageData(page) {
    const top = page.relativePath === 'index.md' || page.relativePath === 'en/index.md'
    if (top) {
      page.title = langOf(page.relativePath) === 'en' ? 'How to use yugao' : 'yugao の使い方'
      Object.assign(page.frontmatter, { sidebar: false, aside: false, prev: false, next: false, editLink: false, pageClass: 'top-page' })
    } else if (page.relativePath.endsWith('guide/keys.md')) page.frontmatter.pageClass = 'keys-page'
  },
  vite: {
    plugins: [searchIndex],
    // The documents are outside this folder, so what their pages import is named here.
    resolve: { alias: [{ find: /^vue$/, replacement: node('vue') }, { find: /^vue\/server-renderer$/, replacement: node('vue/server-renderer') }] },
    server: { fs: { allow: [siteDir, docsDir] } },
  },
})
