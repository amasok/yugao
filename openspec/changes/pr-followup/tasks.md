# タスク

設計のレビューと利用者の確認 (`APPROVED`) の後に実装する。6 つの段に分け、1 段 1 PR にする (段ごとに担当を替える)。順番と前提は design.md 3 章。変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。文書は日本語版と `docs/en/` を同じコミットで。

## 1. 対応の画面を流れと案にする (#257、design-respond.md 3・4.3 章)

review-layout の段 3・6 を取り込んだ後に始める。

- [x] 1.1 `internal/domain/review`: `TalkState` に GitHub のスレッドの会話の状態 (agent の返事待ち) を受ける形を足す (design-respond.md 3.6)。`internal/app/query.go` のスレッドの読みに、そのスレッドを含む `taken` の頼みごとがあるか (`Thread.AgentWorking`) を足す
- [x] 1.2 `internal/app/proposal_diff.go` (新): 前の版との行の差 (`VersionDiff(thread, kind, version)`、人だけ、`proposal_versions` から。上限つきの Myers の差分: 両方 2,000 行・差 500 行まで)
- [x] 1.3 `internal/tui/response.go`: 左を `threadcard.go` の流れ (指摘・会話・返信の下書き)、右を対応案の枠と前の版の畳んだ行と修正の差分にする。幅 120 未満は縦。見出しに会話の状態と秒
- [x] 1.4 `internal/tui/response.go` の `key`: 返信の下書きと対応案の段の `a`/`e`/`D` をその段の案に (返信案・対応案は review-layout の `actOnProposal` と読んだ版を使う。`D` は y/N。自分の下書きとやりとりの段の `e`/`D` は今のまま)。`i` と `Q` を同じ口に (review-layout 段 3 で済んでいれば確かめるだけ)。`V` (押すたびに前の版へ、計算は `tea.Cmd`)。足もとのキーの行を段で替える
- [x] 1.5 `internal/tui/overview*.go`: GitHub のスレッドの一覧の右に `◆ 対応案`・`✓ 対応案`・`… agent が対応中`・`… agent の返事待ち`
- [x] 1.6 `internal/mdrender`: ```` ```diff ```` のブロックの `+`/`-` の行の色 (glamour の色で足りなければ)。`internal/mcpserver` の instructions に「対応案のコードは diff のブロックで」(英日、既定の組の上限の中)
- [x] 1.7 文: `internal/tui/text_*.go` と `help_screens_text.go` の対応の画面のキー
- [x] 1.8 文書: `docs/tui.md` の「対応の画面」と `docs/en/tui.md`、`docs/agents.md` と英語版 (対応案の diff のブロック)
- [x] 1.9 テスト: design-respond.md 8 章の段 1

## 2. 新しいコメントを見張りの agent に自動で頼む (#257、design-respond.md 2 章)

- [x] 2.1 `internal/settings`・`internal/config`: `[agent] auto_request` (`"off"` 既定・`"reply"`、ほかの値は読み込みのエラー)
- [x] 2.2 `internal/domain/actor`: `UserAuto`・`KindAuto`、`IsUser()` は偽。`OpAutoRequest` を `Can` の表に (`user:auto` だけ)
- [x] 2.3 `internal/app/autoreq.go` (新): 純粋な `planAutoRequest(change, threads, comments, requests, now) autoPlan` (design-respond.md 2.2 の 1〜4 と積み方の表。時刻は `imported_at` と、設定を入れたと初めて読んだ時刻 `auto-request.json` (`internal/approvalkey` の state のファイルの並び))。`internal/app/sync.go` の取り込みのコミットのあと、別の Tx で書く (新しく積む / `user:auto` の `queued` に条件付きで足す。積めないものは飛ばし、失敗しても取り込みを戻さない)。`internal/app/requests.go` の頼みごとを作る所 (コメントを見せる・出来事 `agent_request`) を `user:auto` からも使える形に出す。設定は wire から `Sync.WithAutoRequest(mode)` で渡す
- [x] 2.4 `internal/store/agent.go` (頼みごと): `queued` の頼みごとにスレッドを足す条件付きの更新
- [x] 2.4b `internal/domain/review` (`NewAutoRequest`・`NewMessage` の `request` だけ `user:auto`・`Removable`)・`internal/app/events_write.go` (`EventByOf` の `user:auto` → `user`)・`internal/app/converse.go` (`userSpoke` に `user:auto` の `request`)・`internal/tui` (書き手「自動 (設定)」) (design-respond.md 2.3 の表)
- [x] 2.5 `internal/readmodel`: 頼みごとに `Origin` (`user`・`auto`)。`get_status`・`status --json` に `auto_request` (値だけ)。`internal/mcpserver/tools.go` (`wait_for_request`・`take_request` の答え)・instructions の request の組に 1 文 (段 1・2・6 と review-layout が足す文を数え、既定の組の 3,000 字に収まることを `mcpserver` のテストで確かめる)。`internal/cli/agent.go` (`agent wait|take`)。`cmd/yugao/parity_test.go`・golden
- [x] 2.6 `internal/tui/dash_*.go`: 行の `◉` (agent-watch の記録)、プレビューの `agent` の行の「自動で頼む: 入 / 切」と案内、`案` の行、`4 承認待ち` の `(自動)`
- [x] 2.7 文書: 設定の説明 (`docs/agents.md`)・`docs/tui.md`・`docs/agents.md`・`docs/mcp.md` と英語版
- [x] 2.8 テスト: design-respond.md 8 章の段 2

## 3. ラウンドの記録と前回の送信からの差分 (#257、design-respond.md 4・6・7 章)

- [ ] 3.1 `internal/app/rounds.go` (新): `Query.Rounds(change)` (outbox の終わった `publish_pr`・`respond_pr`、窓ごとの数)。`internal/store` の読み (outbox を承認の id でまとめる・窓の中のコメントと会話の数)
- [ ] 3.2 `internal/app/merge.go`: 開くかの決まりを純粋な `mergeReady(snapshot, change)` に出し、`M` と概要で同じ表を使う
- [ ] 3.3 `internal/app/diff.go`: 範囲 `sent` (基準は最後の送信の `push_branch` の oid、祖先でなければ全体)
- [ ] 3.4 `internal/readmodel`: `Round`・`Review.Rounds`。`internal/mcpserver/tools.go` (`get_review` の `rounds`・`get_diff` の `range: "sent"`)・`internal/cli` (`review show --json`・`diff --range sent`)。parity と golden
- [ ] 3.4b `internal/github/review.go`: スレッドの `resolvedBy { login }` を読み、`internal/app` の取り込みで写す (termsafe)
- [ ] 3.5 `internal/tui`: 概要の GitHub の段 (`送った`・`merge`・取り下げられた変更の依頼)・解決した人、見出し (ラウンド・承認された)、「この PR のやりとり」の段。差分の `R` の 3 つ目と見出し、変わっていないファイルの行
- [ ] 3.6 文書: `docs/tui.md` (概要・差分の範囲)・`docs/mcp.md`・`docs/cli.md` と英語版
- [ ] 3.7 テスト: design-respond.md 8 章の段 3

## 4. merge の片付け (手元) (#258、design-merge.md 2・3・6・7 章)

- [ ] 4.1 `internal/store/schema.go` の末尾: outbox の作り直し (`merge_pr` に `delete_branch`)・`events` の作り直し (`merged`。先に入る `user-message-event` の種類 `user_message` と列 `message` を引き継ぐ)・`merge_cleanups` (design-merge.md 7 章)。`internal/store/cleanup.go` (新): 行の書き・読み
- [ ] 4.2 `internal/domain/outbox`: `merge_pr` の payload の `cleanup` (指紋に入れる)、`delete_branch` の種類 (送るのは段 5)。`internal/domain/review`: 片付けの段・状態・わけの型
- [ ] 4.3 `internal/gitrepo/cleanup.go` (新): `CheckRemovable` (design-merge.md 3.2 の表)・`RemoveWorktree` (`git worktree remove`、フックと設定のコマンドなし)・`DeleteBranchIf` (条件付きの `update-ref -d`)。`@f` は今の `RemoveFixWorktree`
- [ ] 4.4 `internal/app/approval_core.go`: `verifySigned` (署名と鍵だけ)。merge の承認を捨てるところで取り消し `RevokeID(approval, "cleanup")` も入れる。`internal/app/cleanup.go` (新): 片付けてよいかの 3 つの確かめ (design-merge.md 3.1、やり直しと `X` は GitHub で PR を読む)・`running` の取り合い・片付けの順と記録・`pending` のやり直し (その変更のリポジトリを開いた TUI・Web のプロセスだけ、merge から 10 分)。`internal/app/merge.go`: 確認の画面の片付けの候補と確かめ、承認の payload、`recordMerged` で `merge_cleanups` の `pending` と出来事 `merged`。`internal/app/sync_plan.go`: 外の merge で `merged`
- [ ] 4.5 `internal/settings`: `[merge] cleanup`
- [ ] 4.6 `internal/tui/merge*.go`: 片付けの段 (`space`・灰色の行・無視されたファイルの警告・注意)。TUI を移す (`cmd/yugao` のポート `Relocate`: wire で開き直す・裏の読みの始め直し・`tuiopen` の印・作業フォルダ。bare はダッシュボードへ)
- [ ] 4.6b `internal/tuiopen`: 問い合わせ `where` (作業ツリーの実のパスの HMAC の印を返す)・呼ぶ側の `OpenAt(mark)`。`internal/app/cleanup.go` の `busy` の確かめに使う
- [ ] 4.7 `internal/readmodel`・`internal/app/events.go`: `merged` の行。`approval show` の片付けの種類 (パスなし)
- [ ] 4.8 文書: `docs/tui.md` の「merge」・`docs/github.md`・`docs/workflow.md` (「ブランチは消しません」) と英語版
- [ ] 4.9 テスト: design-merge.md 8 章の段 4

## 5. GitHub のブランチ・base の早送り・Web (#258、design-merge.md 3.6・4 章)

- [ ] 5.1 `internal/github`: ブランチの oid とそれを base にする開いた PR の読み、ref の削除 (条件付きの更新が使えるかを確かめる)、`deleteBranchOnMerge` の読み。`internal/ghsync`: `Remote` の実装
- [ ] 5.2 `internal/app/sender.go` の `opHandlers` に (`merge_pr`, `delete_branch`)。`internal/app/merge.go`: 確認の画面の行と payload
- [ ] 5.3 `internal/gitrepo`: base の早送り (今の `F` の取ってき方と早送りを使う)。`internal/app/cleanup.go` の `base`
- [ ] 5.4 `internal/webui`: merge の承認の画面の片付けの段 (`picks.go` の選び、`rev` に結ぶ)。Web のプロセスで片付けを行う (wire がポートを渡す。`webui` は `workspace`・`store` を import しない)
- [ ] 5.5 `internal/tui/merge*.go`: GitHub のブランチと base の行
- [ ] 5.6 文書: `docs/tui.md`・`docs/github.md`・`docs/web.md` と英語版
- [ ] 5.7 テスト: design-merge.md 8 章の段 5

## 6. merge のあと (#258、design-merge.md 5・6 章)

- [ ] 6.1 `internal/app`: ダッシュボードの読みに merge 済みの行 (24 時間) と残したもの (`Lstat` で確かめて `done` に)。`Review.RetryCleanup(change)` (人だけ、署名した payload から)
- [ ] 6.2 `internal/tui/dash_*.go`: 結果の 3 行・灰色の行・`⚠` の行・`X` (y/N)
- [ ] 6.3 `internal/readmodel`・`internal/mcpserver`・`internal/cli`: `get_review`・`review show --json` の `merge`。instructions の watch の組に 1 文。parity と golden
- [ ] 6.4 文書: `docs/tui.md`・`docs/agents.md`・`docs/mcp.md` と英語版
- [ ] 6.5 テスト: design-merge.md 8 章の段 6
