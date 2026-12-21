# タスク

設計のレビューと利用者の確認 (`APPROVED`) の後に実装する。7 つの段に分け、1 段 1 PR にする (段ごとに担当を替える)。順番と前提は design.md 6 章。変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。文書は日本語版と `docs/en/` を同じコミットで。

## 1. 差分の行の下にスレッドを枠で出す (読むだけ、#248、design-diff.md 2〜3・5 章)

- [x] 1.1 `internal/tui/threadcard.go` (新): `threadFlow` (コメント・今の下書きと案の並び。案は最後) と `cardLines(m, th, flow, opt)` (枠の行と枠ごとの範囲。`opt`: 幅・字下げ・畳む・長いスレッドの切り方 (初め 1・最後 2・本文 12 行・案 20 行)・選んでいる枠)。中で `commentbox.go` の `boxLines`・`framedBody` を使う
- [x] 1.2 `internal/tui/diff.go`: `row` に `rowCard` と `block`、`diffState.folds` (開き方の map。今の `open` とは別、変更・スレッドごと、`ovGen` を越えて残す)。`row` と `rowID` (`idOf`) に `block` (流れの要素の id) と `nth` (枠の中の行) を持たせ、作り直してもカーソルが同じ枠の同じ行に残るように。`build` の鍵に開き方の世代・`m.raw` を足す (段 3 で `m.conv.key`)。選んでいる枠の印は描くときに付け、`j`/`k` で作り直さない。`build` で `threadRows` を `cardLines` に替え、枠の左を 14 桁目 (幅 60 未満は 2。5 桁の番号はずらす) にそろえる。範囲のスレッドの線 (`renderRow` の新番号の後、`glyph.go` に `RangeBar`)。差分の外のスレッドを行の順の hunk の間に帯つきで (中身は段 2)。outdated の帯をファイルの最後に。PR 全体の案内の行・ファイルのコメント。`groupRows` を消す
- [x] 1.3 `internal/tui/diff.go` の `key`: `z` (カーソルのスレッド / 行の下のスレッド)・`Z` (全部)。`}`/`{` が畳んだスレッド・差分の外・outdated にも止まる。畳んだときにカーソルが枠の中なら見出しへ
- [x] 1.4 `internal/tui/diff_tree.go`: `threadRowText` を見出しの 1 行だけに。`threadHead` の並びを design-diff.md 2.1 の順に
- [x] 1.5 文: `internal/tui/text_read.go` (`tGroupOutdated`・`tGroupLost`・`tGroupFile` の書き直し、`tDiffPRWide`・`tDiffOutside`・`tCardMore`・`tCardCut`・`tDiffNoThreadHere`、`tDiffKeys` の `z`・`Z`)、`internal/tui/help_screens_text.go` の `tDiffHelp`
- [x] 1.6 文書: `docs/tui.md` (キーの表の差分の行・「差分のタブ」) と `docs/en/tui.md`。リリースノート用に `z` の意味の変化をコミットメッセージに書く
- [x] 1.7 テスト: design-diff.md 6 章の描画とキー。`scripts/demodata/screenshot.tape` で `docs/images/tui-diff.png` と英語版を撮り直す

## 2. outdated のスレッドの元の行と差分の外の行の中身 (#248、design-diff.md 2.5・2.6)

- [x] 2.1 `internal/app/origincode.go`: 今の `OriginCode` の読みを分け、差分の外の行を head の oid と今の path から読む `Query.HeadCode(ctx, viewer, thread)` (新、同じ確かめ: `HasCommit`・1 MiB・RIGHT だけ) を足す。`internal/tui/ports.go` の Query の interface に足す
- [x] 2.2 `internal/tui/diff.go`: outdated を開いたときに `OriginCode`、差分の外の帯で `HeadCode` を goroutine で読み、スレッドの id と `ovGen` で覚える (`build` の鍵に読みの世代)。読み中・読めないときの文 (`text_read.go`)
- [x] 2.3 テスト: outdated の元の行が `OriginCode` と同じ (RIGHT・LEFT・名前の変わったファイル)・読めないとき・差分の外の head の行・LEFT の差分の外は帯だけ。TUI の描画

## 3. その場の操作とスレッドの会話 (#248、design-diff.md 4 章・design-thread.md 2 章・design-local.md)

- [x] 3.1 `internal/app/converse.go`: `SayInput.Thread`・`SayInput.Show` (人だけ)。agent は `draftReachable` で確かめ、人は届かないスレッドなら `ErrThreadNotShown` を返し、`Show` のときは同じ Tx で `ShowGitHubComments(th, HandedComments(...))` と渡さない印を `auto` に (`requests.go` と同じ、番とラウンドは動かさない)。`path`・`line` はスレッドの今の位置から (outdated は入れない)。`path`/`line` と一緒は断る。store の `InsertMessage` は `thread_id` を書く (`internal/store/agent.go`)
- [x] 3.1b ローカルのスレッド (design-local.md 3・5・6 章): `internal/domain/review` に `TalkState` (新、4 つの状態。対応案は段 6 で足す) と、ローカルのスレッドの `NeedsAgent` を `TalkState` の「agent の返事待ち」にそろえる (会話の発言を受ける)。`internal/app/converse.go`: ローカルのスレッドの人の `Say` は届くかを聞かず、`resolved`・`addressed` を `open` に戻す。下書きのあるスレッドは `ErrThreadHasDrafts`、`Show` で同じ Tx の中で下書きを `sent_local` (今のラウンド) に。`internal/app/review.go`: `StartThread` (新、人だけ。スレッドの行と初めの `say` を 1 つの Tx、上限を数える)。届くかを `agentReaches` (新) 1 つにし、`draftReachable`・`Reply`・`MarkAddressed` (`addressed.go`)・`OriginCode` (`origincode.go`)・`diff.go`・`githubThread` (`reply.go`) と、読みの `changeView.visible`・`Query.Thread`・`visibleToAnyAgent` (`query.go`) で使う (ローカルは見えるコメントか人の `say` があれば届く。人には下書きだけのものも)。`Say` に `checkLocal`。`DeleteDraft` は会話のあるスレッドを消さない (対応案だけが残るスレッドは、対応案ごと消える。agent は人の下書きだけのスレッドに案を置けないので、今の口からは起きない)。全体のコメント (`inWhole`) と PR のあとの自分の PR の新しい行 (`WriteLineMemo` の代わり) も `StartThread`。番・ラウンドは変えない (design-local.md 3・4 章)
- [x] 3.1c ローカルのスレッドの状態の出どころを `TalkState` に: `review.ThreadStatus`・`readmodel.FromThread` の `NeedsAgent`・`internal/app/board.go`・`internal/store/readonly_states.go` の `dashCounts` (会話・頼みごと・修正を読む)・`internal/tui/diff_tree.go` の `statusMarks`・`stateWord`。会話だけのスレッドの頭の文・書き手・時刻・件数 (`firstLine`・`threadWho`・`firstTime`・`cardFolded`・`commentCount`) を初めの `say` と合計から (design-local.md 6.1)
- [x] 3.2 `internal/tui/threadcard.go`: 流れにスレッドの発言 (`thread_id` が一致するもの・範囲を指した古い発言) と記録を時刻の順に足す
- [x] 3.3 `internal/tui/diff.go` の `key`: スレッドの中の `r` (ローカルは `openSay` に `Thread`・下書きの y/N、ほかは `replyTo`)・`i` (GitHub は `openSay` に `Thread`・渡さない印の y/N、ローカルは `r` と同じ)・差分の行の `c` (PR の前の自分の変更は `StartThread`)・見出しの状態 (ローカルは `TalkState` の 4 つ、番とラウンドを出さない)・`a`/`e`/`x` (`actOnProposal`、選んでいる案)・`tab`・`X` (`resolveThread`)・`m`。差分の行の上では「スレッドの上で押します」。会話の欄 (`paneKey`) はスレッドの外だけ。入力欄はスレッドの枠の下 (`underAt` を枠の最後の行に)
- [x] 3.4 `internal/tui/thread.go`: スレッドの画面の本文を `cardLines` の全部 (切らない) に。`r` を会話に書く口にし、`i` は `r` と同じ、`X` は解決 / 開き直す (`x` と同じ)。段 6 で `a`/`e` を対応案に (ローカルのスレッドの画面、design-local.md 3 章)。`internal/tui/response.go` (対応の画面、GitHub のスレッドの `enter` の先): 流れを `cardLines` で出し、`Q` を `i` と同じスレッドの質問に替え、`i` を足す (design-thread.md 2.5)
- [x] 3.5 文: `text_read.go`・`agent.go` (`tConvAskThread`・`tConvGiveFirst`・ローカルの 4 つの状態・下書きの y/N など)、PR の確認の画面の 1 行 (`internal/readmodel/text.go` の `tNoteUnresolved`・`PublishNotes` を design-local.md 7 章の形に。偽は `internal/tui/fake_github_test.go`)、key-hints の design-screens.md 1.4・1.7 の段 3 の後の行、`help_screens_text.go` の `tDiffHelp`・スレッドの画面の help。文書 `docs/tui.md`・`docs/en/tui.md`
- [x] 3.6 テスト: design-diff.md 6 章の段 3、design-thread.md 8 章の段 3、design-local.md 9 章の段 3。`openspec/specs/local-review` の「ユーザーのコメントは渡すまで下書き」「エージェントに渡す」の今のテストが、今までの下書きで通ること

## 4. agent の口の `thread` (#248、design-thread.md 2.6・5 章)

段 3 の後に始め、段 3 と同じリリースに入れる。agent-watch は待たない。

- [x] 4.1 `internal/app/converse.go`: `Query.Messages` に `thread` の絞り (agent は `draftReachable` のスレッドだけ。ほかは `ErrThreadNotFound` と同じ)。`thread` が無いときも、agent には届かないスレッドの発言を出さず `hidden` に数える (`readmodel.Messages.Hidden`、新)。agent-watch の `WaitMessages` (実装済み) に `thread` を渡し、そのスレッドの人の発言だけで返す
- [x] 4.2 `internal/mcpserver/tools.go`: `PostMessageInput.Thread`・`ListMessagesInput.Thread`。`text_tools.go`・`text_schema.go` の説明 (1 文ずつ)、`server.go` の instructions に 3 行 (design-thread.md 2.6 の 2 行と design-local.md 4 章の 1 行)。`list_threads` のスレッドに `messages` (`readmodel.Thread.Messages`、会話だけのローカルのスレッドも出す)。`internal/mcpserver/testdata/*.golden.json` を作り直す
- [x] 4.3 `internal/cli/agent.go`: `agent say --thread`・`agent messages --thread`。`text_help_agent.go`
- [x] 4.4 `cmd/yugao/parity_test.go` の行。#240 の instructions と説明の上限のテスト (`budget_test.go`) が通ること
- [x] 4.5 文書: `docs/mcp.md`・`docs/agents.md`・`docs/cli.md` と英語版
- [x] 4.6 テスト: design-thread.md 8 章の段 4、design-local.md 9 章の段 4

## 5. agent タブをスレッドの一覧にする (#249、design-agent.md)

#247 と段 3 の後に始める。

- [x] 5.1 `internal/tui/agent.go`: `agentEntries` (新、段の分け方。`review.TalkState` で 4 つの段)・`threadListLines` (一覧)・右の流れ (`codeLines` と `cardLines`、outdated は段 2 の元の行)。`agentTab.sel` をスレッド、`back` を流れの送りに。`picked` はスレッドの選んでいる案
- [x] 5.2 `internal/tui/agent.go` の `key`: `j`/`k`・`]p`/`[p` (見出しを飛ばす)・`ctrl+d`/`ctrl+u`・`gg`/`G` (流れ)・`enter`/`d` (差分のスレッドへ、`navPlace` にスレッド)・`i`・`r`・`a`/`e`/`x`/`tab`・ローカルのスレッドの `X` (解決 / 開き直す)
- [x] 5.3 `internal/tui/agent.go` の `paneLines`: 変更全体の会話と見ているファイルの受け入れ待ちのスレッドの一覧に (design-agent.md 5 章)。ダッシュボードのプレビュー (`dash_preview.go`) が `]p`/`[p` で選ぶこと
- [x] 5.4 文: `agent.go` の `tConvKeys`・`tConvHelp`・`tConvProposals`、段の見出しと行の右の文。文書 `docs/tui.md` の「agent との会話」・`docs/en/tui.md`
- [x] 5.5 テスト: design-agent.md 7 章

## 6. 案の版と対応案 (#248、design-thread.md 3・4・6 章)

agent-watch のマイグレーション 26 を取り込んだ後に始める (番号はリーダーが決める)。

- [x] 6.1 `internal/store/schema.go` の末尾: `thread_plans`・`proposal_versions`・`gh_replies.version`・`agent_messages.proposal_kind`・`proposal_version` (design-thread.md 6 章)。`internal/store/plan.go` (新): 対応案の置く・書き直す・受け入れる・消す、版の写し (書き直しと捨てるの両方) と 20 版の刈り込み。`internal/store/review.go` の `DeleteThread` で `thread_plans`・`proposal_versions` を先に消す
- [x] 6.2 `internal/domain/review`: 対応案の型と決まり (16 KiB・受け入れた案は agent が書き換えられない)。`internal/domain/actor`: `OpAcceptPlan`・`OpDiscardPlan` (人だけ)
- [x] 6.2b agent-watch の `WaitMessages` の返る条件 (`internal/app/converse.go` の `userSpoke`) に、対応案を受け入れた・直して受け入れた記録 (`proposal_kind = plan`) を足す (design-local.md 4 章)。`TalkState` に対応案 (受け入れ待ち・受け入れ) を足す。agent-watch を archive したあとで、specs の ADDED「対応案の受け入れで待っている agent が起きる」を「会話の発言を待つ」の MODIFIED に書き換える (design.md 6 章)
- [x] 6.3 `internal/app/reply.go`: `DraftReplyFor` に `plan` (どちらかは要る、1 つの Tx)、返信案の書き直しで版を写す。`internal/app/plan.go` (新): `AcceptPlan`・`EditPlan`・`DiscardPlan` (人だけ、読んだ版の番号を受けて違えば `ErrProposalMoved`)。返信案の `AcceptSeen`・`Discard` にも読んだ版を足す。`keepProposal` の記録に案の種類と版。`internal/app/converse.go` の `Drafts` に `kind: plan` と `version`
- [x] 6.4 `internal/readmodel`: `Plan`・`DraftItem.Version`・`Thread.Plan`
- [x] 6.5 `internal/mcpserver/tools.go`: `DraftReplyInput.Plan` (`body` を省けるように)、説明。`internal/cli/thread.go`: `thread draft-reply --plan-file`。`cmd/yugao/parity_test.go`。golden を作り直す
- [x] 6.6 `internal/tui/threadcard.go`: 対応案の枠と版の見出し。`a`/`e`/`x`/`tab` が対応案にも効く (`actOnProposal` を `DraftItem.Kind` で分け、読んだ版を渡す)。スレッドの画面に前の版 (畳んだ 1 行、`enter` で開く)。`Query.Drafts` を読むほかの所も `kind: plan` を受ける: `internal/tui/dash_results.go` (4 承認待ちの結果の行の表示と `a`/`e`/`x`)・`internal/tui/group.go`・`dash_preview.go` (design-agent.md 4 章)
- [x] 6.7 文書: `docs/mcp.md`・`docs/agents.md`・`docs/cli.md`・`docs/tui.md` と英語版
- [x] 6.8 テスト: design-thread.md 8 章の段 6、design-local.md 9 章の段 6

## 7. 対応案と修正コミット (#248、design-thread.md 4.3)

- [x] 7.1 `internal/app`: スレッドの読みで、対応案の `accepted_at` の後に結ばれた `fix_links` を `Plan.Fixes` に分ける。`internal/readmodel` の `Plan.Fixes`
- [x] 7.2 `internal/tui/threadcard.go`: 受け入れた対応案の下に「この案のあとの修正」。agent-watch の見張りがあれば「agent は見張っていません」
- [x] 7.3 文書: `docs/tui.md`・`docs/agents.md` と英語版 (対応案を受け入れたら agent が直して trailer で結ぶ流れ)
- [x] 7.4 テスト: design-thread.md 8 章の段 7
