# 使い方のサイト (Claude 向けメモ)

`site/` (VitePress) が、`docs/guide/` (手引き。日本語が原本、英語は `docs/en/guide/`) と `docs/*.md` を https://amasok.github.io/yugao/ にする。**文書を変えると、次のリリース (タグ `v*`) でサイトにも出る** (`.github/workflows/site.yml`。PR では作って確かめるだけ。待たずに出すのは `gh workflow run site`)。サイトだけの写しは作らない。`docs/design/`・`docs/requirements.md`・`openspec/` は載せない。

```sh
cd site && npm ci --ignore-scripts && npm run build && npm test   # 作る・リンク切れと検索の試験。見るのは npm run dev
npm run test:page   # ブラウザの中の動き (site/.vitepress/theme を変えたとき。npx playwright-core install chromium か YUGAO_CHROME_PATH)
go run -C scripts/helpkeys .   # キーの早見表 (docs/guide/keys.md) を `?` の一覧から書き直す。TUI のキーを変えたとき (-check でずれだけを見る)
```

初めて出す前に 1 回だけ、リポジトリの設定が要る: (1) Pages の Source を GitHub Actions にする。(2) environment `github-pages` の Deployment branches and tags に、タグ `v*` の許可を足す (無いとタグからの公開が断られる)。

検索の言い換えと重みは `site/lib/words.mjs`・`search.mjs`、試験の言葉は `site/test/search.test.mjs`。新しい手引きは `site/.vitepress/config.mjs` の目次にも足す。
