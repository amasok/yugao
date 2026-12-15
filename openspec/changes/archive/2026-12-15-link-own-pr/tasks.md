# タスク

設計のレビューと、利用者の確認 (`APPROVED`) のあとに実装する。段ごとに 1 つのブランチ (`fix-169-a`・`fix-169-b`・`fix-169-c`・`fix-169-d`) で、`go build ./... && go vet ./...` と、変えたパッケージの `go test -race` が通る単位にする。GitHub は `fakegithub`、リポジトリは `gitfixture`、`XDG_CONFIG_HOME` とホームは `testenv` の一時フォルダ。どの段も store・承認・セキュリティにまたがるので tester と reviewer の両方を呼ぶ (reviewer にセキュリティの観点: 書き手の詐称・エージェントが結べないこと・案の行を信用しないこと・承認した値と結ぶ値のずれ・GitHub から来た文字列)。

## a. データ・ドメイン・GitHub の読み

- [x] a.1 `internal/store/schema.go`: マイグレーション 14 (design.md 2 章)。`link_proposals` と索引、`web_approvals` の `kind`・`fingerprint`。15 (#168) が先に入っていたら番号をリーダーに確かめる
- [x] a.2 `internal/domain/review/link.go` (新): `LinkProposal`・`(LinkProposal).Live(c)`・`NewLinkProposal`・`LinkRead`・`LinkSeen`・`LinkFingerprint`・エラー (`ErrLinkFork`・`ErrLinkSameBranch`・`ErrLinkNotYours`・`ErrLinkPRChanged`・`ErrLinkAwaiting`・`ErrLinkProposedElsewhere`・`ErrLinkHeadLinked`・`ErrLinkBaseDiffers`・`ErrLinkCannotStart`・`ErrNoLinkProposal`。i18n の組は `review/text.go`)
- [x] a.3 `internal/domain/actor/actor.go`: `OpProposeLink` (`KindAgent`)・`OpApproveLink` (`KindUser`)、`Ops`・`table`・`webOps` (`OpApproveLink` だけ)・`mineOnly` (design.md 5.1)
- [x] a.4 `internal/domain/outbox/webapproval.go`: `WebApproval` に `Kind`・`Fingerprint`。`internal/store/webapproval.go` の `InsertWebApproval`・読みに 2 列
- [x] a.5 `internal/store/link_proposal.go` (新): `ReadTx.LinkProposal(id)`・`ReadTx.LiveLinkProposalsOfPR(number)` (閉じていない変更の未承認の案)・`Tx.PutLinkProposal`・`Tx.ApproveLinkProposal(id, approvalID, by, at, fp)`・`Tx.DeleteLinkProposal(id)` (未承認だけ)。`internal/app/app.go` のポート `ReadTx`・`Tx` に足す
- [x] a.6 `internal/github/link.go` (新): `PullRequestForLink`・`LinkPull` (design.md 4.1)。`internal/testsupport/fakegithub` に query と、作者・head の oid・state・fork・コミットの数を変える口
- [x] a.7 `internal/ghsync`: `ReadLinkPR` の adapter (`review.LinkRead` へ、上限は今の読みと同じ扱い)。`internal/app/sync.go` のポート `PRReader` に `ReadLinkPR`
- [x] a.8 テスト: design-ui.md 6 章の「ドメイン」「マイグレーション」「GitHub の読み」と、store の読み書き

## b. エージェントの案と、読む出力

- [x] b.1 `internal/app/theirs.go` の `startTheirs`: 読みの後に `ViewerDidAuthor` でエージェントなら `proposeLink` へ。`MaxOpenTheirs` の判定を `theirs` の道へ移す (design.md 3.1)
- [x] b.2 `internal/app/link_propose.go` (新): `proposeLink` (design.md 3.2 の表。変更を作るのは `prepareStart`・`insertStart`、トランザクションの中で確かめ直す)。`internal/app/sync_link.go` の `link` で、その変更の未承認の案を消す (design.md 2 章)
- [x] b.3 `internal/app/publish.go`: `opsState.linkAwaiting`・`readOps` で埋める・`canApprove` で `ErrLinkAwaiting`。`internal/app/sync.go` の `syncPR` (`syncRead` の入口) で `ErrLinkAwaiting` (design.md 3.3)
- [x] b.4 `internal/app/approval_gate.go`: `linkGate` (store の段、design.md 4.2)、`gatesOf` に `link_pr`。`internal/app/approval_show.go` の `screens` に `link` (案から `ApprovalScreenIn.Link`)。`internal/store/readonly_approval.go` の `ApprovalCandidates` に案の列 (`approvalColumns` の表にも)、`internal/app/approval_list.go` の `candidateOps`
- [x] b.5 `internal/readmodel/approval.go`: `ScreenLink`・`ScreenKey` の `L`・`LeftPRAuthor`・`LeftPRHead`・`ApprovalLink`・`ApprovalScreen.Link`・版 1 で隠す (`kindsAt`・`HiddenScreens`)。`approval_list.go` も (design-ui.md 3 章)
- [x] b.6 `internal/readmodel`: `ChangeSummary.LinkProposal` (`LinkProposalView`)。`internal/app/query.go` の `Summary`・`Detail` で埋める。`internal/mcpserver` の `nextAction` と CLI の同じ文 (design-ui.md 4 章)
- [x] b.7 `internal/mcpserver/tools.go`: `start_review` の説明、`server.go` の instructions (道具の数は変えない)。`cmd/yugao/parity_test.go` の行
- [x] b.8 テスト: design-ui.md 6 章の「案を作る」「案を作れない」「承認の前」「出力の形」

## c. 画面と承認の核、TUI

- [x] c.1 `internal/readmodel/link.go` (新): `LinkPreview`
- [x] c.0 `internal/wire`: TUI と web の `Sync` に `WithRegisteredRepo` を配線 (design.md 4.2 の読む先)
- [x] c.2 `internal/app/link_approve.go` (新): `LinkBlockedError`・`Sync.PrepareLink` (GitHub の段、design.md 4.2)・`approveLink` (核、5.2: 読む先の確かめ・GitHub の読みから署名する PR を作る・取り込みは外)・`Sync.ApproveLink` (5.3)・`Sync.DiscardLinkProposal` (`user:tui` だけ)。`approval_show.go` の `whyNot` に `LinkBlockedError`
- [x] c.3 `internal/archtest`: `Sync.link` (署名) を呼ぶ関数の表 (`LinkPR`・`startFromPR`・`approveLink`)。`agentface_test.go` に新しいメソッドが面に無いこと
- [x] c.4 `internal/tui/link.go` (新、`linkView`: 描画・`y`・`d`・`esc`、開かないときの問い)、`overview.go` の案の行と `L` の分け、`P` の文、`ports.go`・`fake_test.go` (design-ui.md 1 章)
- [x] c.5 テスト: design-ui.md 6 章の「TUI の承認」「承認できない」(TUI)・「書き手」

## d. Web・記録・文書

- [x] d.1 `internal/app/webapprove.go`: `opOf` に `LinkPreview`、`screenKinds` に `link_pr`、`ApprovalDigests`・`ApproveVerified` の先頭で `LinkPreview` を `p.sync` に分ける (design.md 5.4。`web_approvals` に `kind`・`fingerprint`)
- [x] d.2 `internal/app/webscreens.go`: `kindsOf` (案があれば `link_pr` だけ)・`WebScreens` の番の分け・`WebScreenAgain` と `webScreen` の switch。`internal/readmodel/webscreen.go` の `WebScreen.Link`。`approval.go` の `ApprovalScreenIn.Link`
- [x] d.3 `internal/app`: `Publish.SyncLinked`。`internal/webui`: `server.go` の `Publisher` に `SyncLinked`、`approve.go` の `repoOf` に `LinkPreview`、承認の後の取り込みと、その失敗の注記。`assets/app.js` の `link_pr` の描画 (`textContent` だけ)
- [x] d.4 `internal/readmodel/approval.go` の `recordedOf`: 案の承認が最後なら `link_pr` の記録 (版 2 だけ、design.md 5.5)。`internal/app/approval_show.go` で案の行を渡す
- [x] d.5 文書: design-ui.md 5 章 (日本語と英語)、`docs/design/adr/0117-agent-proposed-pr-link.md` (新、design.md 7 章)、ADR 0101・0108・0112 の状態の行、`CLAUDE.md` の 2 行
- [x] d.6 テスト: design-ui.md 6 章の「Web の承認」「承認できない」(Web)・「信用しない」と、偽の GitHub を通す受け入れの 1 本 (`internal/wire`: `start_review {pr}` → Web の承認 → 取り込み → `respond_pr` → `reply_thread`)
- [x] d.7 archive (`.claude/agents/yugao-coder.md` の 6)
