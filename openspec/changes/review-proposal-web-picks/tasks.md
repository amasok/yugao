# タスク

設計のレビューと、利用者の確認 (`APPROVED`) のあとに実装する。前半 (段 a・b) と後半 (段 c・d) は別の PR。段ごとに 1 つのブランチ (`fix-168-a`・`fix-168-b`・`fix-168-c`・`fix-168-d`) で、`go build ./... && go vet ./...` と、変えたパッケージの `go test -race` が通る単位にする。GitHub は `fakegithub`、リポジトリは `gitfixture`、`XDG_CONFIG_HOME` とホームは `testenv` の一時フォルダ。順番は design.md 8 章 (前半は pr-edit 段 a と #169 の後、後半は web-anywhere 段 a の後)。段 a・c・d は store・承認・セキュリティにまたがるので tester と reviewer の両方を呼ぶ (reviewer にセキュリティの観点: 書き手の詐称・承認した内容と送る内容のずれ・CSRF・エージェントが人の選びを書き換えられないこと)。

## 前半

### a. ドメイン・store・use case

- [x] a.1 `internal/store/schema.go`: マイグレーション 15 (design.md 2 章)。表 `review_proposals` だけ。13・14 がまだなら番号をリーダーに確かめる
- [x] a.2 `internal/domain/actor/actor.go`: `OpProposeReview` (表は `KindAgent` だけ、`Ops` に足す)・`theirsOnly` の表と `TheirsOnly(op)`。`internal/domain/review/theirs.go` の `CheckOp` を表で (design.md 3.1)
- [x] a.3 `internal/domain/review/proposal.go` (新): `ReviewProposal`・`MaxProposalReason`・`NewReviewProposal`・`Current`・エラー (i18n の組は `review/text.go`)
- [x] a.4 `internal/store/proposal.go` (新): `ReadTx.ReviewProposal`・`Tx.PutReviewProposal`・`Tx.DeleteReviewProposal`。表の外の値は無いものとして返す。`internal/app/app.go` のポート `ReadTx`・`Tx` に足す
- [x] a.5 `internal/app/review_proposal.go` (新): `ProposeReview`・`DiscardReviewProposal`・`ProposeReviewInput` (design.md 3.3)。`internal/app/agent.go` の `AgentReview` に 2 つ、`internal/archtest/agentface_test.go` の表
- [x] a.6 `internal/app/review_send.go` の `approvalLocal.localReview`: 案を読んで初めの値と `Proposal` (design.md 4 章。決めること 1 の答えに合わせる)。`internal/readmodel/reviewsend.go` に `ReviewPreview.Proposal`・`ReviewProposalView` と `(*ReviewPreview).UnpickBlocked` (今の `internal/tui/review_send.go` の `unpickReviewBlocked` を移し、`localReview` が案を当てた後に呼ぶ。TUI もこれを呼ぶ)
- [x] a.7 `internal/readmodel/approval.go` の `screenOf` (review の `submit` の行): `ApprovalSend` に `ProposedEvent`・`ProposedSendMode`・`ProposedBy`・`ProposedReason` (design.md 6 章)。`approval_test.go` の欄の表
- [x] a.8 テスト: design.md 11 章の「ドメイン」「store」「use case」「初めの値」と、`approval show` に案が出る

### b. 入り口と文書

- [ ] b.1 `internal/readmodel`: `ReviewProposalResult` (design.md 5.3 の JSON)
- [ ] b.2 `internal/mcpserver/tools.go`: `propose_review` (design.md 7 章。`write`、書き込みの回数)。`server.go` の instructions の道具の数
- [ ] b.3 `internal/cli/review.go`: `review propose [<change>] [--event] [--send-mode] [--reason] | --discard` と `--json`。`cmd/yugao/parity_test.go` に行
- [ ] b.4 `internal/tui/review_send.go`: 種類と送り方の行の「agent の案」の印、理由の行、`APPROVE` の案の注記、古い案の注記 (design.md 5.1)。文は i18n の組
- [ ] b.5 `internal/webui/approve.go`: `beginItem` に `event`・`send_mode`・`proposed` (サーバーの値)。`internal/webui/assets/app.js`: `submit_review` の行の案の印・理由・`APPROVE` の注記、`<dialog>` の種類と送り方を `begin` の応答だけから (design.md 5.2)。`textContent` だけ
- [ ] b.6 文書: `docs/mcp.md` (道具の数と `propose_review`、「種類は人だけが選ぶ」を改める)・`docs/cli.md` (`review propose`)・`docs/tui.md` (印と注記)・`docs/web.md` (案の印)・`docs/agents.md` と `docs/workflow.md` (「種類を決めるのはユーザーだけ」「種類を選ぶ道具はない」を改める)・`docs/README.md` の道具の数、英語版 (`docs/en/`) も。`CLAUDE.md` の `internal/mcpserver` の行 (道具の数)
- [ ] b.7 テスト: design.md 11 章の「何も届かない」「入り口」「信用しない」

## 後半

### c. Web の選び: app と readmodel

- [ ] c.1 `internal/readmodel/respond.go`: `RespondPreview.BlockedBody`・`(*RespondPreview).UnpickBlocked` (今の `internal/tui/respond.go` の `blockedBody`・`unpickBlocked` を移す。TUI はこれを呼ぶ)
- [ ] c.2 `internal/app/webpicks.go` (新): `WebPicks`・`WebPick`・`With`・`ApplyWebPicks`・`ErrBadPick` (design-web.md 2.1・2.2)
- [ ] c.3 `internal/app/webscreens.go`: `WebScreenIn.Base`、`WebScreenPicked`、`WebScreenAgain` に `picks`、`webScreen` の後半を関数に分ける (design-web.md 2.3)。`internal/app/webapprove.go` の `ApproveInputOf` の説明
- [ ] c.4 `internal/readmodel/webscreen.go`: `WebChoices`・`WebChoiceItem`・`WebChoiceReviewer` と `WebScreenOf` での組み立て (design-web.md 4 章)
- [ ] c.5 テスト: design-web.md 9 章の `ApplyWebPicks` の行

### d. Web の選び: webui と文書

- [ ] d.1 `internal/webui/screens.go`: `bound` に `base`・`picks`・`rev`、`screenJSON` に `rev`、`postPick` (design-web.md 3 章の 1・4、5 章。`screenSet` の写しを作って `s.set` を入れ替える、`buildMu` → `mu` の順)。回数の制限。`postRefresh` で session も捨てる
- [ ] d.2 `internal/webui/guard.go`: `POST /api/screens/pick` を `POST` の道の表に
- [ ] d.3 `internal/webui/approve.go`: `beginRequest` を `screens: [{id, rev}]` に (`rev` が違う画面は外す)、`WebScreenAgain` に `b.picks`、`sessionItem` に `rev`、`beginItem` に当てた後の値、`postFinish`・`approve` で今の `s.set` の `b` と `rev` を比べる。`buildMu` を持つ範囲 (design-web.md 3 章の 2〜4)
- [ ] d.4 `internal/webui/assets/app.js`・`index.html`・`app.css`: 部品・`pick` の送り・描き直し・`APPROVE` の注意・`begin` に `rev`・`<dialog>` は `begin` の応答の値だけから描く・読み直しの確かめ (design-web.md 3・6 章)
- [ ] d.5 `docs/design/adr/0116-web-picks.md` (新)、`docs/web.md`・`docs/en/web.md`、`CLAUDE.md` の `internal/webui` の行 (design-web.md 8 章)
- [ ] d.6 テスト: design-web.md 9 章の受け入れ条件と守りの行 (`internal/webui/picks_test.go`・`picks_attack_test.go`、`internal/wire` の偽の GitHub を通す 1 本)
