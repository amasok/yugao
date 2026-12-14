# タスク

設計のレビューと、利用者の確認 (`APPROVED`) のあとに実装する。段ごとに 1 つのブランチ (`pr-edit-a`・`pr-edit-b`・`pr-edit-c`。設計を main に取り込んでから) で、`go build ./... && go vet ./...` と、変えたパッケージの `go test -race` が通る単位にする。GitHub は `fakegithub`、リポジトリは `gitfixture`、`XDG_CONFIG_HOME` とホームは `testenv` の一時フォルダ。段 a と b は store・GitHub への書き込み・セキュリティにまたがるので、tester と reviewer の両方を呼ぶ (reviewer にセキュリティの観点: 書き手の詐称・承認の後のすり替え・GitHub から来た文字列)。

## a. ドメインとマイグレーション

- [x] a.1 `internal/store/schema.go`: マイグレーション 13 (design.md 2 章)。`pr_edits`、`pr_snapshots` の 4 列、`outbox_v7` (11 と同じ列、CHECK に `('edit_pr','update_pr')`)。#169 が先に入っていれば番号と CHECK を合わせる (リーダーに確かめる)
- [x] a.2 `internal/domain/review/edit.go` (新): `PREdit`・`NormalizeNL`・`CanonBody`・`TextDigest`・`(c *Change) CheckEditable`・`ApplyEdit`・`ErrEditUnsafe`・`ErrEditByUser`・`ErrEditSending`・`ErrEditNotRead`・`ErrEditTooLong` (i18n の組は `review/text.go`)。`PRSnapshot` に `Title`・`Body`・`BodyCut`・`TextRead` を足す (`review/github.go`)
- [x] a.3 `internal/domain/outbox/edit.go` (新): `ApprovalEdit`・`KindUpdatePR`・`EditPayload`・`EditDigest`・`EditApproval`・`NewEditApproval`・`EditSeen`・`FieldSeen`・`EditCheck`・`EditChangesIn`・`WithInherited` (design.md 4.4。`exactMarkerRE` を使う)。`outbox.go` の `KindOf`・`Op` に `Edit *EditPayload`、`respond.go` の `signedV2` の payload に `ApprovalEdit` の組
- [x] a.4 `internal/domain/actor/actor.go`: `OpApproveEdit` を足し、`Can` の表で `user:tui`・`user:web` だけに許す。Web の承認の Op の表 (`webOps`) にも足す
- [x] a.5 `internal/store`: `pr_edits` の読み書き (`Tx.PREdit(id)`・`PutPREdit`・`DeletePREdit`、`app` のポート `ReadTx`・`Tx` に足す)、`pr_snapshots` の読み書きに 4 列 (`PRSnapshot`・`PutPRSnapshot`)、outbox の payload の `edit_pr` の読み書き (`termsafe.Unmarshal`)
- [x] a.6 `internal/app/sync_plan.go` の `planSync`・`sync.go` の `writeOps`: 読んだ PR の題と本文を `NormalizeNL` だけして写す (題を `strings.Fields`・`Clip` で整えない。65,536 バイトで切って `body_cut`、`text_read = 1`)。`review.PRRead` に生の `RawTitle`・`RawBody` を持たせる (`internal/ghsync` の読みの adapter)。`internal/archtest` に、readmodel と入り口が `RawTitle`・`RawBody` を読まない決まり
- [x] a.7 テスト: design-ui.md 8 章の「ドメイン」「マイグレーション」と、取り込みで写る・切られる
  - 実装の注記: domain は termsafe を import できない (層の決まり) ので、`ApplyEdit` は確かめの関数 `safe` (呼ぶ側が `termsafe.Safe` を渡す) を最後の引数に受ける。`outbox` が `review` を import するので、印の正規表現は `review` に移し (`StripMarkers`・`StripOwnMarkers`・`OwnMarkers`)、`outbox` の同名の関数はそれを呼ぶ。`CanonBody` は印を除いて別の印ができないよう、変わらなくなるまで除く。`PutPRSnapshot` は `TextRead` が偽の写しで題と本文を空にしない

## b. 送り出しと GitHub

- [x] b.1 `internal/github/pulls.go`: `PullRequestText(ctx, owner, name, number)` (node id・state・title・body) と `UpdatePullRequest(ctx, id string, title, body *string) (UpdatedPullRequest, error)`。`fakegithub` に `updatePullRequest` と、応答を切る・題と本文を外から変える口
- [x] b.2 `internal/ghsync/edit.go` (新): `Sender.PullRequestText(ctx, v outbox.Verified) outbox.EditSeen` (比べは中で、生の文を返さない)・`Sender.UpdatePullRequest(ctx, v) outbox.Report` (変える欄だけ、`pace`・`wroteNow`。応答は中で after と比べ、違えば `Warning` だけ)。`app` のポート `EditRemote`
- [x] b.3 `internal/app/edit.go` (新): `PrepareEdit`・`EditBlockedError`・`editGate` (design.md 4.2 の判定、store の段は `approval_gate.go` に純粋な関数で)・`ApproveEdit`・`editPlan` (`build`・`at`)・`sendEdit`・`editWrite`・`finishEdit`。`readmodel/edit.go` (新) に `EditPreview`
- [x] b.4 `internal/app/sender.go` の `newOpHandlers`: `{ApprovalEdit, KindUpdatePR}` の行 (design.md 6 章)。`approvalOf`・`approvalKnown` に `edit_pr`
- [x] b.5 ほかの承認との関係 (design.md 4.5): `respond.go` の `canRespond` で、`edit_pr` の終わっていない操作だけを `again` に関係なく止める。`approval_gate.go` の `againOf(s, kind)`、TUI の `prepareRespond` に渡す `again` (`tui/publish.go` の `m.stuck()`) を種類ごとに。`stuckWords`・`stuckGuide` に `edit_pr` の文。テスト: `edit_pr` が保留のとき `S` (`again` 真) で承認しても保留の `edit_pr` が残る。`publish_pr` の `request_reviews` が失敗のときは今までどおり返信の画面で承認し直せる (`reviewers_attack_test.go` の `TestAttackRespondAgainAfterPublishRequestFailed` などが通る)
- [x] b.6 `internal/app/review.go` の `UpdateDescription`: `published` で案を置く (design.md 3.2)、`DiscardEdit` を足す (`pending`・`sending` の間は断る)。`agent.go` の `AgentReview` の面に `DiscardEdit` を足し、`archtest/agentface_test.go` の表も
- [x] b.7 `internal/app/webapprove.go`: `planOf`・`opOf` に `readmodel.EditPreview`。`internal/app/webscreens.go`: `kindsOf` は案があるか `edit_pr` が保留・失敗のときだけ `edit_pr` を足す (無ければ `PrepareEdit` を呼ばない)、`WebScreenAgain` と `webScreen` の switch に `edit_pr`、`webScreen` の `again` を種類ごとに。`readmodel/webscreen.go` の `WebScreen` に `edit`
- [x] b.8 `internal/archtest`: `UpdatePullRequest` を呼ぶのは送り出しの部品だけ (今の GitHub の書き込みの表に足す)
- [x] b.9 テスト: design-ui.md 8 章の「案を置く」「画面」「送り出し」「書き手」(`app/edit_test.go`・`edit_attack_test.go`、`ghsync/edit_test.go`)
  - 実装の注記: b.7 の Web の画面のために、c.2 の一部 (`ScreenEdit`・`ScreenKey` の `E`・`ApprovalSend.Edit` (`ApprovalEdit`)・`screenOf` の `edit_pr`) を先に入れた。`approval show` の値の集合 (`approvalKinds`・`approvalOps`) と `schema_version` は変えていない (Web の画面だけが `screenKinds` で `edit_pr` を知る)。`WebGitHub` に `pr_node_id`・`read_at`・`body_diff`。`whyNot` は `EditBlockedError` のわけを並べる

## c. 入り口と文書

- [x] c.1 `internal/readmodel`: `PRState` に自分の変更の `Title`・`Body` (`CanonBody`)・`Markers`・`ReadAt`・`External`・`BodyTruncated`、`ChangeDetail.PREdit`、`DescribeResult.Edit`・`NextAction` (`query.go` の `Summary`・`Detail` で埋める) (実装: `DescribeResult` は新しい `Query.Describe` で埋める)
- [x] c.2 `internal/readmodel/approval.go`: `ApprovalSchemaVersion = 2`、`ScreenEdit`・`ScreenKey` の `E`・`LeftPRText`・`ApprovalSend.Edit`・`Approval.HiddenScreens`、`ApprovalOf` に版の引数。`internal/app/approval_show.go` の `screens` に `edit` (design-ui.md 3 章)、`approval_gate.go` の `gatesOf` に `edit_pr` (実装: `ApprovalShow.ShowAt`・`ApprovalList.ListAt` で版を選び、`Show`・`List` は版 2)
- [x] c.3 (design.md 9 章の 1・2 が A のとき) `internal/readmodel/approval_list.go` の版と `hidden`、`internal/store/readonly.go` の `ApprovalCandidates` に案の列 (書き手・時刻・stale) と、終わっていない操作の承認の種類ごとの数・最後の承認の種類、`internal/app/approval_list.go` の `candidateOps` がそれを `opsState` に入れて `gatesOf` を共有する (実装: 数は edit_pr とそれ以外の 2 つに分けて持つ。最後の承認の種類は既にある `ApprovalKind`)
- [x] c.4 `internal/mcpserver/tools.go`: `UpdateDescriptionInput.Discard`、`update_description` の説明、`get_approval` (と `list_approvals`) の `schema_version`。`server.go` の instructions に「PR を出した後の書き換えは案を置くだけ」
- [x] c.5 `internal/cli/review.go` の `describe` に `--discard`、`--json` なしの文、`Long` の「PR を出したあとは直せない」を書き換える。`internal/cli/approval.go` に `--schema-version`。`cmd/yugao/parity_test.go` の行
- [x] c.6 `internal/tui`: `edit.go` (新、`editView`: 描画・キー `y`・`e`・`d`・`x`・`esc`、開かないときの問い)、`overview.go` の `E` と案の行 (書き手が `user:tui` なら「エージェントは直せません」)、(design.md 9 章の 5 が A なら) `cross_render.go` の `✎`、`ports.go` に `PrepareEdit`・`ApproveEdit`・`DiscardEdit`、`fake_test.go` (実装: 偽は `edit_test.go` の `fakeRewriter`・`fakeProposals`。開かないときの `e` の差分は「今の GitHub → 案」(案を作ったときの写しは指紋しか残らないため)。`Overview` に `PR` の題と本文と `PREdit` を足した)
- [x] c.7 `internal/webui`: 画面の種類 `edit_pr` の描画 (`textContent` の行の差分) と承認
- [x] c.8 文書: design-ui.md 7 章 (日本語と英語)
- [x] c.9 テスト: design-ui.md 8 章の「出力の形」「MCP」「TUI」
- [ ] c.10 archive (`.claude/agents/yugao-coder.md` の 6)
