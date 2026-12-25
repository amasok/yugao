# 作業: 承認の流れ (`approval-flow`)

1 段 = 1 PR。順に取り込む。どの段も、段 1 のテストの期待する値を変えずに通すこと、`go build ./... && go vet ./...` と変えたパッケージのテストが通ること、セキュリティの観点を入れたレビューが承認することを、終わりの条件に含める。

0 は、この変更の外の修正 (#357)。

## 0. ブラウザで `edit_pr` を承認できない不具合 (#357、`fix-357`)

- [ ] 0.1 `webui/approve.go` の `repoOf` に `EditPreview` を足す
- [ ] 0.2 HTTP の `begin` → `finish` で 6 種類を承認するテスト。終わり: 直す前は `edit_pr` だけ失敗する

## 1. 今の動きをテストで固める (本番のコードは変えない)

- [x] 1.1 `internal/app/screen_fields_test.go`: 6 つの Preview の欄の扱いの表 (design.md 2.3 (a))。欄に無い照合 (store の行・読み直した GitHub) は `screen_moved_test.go`・`screen_link_test.go`、仕組みは `screen_trial_test.go`
- [x] 1.2 `internal/app/screen_range_test.go`: 種類 × 組・ブラウザ・権限の表。期待は手で書く
- [x] 1.3 指紋の値の固定: `internal/domain/outbox/digest_golden_test.go`、`domain/review/link_golden_test.go`、`readmodel/fingerprint_golden_test.go`、`internal/app/group_digest_golden_test.go`
- [x] 1.4 `internal/tui/confirm_guard_test.go`: 貼り付け・`busy`・結果ごとの終わり方 (画面を閉じた後も)・`cleanErr` (design-tui.md 3 章)
- [x] 1.5 `internal/tui/confirm_guard_test.go` (`TestGuardPublishInput`): `pubView` が渡す入力が `ApproveInputOf` と同じ
- [x] 1.6 `internal/webui/begin_changed_test.go`: 指紋が同じでも、注意書き・最後の承認が変われば外す

終わり: 照合の条件と `y` の守りを 1 つずつ外すと、どれかのテストが落ちる (`/mutation`)。照合の抜けが見つかったら、ここでは直さず別の Issue にする。

## 2. `readmodel.Screen` で `any` をやめる

- [x] 2.1 `readmodel/screen.go` と 6 つの Preview のメソッド
- [x] 2.2 app: `WebScreenIn`・`planOf`・`opOf`・`ApprovalDigests`・`ApproveVerified`・`ApproveGroup`・`ApproveVerifiedGroup`・`ApplyWebPicks`・`screenInOf`
- [x] 2.3 webui: `sessionItem.preview`・`withReview`・`repoOf` (`ScreenRepo` に)。tui: `ports.go`・`groupPrepared.pv`・`prepareItem`・`groupGist`
- [x] 2.4 テスト: nil・ポインタは `tBadScreen`、準備の失敗は nil を返す

終わり: 確認の画面の値を運ぶ `any` が、app と webui に無い。tui に残るのは、組へ選びを返す道 (`picks`・`screenPreview`・`pickAgain.on`・`approve` の `job.pick`) だけ (段 7 で消す)。画面の JSON が同じ。

## 3. app の種類の表

- [x] 3.1 `app/approval_kinds.go` に 2 つの表 (`screenKind`・`screenFlow`) と `kindOf`。`planOf`・`opOf`・`screenKinds`・`screenInOf`・`WebScreenAgain` を表から引く
- [x] 3.2 `webScreen` の準備・`ApplyWebPicks`・`groupMaterials`・組を捨てるとき (`groups.go`) を表から引く
- [x] 3.3 `review.GroupKinds`・`readmodel` の一覧・2 つの表・TUI の `discardText` がそろっていることのテスト。app の表は非公開なので、`discardText` は app と tui の両方のテストに同じ期待を手で書く

終わり: 1.2 節の app の行から、残すと書いたものと `screenFlow` を返す 1 つのほかに、種類の switch が消える。`GroupDigest` の値と画面の JSON が同じ。

## 4. 照合の部品

- [x] 4.1 `app/approval_match.go` の `samePR` (4 つの `build`)
- [x] 4.2 `sameDraft` (レビュー 3・返信 1) と `liveDrafts` (画面を作る 2 か所)
- [x] 4.3 材料を足すときの決まりを `approvalPlan` のコメントに書く

終わり: 触るのは app の `approval_match.go`・`respond.go`・`review_send.go`・`merge.go`・`edit.go` と、コメントだけの `approval_core.go`。`/mutation` で各条件を外すと落ちる。

## 5. `termsafe.Text`: マージ・リンク・題と本文・PR を出す・早送り

- [x] 5.1 `readmodel/screen_text_test.go`: `string` の欄の一覧。返信とレビューは「段 6 で直す」と書く
- [x] 5.2 `merge.go`・`link.go`・`edit.go`・`publish.go` の残りと、作る側 (app)・描く側 (tui・webui) の型合わせ

終わり: JSON と指紋の値が同じ。

## 6. `termsafe.Text`: 返信・レビュー

- [ ] 6.1 `respond.go`・`reviewsend.go`・`suggestion.go` と、作る側・描く側。送る本文は照合を通った store のもの
- [ ] 6.2 一覧から「段 6 で直す」を消し、`docs/design/termsafe-text.md` の末尾を直す

終わり: 一覧に残る `string` は、id・oid・決まった語・照合だけの値だけ。

## 7. TUI: interface と種類の表で switch を消す

- [x] 7.1 `confirm.go`: `confirmScreen`・`confirmBase`・`choice`。`laneTitle`・`approvalOpen`・`approvingOnTop`・`rereadCmd` を替える
- [x] 7.2 `confirm_kinds.go`: `prepareItem`・`groupGist`・`groupKindWord` を表から引く

終わり: 段 2 で残した tui の `any` が消える。流れとメッセージは変わらない。

## 8. TUI の骨組み + マージ・リンク

- [x] 8.1 `confirm_flow.go` (`askConfirm`・`gotConfirmRead`・`confirmYes`・`gotConfirmDone`)
- [x] 8.2 `merge.go`・`link.go` を乗せ、4 つのメッセージを消す。`late_msgs_test.go` の表を直す

終わり: 読み直しの無い 2 画面が骨組みだけで動く。骨組みの中に種類の分岐が無い。

## 9. PR を出す・題と本文を骨組みに

- [x] 9.1 `publish.go` (`prepare`・`gotPrep`・`approve`・`gotApproved`)。承認の入力は `ApproveInputOf` で作る
- [x] 9.2 `edit.go` (`prepareEdit`・`gotEditPrep`・`approve`・`gotEditApproved`)

終わり: 読み直し・選びの引き継ぎ・題と本文の画面からの戻りのテスト (`body_confirm*_test.go`・`late_*_test.go`) が、期待を変えずに通る。差分が大きければ、9.1 と 9.2 を別の PR に分ける。

## 10. 送る画面 (`sendAllView`) を骨組みに

- [x] 10.1 design-tui.md 4 章の状態 1 つずつに、外すと落ちるテストがあることを確かめ、足りなければ足す
- [x] 10.2 返信とレビューの承認と結果 (`approveAll`・`gotSendApproved`) を骨組みに乗せる。読む側 (`gotSendPrep`) は乗せない (design-tui.md 4.1、2026-12-25 ユーザー)
- [ ] 10.3 文書 (`CLAUDE.md` のパッケージの表・`docs/design/tui-views.md`) を直し、archive する (文書は直した。archive は段 5・6 のあと)

終わり: 送る画面のテストが、期待を変えずに通る。骨組みの中に種類の分岐が無い。
