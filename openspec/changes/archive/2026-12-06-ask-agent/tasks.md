# タスク

設計のレビューと、利用者の確認 (`APPROVED`) のあとに実装する。段ごとに PR を分ける (design.md 1 章)。どの段も `go build ./... && go vet ./...` と変えたパッケージの `go test -race` が通る単位にする。リポジトリは `gitfixture`、`XDG_CONFIG_HOME` は一時ディレクトリにし、利用者の store と設定に触らない。asagao の `internal/agentask`・`internal/privfile` を写すときは、写したファイルの頭のコメントに「asagao の同じファイルから写した」と書く。

## 1. 設定・まとめた文章・コマンドでの受け渡し・CLI・MCP

- [x] 1.1 settings: `internal/settings/settings.go` に `AgentConfig` (`Command []string`・`ExchangeDir string`・`Timeout string`) と `Config.Agent` (`toml:"agent"`)・`Config.AgentRefused string`、`AgentConfig.TimeoutDuration()`・`ExpandedExchangeDir()`
- [x] 1.2 config: asagao の `internal/config/agent.go` (`validateAgent`・`checkSbx`) と settings の `ExpandedCommand` を写し、`internal/config/config.go` の `validate` から呼ぶ。`[agent]` の検査 (両方・空・NUL・相対パスの先頭・`timeout` の範囲・sbx の `-i` なしと `-t` あり。design.md 2 章)。`LoadFile` で `command` があるとき、設定ファイルの持ち主と `g+w`/`o+w` を見て、だめなら `Command` を空にして `AgentRefused` に理由を残す (unix だけ)
- [x] 1.3 app: 新しい `internal/app/ask.go` に `AskTarget`・`AskRange`・`AskInput`・`(*Query).AskText` (design.md 3 章。`Detail`・`Thread`・`OriginCode`・`DiffRange` (範囲の種類つき)・修正コミットの差分で読み、見せる決まりは今の読み取りに任せる。印の乱数、外部の印、200 KiB の省き方)、質問を整える `askQuestion`。乱数は app のポートか `crypto/rand` を app で使う (app は domain でないので使える)
- [x] 1.4 agentask: 新しい `internal/agentask` (asagao から `agentask.go`・`command_unix.go`・`command_other.go` を写す。`dropEnv` に `YUGAO_` を足す。`testmain_test.go` に `testguard`。design-command.md 4 章)
- [x] 1.5 archtest: `internal/archtest/rules_test.go` の `layers` に `"internal/agentask": layerAdapter`、`entryAdapters` に `internal/agentask`。CLAUDE.md のパッケージの表に足す
- [x] 1.6 wire: asagao の `internal/wire/agent.go` を写し、`internal/wire` に `Asker(cfg settings.Config) (agentask.Asker, error)` (`[agent]` がない・`AgentRefused`・段 1 の `exchange_dir` だけ、をそれぞれの文で断る)
- [x] 1.7 CLI: 新しい `internal/cli/ask.go` に `review ask` (`--thread`・`--path`・`--line`・`--start-line`・`--side`・`--question`、標準入力の質問)。`internal/cli/review.go` の `review` のコマンドに登録。設定のコマンドは動かさない
- [x] 1.8 MCP: 新しい `internal/mcpserver/prompt.go` にプロンプト `ask_review` (材料を入れず、質問・引けた id・決まった文だけ。design-entry.md 7 章。引数の指すものは `Query.Summary`・`Thread`・`DiffRange` で引けることを確かめる)、`server.go` でサーバーに登録。道具の数は 14 のまま
- [x] 1.9 テスト (design-entry.md 10 章の段 1)

## 2. 共有フォルダでの受け渡し

- [x] 2.1 privfile: 新しい `internal/privfile` (asagao の `dir.go` から `Dir`・`OpenDirAs`・`Create`・`ReadFile`・`Lstat`・`Remove`・`Sweep`・`Path`、`owner_unix.go`・`owner_other.go`。`--out-dir` 用のものは写さない。`testguard`)。archtest の `layers` に `layerAdapter`、`adapterImports` に `"internal/agentask": {"internal/privfile"}`、CLAUDE.md の表
- [x] 2.2 agentask: 新しい `internal/agentask/folder.go` (asagao の `NewFolder` を写す。一時ファイルの名前は `.yugao-tmp-*`)
- [x] 2.3 wire: `wire.Asker` で `exchange_dir` のとき `privfile.OpenDirAs(dir, xdg.OwnDirs(), 呼び名)` を質問のたびに通す `NewFolder`
- [x] 2.4 テスト (design-entry.md 10 章の段 2)

## 3. TUI と文書

- [x] 3.1 つなぐ: `internal/tui` の `Options` に `Asker agentask.Asker`・`AskerErr error`・`AskerName string` (見出しに出すコマンドの名前)。`cmd/yugao` で `wire.Asker` から渡す
- [x] 3.2 キー: `internal/tui/overview.go` の `overviewKey`、`diff.go` の `diffKey`、`thread.go` の `threadKey`、`response.go` の対応の画面のキーに `A`。各画面の下のキーの案内と `?` の一覧 (`tui.go`) に `A 相談 (<コマンドの名前>)`
- [x] 3.3 入力欄: `internal/tui/input.go` の `inputKind` に `inAsk`、`inputState.ask` (材料 `app.AskTarget`)、`save` で `inAsk` のときは保存せず `startAsk`、案内の行を「ctrl+s 送る」に
- [x] 3.4 新しい `internal/tui/agentask.go` (写し元は asagao の `internal/tui/ask.go`): `askState` (材料・質問・`context` の止め方・始めた時刻・答え・失敗)、`startAsk` (`AskText` → `Asker.Ask` を `tea.Cmd` で)、`askDoneMsg`、画面 `scrAsk` の待つ・答えの描画 (`mdrender`) とキー (`j`/`k`・`d`・`a`・`esc`)、質問ごとの `seq` と前の `Ask` が戻るまで新しい質問を断る `askRuns`、`internal/tui/tui.go` の `Run` で `Program.Run` が戻ったあとに残りを止めて最大 5 秒待つ。差分の `A` 用の `askTarget` (`lineTarget` から選び方を共通の関数に分け、質問用の断る文。修正コミットの差分では見ているスレッド)。`m.ask` (y/N の確かめ) と名前がぶつからないようにする
- [x] 3.5 下書き: `d` で、GitHub のスレッドは `inGHReply`、ローカルは `inReply` の入力欄を `initial` = 答え (上限で切る) で開く。`ReplyDraft` があれば `m.ask` で確かめる。保存したら `scrAsk` を閉じる (design.md 6 章)
- [x] 3.6 文書: docs/agents.md (設定の例、ホストの例の引数の意味と限界、sbx の `-i`・`--no-input`、子が残りうる限界、共有フォルダと受け手のスクリプト、付け替えの約束、持ち主の前提)、docs/tui.md (`A`・答えの画面・`d`、`d` で保存した返信は書き手が利用者になること)、docs/cli.md (`review ask`、見えるものだけ、リポジトリの外で道具なしの例)、docs/mcp.md (`ask_review` と、答えるエージェントが道具を持つこと)
- [x] 3.7 テスト (design-entry.md 10 章の段 3)
