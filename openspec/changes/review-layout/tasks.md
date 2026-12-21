# タスク

設計のレビューと利用者の確認 (`APPROVED`) の後に実装する。7 つの段に分け、1 段 1 PR にする (段ごとに担当を替える)。順番と前提は design.md 6 章。変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。文書は日本語版と `docs/en/` を同じコミットで。

## 1. 差分の行の下にスレッドを枠で出す (読むだけ、#248、design-diff.md 2〜3・5 章)

- [ ] 1.1 `internal/tui/threadcard.go` (新): `threadFlow` (コメント・今の下書きと案の並び。案は最後) と `cardLines(m, th, flow, opt)` (枠の行と枠ごとの範囲。`opt`: 幅・字下げ・畳む・長いスレッドの切り方 (初め 1・最後 2・本文 12 行・案 20 行)・選んでいる枠)。中で `commentbox.go` の `boxLines`・`framedBody` を使う
- [ ] 1.2 `internal/tui/diff.go`: `row` に `rowCard` と `block`、`diffState` に開き方の map (変更・スレッドごと、`ovGen` を越えて残す)。`build` で `threadRows` を `cardLines` に替え、枠の左を 13 桁目 (幅 60 未満は 2) にそろえる。範囲のスレッドの線 (`renderRow` の番号の間)。差分の外のスレッドを行の順の hunk の間に帯つきで (中身は段 2)。outdated の帯をファイルの最後に。PR 全体の案内の行・ファイルのコメント。`groupRows` を消す
- [ ] 1.3 `internal/tui/diff.go` の `key`: `z` (カーソルのスレッド / 行の下のスレッド)・`Z` (全部)。`}`/`{` が畳んだスレッド・差分の外・outdated にも止まる。畳んだときにカーソルが枠の中なら見出しへ
- [ ] 1.4 `internal/tui/diff_tree.go`: `threadRowText` を見出しの 1 行だけに。`threadHead` の並びを design-diff.md 2.1 の順に
- [ ] 1.5 文: `internal/tui/text_read.go` (`tGroupOutdated`・`tGroupLost`・`tGroupFile` の書き直し、`tDiffPRWide`・`tDiffOutside`・`tCardMore`・`tCardCut`・`tDiffNoThreadHere`、`tDiffKeys` の `z`・`Z`)、`internal/tui/help_screens_text.go` の `tDiffHelp`
- [ ] 1.6 文書: `docs/tui.md` (キーの表の差分の行・「差分のタブ」) と `docs/en/tui.md`。リリースノート用に `z` の意味の変化をコミットメッセージに書く
- [ ] 1.7 テスト: design-diff.md 6 章の描画とキー。`scripts/demodata/screenshot.tape` で `docs/images/tui-diff.png` と英語版を撮り直す

## 2. outdated のスレッドの元の行と差分の外の行の中身 (#248、design-diff.md 2.5・2.6)

- [ ] 2.1 `internal/app/sourcelines.go` (新): `Query.SourceLines(ctx, viewer, change, oid, path, start, end)`。oid は変更の base..head の範囲かその変更のスレッドの `commit_oid` だけ、`gitrepo` の読む git で blob を読み `objcheck` で確かめ、1 MiB・8 行で切る。`readmodel.SourceLines` (新) は termsafe を通す。`internal/tui/ports.go` の Query の interface に足す
- [ ] 2.2 `internal/tui/diff.go`: outdated を開いたときと差分の外の帯で、`SourceLines` を goroutine で読み、(oid, path, start, end) で覚える。読み中・読めないときの文 (`text_read.go`)
- [ ] 2.3 テスト: 偽の git で元の行・読めないとき・範囲の外の oid を断る・1 MiB・バイナリ。TUI の描画

## 3. その場の操作とスレッドの会話 (#248、design-diff.md 4 章・design-thread.md 2 章)

- [ ] 3.1 `internal/app/converse.go`: `SayInput.Thread`。スレッドの変更と書き手が読めるかを確かめ、`path`・`line` をスレッドの位置から入れる。`path`/`line` と一緒は断る。store の `InsertMessage` は `thread_id` を書く (`internal/store/agent.go`)
- [ ] 3.2 `internal/tui/threadcard.go`: 流れにスレッドの発言 (`thread_id` が一致するもの・範囲を指した古い発言) と記録を時刻の順に足す
- [ ] 3.3 `internal/tui/diff.go` の `key`: スレッドの中の `r` (`replyTo`)・`i` (`openSay` に `Thread`、渡さない印の y/N)・`a`/`e`/`x` (`actOnProposal`、選んでいる案)・`tab`・`X` (`resolveThread`)・`m`。差分の行の上では「スレッドの上で押します」。会話の欄 (`paneKey`) はスレッドの外だけ。入力欄はスレッドの枠の下 (`underAt` を枠の最後の行に)
- [ ] 3.4 `internal/tui/thread.go`: スレッドの画面の本文を `cardLines` の全部 (切らない) に。`i` を足す
- [ ] 3.5 文: `text_read.go`・`agent.go` (`tConvAskThread`・`tConvGiveFirst` など)、`help_screens_text.go` の `tDiffHelp`・スレッドの画面の help。文書 `docs/tui.md`・`docs/en/tui.md`
- [ ] 3.6 テスト: design-diff.md 6 章の段 3、design-thread.md 8 章の段 3

## 4. agent の口の `thread` (#248、design-thread.md 2.4・5 章)

agent-watch の段 1 (`list_messages` の `wait_sec`) を取り込んだ後に始める。

- [ ] 4.1 `internal/app/converse.go`: `Query.Messages` に `thread` の絞り (agent は渡したスレッドだけ。ほかは `ErrThreadNotFound` と同じ)。agent-watch の `WaitMessages` にも `thread` を渡し、そのスレッドの人の発言だけで返す
- [ ] 4.2 `internal/mcpserver/tools.go`: `PostMessageInput.Thread`・`ListMessagesInput.Thread`。`text_tools.go`・`text_schema.go` の説明 (1 文ずつ)、`server.go` の instructions に 2 行 (design-thread.md 2.4)。`internal/mcpserver/testdata/*.golden.json` を作り直す
- [ ] 4.3 `internal/cli/agent.go`: `agent say --thread`・`agent messages --thread`。`text_help_agent.go`
- [ ] 4.4 `cmd/yugao/parity_test.go` の行。#240 の instructions と説明の上限のテスト (`budget_test.go`) が通ること
- [ ] 4.5 文書: `docs/mcp.md`・`docs/agents.md`・`docs/cli.md` と英語版
- [ ] 4.6 テスト: design-thread.md 8 章の段 4

## 5. agent タブをスレッドの一覧にする (#249、design-agent.md)

#247 と段 3 の後に始める。

- [ ] 5.1 `internal/tui/agent.go`: `agentEntries` (新、段の分け方)・`threadListLines` (一覧)・右の流れ (`codeLines` と `cardLines`、outdated は段 2 の元の行)。`agentTab.sel` をスレッド、`back` を流れの送りに。`picked` はスレッドの選んでいる案
- [ ] 5.2 `internal/tui/agent.go` の `key`: `j`/`k`・`]p`/`[p` (見出しを飛ばす)・`ctrl+d`/`ctrl+u`・`gg`/`G` (流れ)・`enter`/`d` (差分のスレッドへ、`navPlace` にスレッド)・`i`・`r`・`a`/`e`/`x`/`tab`
- [ ] 5.3 `internal/tui/agent.go` の `paneLines`: 変更全体の会話と見ているファイルの受け入れ待ちのスレッドの一覧に (design-agent.md 5 章)。ダッシュボードのプレビュー (`dash_preview.go`) が `]p`/`[p` で選ぶこと
- [ ] 5.4 文: `agent.go` の `tConvKeys`・`tConvHelp`・`tConvProposals`、段の見出しと行の右の文。文書 `docs/tui.md` の「agent との会話」・`docs/en/tui.md`
- [ ] 5.5 テスト: design-agent.md 7 章

## 6. 案の版と対応案 (#248、design-thread.md 3・4・6 章)

agent-watch のマイグレーション 26 を取り込んだ後に始める (番号はリーダーが決める)。

- [ ] 6.1 `internal/store/schema.go` の末尾: `thread_plans`・`proposal_versions`・`gh_replies.version` (design-thread.md 6 章)。`internal/store/plan.go` (新): 対応案の置く・書き直す・受け入れる・消す、版の写しと 20 版の刈り込み
- [ ] 6.2 `internal/domain/review`: 対応案の型と決まり (16 KiB・受け入れた案は agent が書き換えられない)。`internal/domain/actor`: `OpAcceptPlan`・`OpDiscardPlan` (人だけ)
- [ ] 6.3 `internal/app/reply.go`: `DraftReplyFor` に `plan` (どちらかは要る、1 つの Tx)、返信案の書き直しで版を写す。`internal/app/plan.go` (新): `AcceptPlan`・`EditPlan`・`DiscardPlan` (人だけ)。`internal/app/converse.go` の `Drafts` に `kind: plan` と `version`
- [ ] 6.4 `internal/readmodel`: `Plan`・`DraftItem.Version`・`Thread.Plan`
- [ ] 6.5 `internal/mcpserver/tools.go`: `DraftReplyInput.Plan` (`body` を省けるように)、説明。`internal/cli/thread.go`: `thread draft-reply --plan-file`。`cmd/yugao/parity_test.go`。golden を作り直す
- [ ] 6.6 `internal/tui/threadcard.go`: 対応案の枠と版の見出し。`a`/`e`/`x`/`tab` が対応案にも効く (`actOnProposal` を案の種類で分ける)。スレッドの画面に前の版 (畳んだ 1 行、`enter` で開く)
- [ ] 6.7 文書: `docs/mcp.md`・`docs/agents.md`・`docs/cli.md`・`docs/tui.md` と英語版
- [ ] 6.8 テスト: design-thread.md 8 章の段 6

## 7. 対応案と修正コミット (#248、design-thread.md 4.3)

- [ ] 7.1 `internal/app`: スレッドの読みで、対応案の `accepted_at` の後に結ばれた `fix_links` を `Plan.Fixes` に分ける。`internal/readmodel` の `Plan.Fixes`
- [ ] 7.2 `internal/tui/threadcard.go`: 受け入れた対応案の下に「この案のあとの修正」。agent-watch の見張りがあれば「agent は見張っていません」
- [ ] 7.3 文書: `docs/tui.md`・`docs/agents.md` と英語版 (対応案を受け入れたら agent が直して trailer で結ぶ流れ)
- [ ] 7.4 テスト: design-thread.md 8 章の段 7
