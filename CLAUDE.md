# yugao (Claude 向けメモ)

GitHub の PR レビューを、エージェント (Claude Code など) とユーザーがまず「ローカルで」行い、ユーザーが承認したものだけを GitHub に反映する Go 製ツール。主な入り口は TUI (Bubble Tea v2)・CLI (cobra)・MCP サーバー (stdio)。兄弟のリポジトリ asagao の開発スタイルにならう。

設計は `openspec/` と `docs/design/`。今の振る舞いの基準は `openspec/specs/`、済んだ変更の設計は `openspec/changes/archive/`。

## パッケージ

詳しいことは、パッケージコメント (`go doc ./internal/<pkg>`)・各ファイルの先頭のコメント・右の欄の文書にある。細かい説明は、ここに足さずそちらに書く。

| パッケージ | 役割 | ほかに見る所 |
|---|---|---|
| `cmd/yugao` | エントリポイント。入り口と `internal/wire` をつなぐ | |
| `internal/domain/actor`・`review`・`anchor` | 書き手と権限の表 `Can`、レビューの決まりと上限、差分の位置。ファイル・プロセス・乱数に触れない | ADR 0101・0105、`docs/design/aggregates.md` |
| `internal/domain/outbox` | GitHub に送る操作の状態・承認の指紋・確かめた操作 `Verified`。payload の欄は指紋と違いの言葉に入れるか、わけを書いて外す | ADR 0100 |
| `internal/app` | ユースケースと、store・git・GitHub・時計のポート。cli・mcpserver に渡すのはエージェントの面 (`agent.go`) と読むだけのもの | ADR 0005 |
| `internal/readmodel` | 入り口が出す型 (`--json`・MCP・TUI)。文字列はすべて termsafe を通す | `docs/design/termsafe-text.md` |
| `internal/cli` | エージェント向けの CLI。書き手は常に `agent:cli` | `docs/cli.md` |
| `internal/tui` | ユーザーの TUI。書き手は常に `user:tui`。描画とキーのテストは偽 (`fake_test.go`) で書く | `docs/design/tui-views.md` |
| `internal/tui/late` | 裏で読んだ結果を、頼んだ場所と合うときだけ渡す型。TUI のメッセージ (`…Msg`) を足したら `late_msgs_test.go` の表に書く | |
| `internal/webui` | `yugao web` (ブラウザの承認) と鍵の登録のサーバー。書き手は `user:web`。`workspace`・`store` を import しない | ADR 0112・0114・0116、`docs/web.md` |
| `internal/webauthn` | WebAuthn の確かめ。challenge の新しさと sign count の保存は呼ぶ側 | ADR 0112 |
| `internal/mcpserver` | `yugao mcp`。書き手は `agent:mcp:<クライアントの名前>`。承認・送信の道具は持たない | ADR 0115、`docs/mcp.md` |
| `internal/chromehost` | `yugao chrome host` (Chrome の拡張の受け口)。書き手は `user:chrome` で、会話だけ。ページの中身を信用せず、残さない | ADR 0120 |
| `internal/chromeinstall` | `yugao chrome install`・`uninstall` と拡張 `ext/`。テストは一時の `HOME` だけで行う。import は `cmd/yugao` だけ | `docs/design/chrome-release-check.md` |
| `internal/ghsync` | GitHub と push の読み書きのポートの実装。adapter で `github` と `gitrepo` の両方を使うのはここだけ | |
| `internal/workspace` | リポジトリの登録 (`repos.toml`)・形と worktree の探し方。git を動かさない。import は `internal/wire` だけ | ADR 0111・0113 |
| `internal/ghq` | `ghq` を動かす。import は `internal/wire` だけ | |
| `internal/herdr` | 端末 `herdr` を動かし、エージェントの画面に一言を貼る (決まった 8 つだけ、やり直さない)。import は `internal/wire` だけ | `openspec/changes/archive/2026-12-26-agent-nudge/` |
| `internal/rex` | 端末 `rex` で、`internal/herdr` と同じことをする (決まった 8 つだけ)。import は `internal/wire` だけ | `openspec/changes/archive/2026-12-26-agent-nudge/design-rex.md` |
| `internal/approvalkey` | 承認に署名する鍵と、リポジトリの外に置く小さな記録 | ADR 0100 の 7 |
| `internal/filelock` | プロセスのあいだのファイルのロック | |
| `internal/localsock` | UNIX ソケットの土台 (`webui`・`tuiopen` が使う) | |
| `internal/tuiopen` | 動いている `yugao tui` に開く先・終了を頼む口。`tui` と互いに import しない | `openspec/changes/archive/2026-12-18-tui-open/` |
| `internal/wire` | adapter からユースケースを組み立てる | ADR 0003 |
| `internal/store` | リポジトリごとの SQLite | ADR 0106 |
| `internal/github` | GraphQL クライアント (GraphQL に無い PR の artifacts と stack の merge だけ REST)。入り口は import しない | ADR 0103 |
| `internal/gitrepo` | git を動かす。環境は `Environ` の 1 か所で決め、git を作るのは `gitCmd` だけ | ADR 0100・0106・0110・0118 |
| `internal/browser` | URL をブラウザで開く | |
| `internal/usercmd` | 利用者の設定 `[open] command` のコマンドを動かす (シェルも端末も渡さず、止めない)。import は `cmd/yugao` だけ | `openspec/changes/archive/2026-12-25-open-command/` |
| `internal/config` / `internal/settings` | `config.toml` の読み込みと、設定の型 | |
| `internal/mdrender` | Markdown を端末に描く | ADR 0107 |
| `internal/codelex` | 差分のコードを字句 (キーワード・文字列など) に分ける。chroma を使うのはここだけ。文は変えず、上限と期限を超えたら色なし | `openspec/changes/archive/2026-12-26-diff-reading/design-color.md` |
| `internal/termsafe` | 端末の制御文字などを取り除く。通した文の型 `Text` | `docs/design/termsafe-text.md` |
| `internal/textfit` | 安全にした後の文を 1 行に・n 文字までにする | |
| `internal/ratewindow` / `internal/strictjson` | 回数の上限 / JSON を厳しく読む (`json.NewDecoder` の代わり) | |
| `internal/safefile` | ほかの人が書き換えうる小さなファイルを読む (`os.Open`・`os.ReadFile` の代わり) | |
| `internal/repopath` | 確かめたリポジトリのパスの型 `Common`・`Top` | |
| `internal/i18n` | 日本語と英語の文言の組と、言語の決め方 | `openspec/changes/archive/2026-12-20-i18n/` |
| `internal/env` | 環境変数・`PATH`・ホームの読み口。`os.Getenv`・`exec.Command` を呼んでよいのはここだけ | |
| `internal/xdg` | 設定・データの置き場所 | |
| `internal/archtest` / `internal/testguard` | 層・依存・書き方の決まりの自動検証 / テストを本物のホームから隔てる | `docs/design/dependency-rules.md` |
| `internal/testsupport/*` | テスト専用の偽のサービスと道具 (`await`・`storefile`・`gitfixture`・`testenv` など)。`gitfixture` を使うパッケージは、`TestMain` のファイルの `init` で `gitfixture.ProcessEnv()` を呼ぶ | ADR 0123 |

層と依存の向きは ADR 0003 (`docs/design/adr/`)、表は `internal/archtest/rules_test.go`。新しいパッケージを作ったら、表に足す。

## 使い方のサイト

`site/` (VitePress) が、`docs/guide/` (手引き。日本語が原本、英語は `docs/en/guide/`) と `docs/*.md` を https://amasok.github.io/yugao/ にする。**文書を変えると、次のリリース (タグ `v*`) でサイトにも出る** (`.github/workflows/site.yml`。PR では作って確かめるだけ。待たずに出すのは `gh workflow run site`)。サイトだけの写しは作らない。`docs/design/`・`docs/requirements.md`・`openspec/` は載せない。

```sh
cd site && npm ci --ignore-scripts && npm run build && npm test   # 作る・リンク切れと検索の試験。見るのは npm run dev
npm run test:page   # ブラウザの中の動き (site/.vitepress/theme を変えたとき。npx playwright-core install chromium か YUGAO_CHROME_PATH)
go run -C scripts/helpkeys .   # キーの早見表 (docs/guide/keys.md) を `?` の一覧から書き直す。TUI のキーを変えたとき (-check でずれだけを見る)
```

初めて出す前に 1 回だけ、リポジトリの設定が要る: (1) Pages の Source を GitHub Actions にする。(2) environment `github-pages` の Deployment branches and tags に、タグ `v*` の許可を足す (無いとタグからの公開が断られる)。

検索の言い換えと重みは `site/lib/words.mjs`・`search.mjs`、試験の言葉は `site/test/search.test.mjs`。新しい手引きは `site/.vitepress/config.mjs` の目次にも足す。

## 確認コマンド

```sh
gofmt -l ./cmd ./internal   # 何も出なければよい
go build ./... && go vet ./...
go test -race ./internal/<pkg>/ -run '<テスト名>'   # 変えた所だけ。全体は PR の CI で回す
npm run -s spec:validate    # 仕様 (openspec/) を変えたとき
npm run -s chrome:test && npm run -s chrome:attack && npm run -s chrome:page   # 拡張 (internal/chromeinstall/ext) を変えたとき。npm ci --ignore-scripts と Chrome for Testing が要る (YUGAO_CHROME_PATH か npx playwright-core install chromium)
YUGAO_CHROME_TEST=1 go test ./internal/wire -run '^TestChromeBrowser$'   # 同じく、本物の受け口で
```

- **コミットの前に `gofmt -w` をかけ、`gofmt -l ./cmd ./internal` を空にする。** CI は gofmt を検査しない。
- `-timeout` や Bash の `timeout` は付けなくてよい。`.claude/settings.json` の `env` で、Bash の既定を 10 分、`go test` を 40 分 (CI と同じ) にしてある。
- 出力を読むときは `| grep -v '^ok\|no test files'` で失敗だけに絞る。
- CI は PR のときだけ ubuntu で回る (文書だけの変更では回らない): `go vet`、全体の `go test -race` (組は `scripts/test_shard.sh`、書いていないパッケージは `rest`。SQLite 本体の `-race` は週 1 回と手動の回だけ)、govulncheck、仕様の検証、`scripts/land_test.sh`、フックのテスト。macOS は週 1 回と手動 (`gh workflow run CI`)。main への push は、ビルドキャッシュを作るだけ (`ci-cache.yml`)。

## 守ること

- **機能は、設計を承認してから実装する。** 使い勝手が変わる機能の Issue は、いきなりコードを書かない。
  1. `openspec/changes/<変更>/` に proposal・design (画面のモック付き)・tasks・specs を書き、`openspec validate <変更> --strict` を通す。design.md は 25KB まで (`npm run spec:validate` が確かめる)。超えるなら `design-<段階>.md` に分ける。
  2. 名前を付けないレビューのサブエージェント 1 人に、観点 (使い勝手・データの安全性など) を並べて渡して見てもらい、high/medium を直す。レビューは 1 回で、直したあとの確認は high と medium の箇所だけを 1 人に見てもらう。
  3. リーダーが要点と「決めること」をユーザーに見せる。ユーザーが確かめたら、リーダーが `openspec/changes/<変更>/APPROVED` (日付と「ユーザー承認」) を置く。実装担当は自分で置かない。
  4. 実装・テスト・レビュー。
  - `scripts/hooks/openspec-guard.sh` が、APPROVED を足していないブランチでの `cmd/`・`internal/` の `.go` の書き換えを止める。止まらないのは、設計を main に取り込み済みの `<変更>-…` (例: `local-self-review-1-1`)、不具合の修正の `fix-<Issue 番号>`、`/mutation` の一時の `mut-<branch>` のブランチと、マージの途中。
- **`cmd/`・`internal/` の `.go` は Edit / Write で書き換える。** sed -i・リダイレクト・tee・python などシェルでの書き換えは、`scripts/hooks/no-shell-go-edit.sh` が止める。新しいファイルは Write、名前の変更は `git mv`、同じ直しがたくさんあるときは Edit の `replace_all`。`gofmt -w`・`git mv`・リポジトリの外への書き込みは通る。
- **信用できない入力を扱う変更は、レビューにセキュリティの観点を入れる。** 対象は、agent (MCP・CLI) からの入力、ファイル・パス、外の URL、GitHub から来た文字列 (PR の本文・コメント・差分・ファイル名)。大きさの上限、書き手の詐称、シンボリックリンク、端末の制御文字、GitHub (api.github.com) 以外へトークンを送らないことを見る。
- **リリースの前に、全体のセキュリティレビューを 1 回する** (名前を付けないサブエージェント)。
- **本物の GitHub に書き込まない。** テストは偽サーバー (`internal/testsupport/fakegithub`) を使い、ふだんのトークン (`gh auth token`)・`~/.config/yugao` に触らない。本物で確かめる必要があるときは、リーダーがユーザーに確かめてから、確認用のリポジトリだけで行う。
- **利用者のリポジトリの store (`<git の共通ディレクトリ>/yugao/yugao.db`、ふつうは `.git/yugao/yugao.db`) を、作業中のブランチのビルドで開かない。** スキーマが進んで、元に戻せなくなる。yugao のリポジトリの中で `yugao review …` を動かしても、ここの `.git/yugao/` ができる。動かして確かめるときは、一時ディレクトリに作ったリポジトリ (テストは `gitfixture`) の中で、`XDG_CONFIG_HOME` も一時ディレクトリに向ける。
- **マイグレーション** は `internal/store/schema.go` の末尾に足す。既にある項目は書き換えない。並行するブランチで番号がぶつかるので、取り込む順番はリーダーが決める。
- **GitHub から来た文字列は termsafe を通す。** 新しく表示やエラーメッセージに出すときも通す。主な通り道: store の driver (`termsafe_driver.go`)、JSON 列のデコード (`termsafe.Unmarshal`)、CLI の writer (`termsafe.Writer`)、エラーメッセージ (`internal/github` の `clip`)。
- **作業ツリーやブランチを扱う git は、確かめた設定の写しで動かす** ([ADR 0118](docs/design/adr/0118-checked-settings-git-dir.md))。
- **人に見せる文は、日本語と英語の組で書く** (`internal/i18n`)。
  - 組はパッケージの変数 (`var tFoo = i18n.New("…", "…")`、件数を持つ文は `NewN`・`ErrorfN`) で書き、文を足し合わせて作らない。GitHub から来た文字列は termsafe を通してから組に渡す。
  - 表示の文で分岐しない (値・sentinel・型で比べる)。エラーは `i18n.Errorf` で作り、表示する入り口が `i18n.Message(l, err)` で文にする。
  - 組の外に日本語を書かない。人に見せる文を持つパッケージを新しく作ったら、`internal/archtest/texts_test.go` の `noJapanesePackages` に足す。
  - 言語で変えないもの (JSON のキーと種類の値、コマンド・フラグ・道具の名前、GitHub に送る印) は組にしない。
  - テストの言語は `testguard` が `YUGAO_LANG=ja` に固定する。英語で確かめるテストは `i18n.SetDefaultForTests` を使い、並列のパッケージでは `archtest` の `serialTests` に入れる (プロセスの既定を変えるため)。エラーの文だけなら、既定を変えずに `i18n.Message(i18n.En, err)` で比べる。
- **テストで `sleep` を使わない** ([ADR 0123](docs/design/adr/0123-no-sleep-in-tests.md))。出来事を待つ・時計を進める・目印の操作を流す。使ってよいのは、知らせる手段が無いものを共通の道具 (`await`) で見直すときと、本物の時計でしか確かめられない代表だけで、わけを書く。
- **新しいパッケージには `testguard` を入れる** (`func TestMain(m *testing.M) { testguard.Main(m) }`)。
- **ユーザーに判断を押し付けない。** GitHub への反映の状態があいまいなとき (送れたか分からない、など) は、GitHub を見て自動で照合する。確かめられなければ保留にして、次に確かめ直す。ユーザーに聞くのは、どうしても決められないときだけ。
- **git**
  - commit や push は、頼まれたときだけ。
  - `git add -A` は使わず、ファイルを指定する (ほかの人の未コミットのファイルを巻き込むため)。
  - 並行して作業するときは `.worktrees/<branch>` に worktree を切る。
  - worktree に `node_modules` のリンクを置かない (`scripts/land.sh merge` が「未コミットの変更がある」として止まる)。openspec は PATH にあるので、`npm run -s spec:validate` はそのまま動く。
  - `git checkout -- .` や `reset --hard` は、自分専用の worktree の中でだけ使う。
- 依存を足すときは、理由をコミットメッセージに書く。
- **エージェントの署名**: コミット・PR・Issue (コメント含む) に必ず付ける。Claude Code は、system-reminder 指定の `Co-Authored-By` (`LAND_TRAILERS` にも) と `🤖 Generated with [Claude Code](https://claude.com/claude-code)`。Gemini は、`Co-Authored-By: Gemini (Antigravity) <noreply@google.com>` と `🤖 Generated with Gemini (Antigravity)`。セッション URL は載せない。
- PR の本文と Issue (コメント含む) は日本語で書く。コミットのメッセージと PR のタイトルは英語でよい。
- 個人の情報 (名前・メールアドレス) をファイル・Issue・PR に書かない。
- 使う人向けの文書は、日本語版 (README.ja.md・docs/*.md) が原本で、英語版 (README.md・docs/en/) はその翻訳。日本語版を変えたら、同じブランチで英語版も直す。設計の文書 (docs/requirements.md・docs/design/・openspec/) は日本語だけ。

## チームで作業するとき

進め方の決まりは `~/.claude/CLAUDE.md`。ここは yugao に固有のことだけ。

- 役割は `.claude/agents/` の `yugao-coder` / `yugao-tester` / `yugao-reviewer`。汎用の `coder` などより、こちらを使う。
- テストとレビューの両方を呼ぶのは、`store` / マイグレーション / GitHub への書き込み / セキュリティ / 複数層の変更に絞る。
- 全パッケージの `go test -race ./...` は手元で回さず、PR の CI に任せる (`scripts/land.sh` は `merge` も `pr` も build と vet だけ)。PR に入れるブランチは先にすべて `merge` してから、`pr` を 1 回流す。実装担当とテスト担当は、変えたパッケージだけを回し、重い `internal/tui` と `internal/wire` は `-run` で絞る。
- 同じ文書 (docs/*.md など) を書き換える作業を並行させない。並行するなら、文書は片方のブランチにまとめる。
- スキル: `/land` (取り込み・確認・PR。様子は `scripts/land.sh status`)、`/issue` (Issue を作る)、`/mutation` (テストの強さを確かめる)。
