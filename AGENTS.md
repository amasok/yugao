# yugao (エージェント向けルール)

GitHub の PR レビューを、エージェントとユーザーがまず「ローカルで」行い、ユーザーが承認したものだけを GitHub に反映する Go 製ツール。TUI (Bubble Tea v2)・CLI (cobra)・MCP サーバー (stdio) の 3 つの入り口を持つ。

> [CLAUDE.md](./CLAUDE.md) とルールを揃えた共通ルールです。Antigravity / Gemini 系のエージェントでも読み込まれます。パッケージの表と細かい決まりは CLAUDE.md を正とします。

## 応答・進行ルール

- **ユーザーへの返事は日本語**で簡潔に行う。
- **途中経過をユーザーに中継しない。** サブエージェント同士のやりとりや待機通知は中継せず、ユーザーに話すのは「ユーザーの判断が要るとき」「聞かれたとき」「作業が一通り終わったとき」だけにする。
- **ユーザーに判断を押し付けない。** GitHub への反映の状態があいまいなときは GitHub を見て自動で照合し、確かめられなければ保留にして次に確かめ直す。ユーザーに聞くのは、どうしても決められないときだけ。

## 確認コマンド

```sh
gofmt -l ./cmd ./internal   # 何も出なければよい
go build ./... && go vet ./...
go test -race ./internal/<pkg>/ -run '<テスト名>'   # 変えた所だけ。全体は PR の CI で回す
npm run -s spec:validate    # 仕様を変えたとき
```

- **コミットの前に `gofmt -w` をかける。** CI は gofmt を検査しない。
- 出力を読むときは `| grep -v '^ok\|no test files'` で失敗だけに絞る。
- CI は PR のときだけ ubuntu で回る (文書のみでは回らない)。

## 厳守事項

- **機能は、設計 (`openspec/changes/<変更>/`) をユーザーが承認してから実装する。** 承認の印 `APPROVED` はリーダーが置く。不具合の修正はブランチ名を `fix-<Issue 番号>` にする。
- **`.go` は編集ツールで書き換える。** sed -i・リダイレクト・python の書き込みなど、シェルでの書き換えはしない。
- **本物の GitHub に書き込まない。** テストは `httptest` の偽サーバー (`internal/testsupport/fakegithub`) を使う。
- **利用者のリポジトリの store (`<git の共通ディレクトリ>/yugao/yugao.db`) を、作業中ブランチのビルドで開かない。** スキーマが進むと元に戻せない。動作確認は一時ディレクトリに作ったリポジトリの中で行い、`XDG_CONFIG_HOME` も一時ディレクトリに向ける。
- **マイグレーション** は `internal/store/schema.go` の `migrations` 末尾に足す。取り込み順はリーダーが管理する。
- **GitHub から来た文字列は `termsafe` を通す。** トークンは api.github.com 以外に送らない。
- **信用できない入力を扱う変更は、セキュリティの観点でレビューする。**
- **新規パッケージには `testguard` を入れる** (`internal/archtest/guard_test.go` が全パッケージの `TestMain` を確かめる)。
- **git**
  - `commit` や `push` は、頼まれたときだけ。
  - `git add -A` は禁止。ファイルを明示的に指定してステージする。
  - 並行作業は `.worktrees/<branch>` に worktree を切る。
  - `git checkout -- .` や `reset --hard` は自分専用の worktree 内でだけ使う。
- 依存パッケージを追加するときは、理由をコミットメッセージに書く。
- **エージェントの署名**: `git log`・PR・Issue でどのエージェントが書いたか判別できるよう、以下を必ず付ける。
  - **コミット / マージコミット**: メッセージ末尾に `Co-Authored-By: Gemini (Antigravity) <noreply@google.com>` を付ける (`scripts/land.sh merge` では `LAND_TRAILERS` で渡す)。Claude Code の場合は system-reminder 指定の `Co-Authored-By: Claude ...` を付ける。
  - **PR / Issue / Issue コメント**: 本文末尾に `🤖 Generated with Gemini (Antigravity)` (Claude Code の場合は `🤖 Generated with [Claude Code](https://claude.com/claude-code)`) を付ける。
- 個人の情報 (名前・メールアドレス) をファイル・Issue・PR に書かない。

## 役割とスキル

- 役割の定義は `.claude/agents/` (`yugao-coder`・`yugao-tester`・`yugao-reviewer`)。
- 手順は `.claude/skills/` にある。
  - `land`: `scripts/land.sh` によるブランチ取り込み・検証・PR 作成
  - `issue`: GitHub Issue の作成テンプレートと重複確認手順
  - `mutation`: 一時 worktree での mutation テスト手順
- 同時に動かすのは 2 本までを目安にし、3 名の編成 (実装・テスト・レビュー) は store・マイグレーション・GitHub への書き込み・セキュリティ・複数層の変更に限る。
- 全パッケージの `go test -race ./...` は手元で回さず PR の CI に任せる。作業中は変更したパッケージだけを回し、重い `internal/tui` と `internal/wire` は `-run` で絞る。
