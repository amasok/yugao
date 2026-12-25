# 作業: PR の artifacts (`pr-artifacts`)

設計のレビューと利用者の確認 (`APPROVED`) のあとに始める。1 段 = 1 PR。ブランチは `pr-artifacts-<段>`。順に取り込む。段 1・2 は同じリリース、段 3〜5 は同じリリースに入れる。

どの段も、終わりの条件に次を含める。
- `gofmt -l ./cmd ./internal` が空、`go build ./... && go vet ./...`、変えたパッケージのテスト (`internal/tui`・`internal/wire` は `-run` で絞る) が通る。
- テストは偽の GitHub (`internal/testsupport/fakegithub`) と `gitfixture` だけを使い、sleep を使わない。本物の GitHub を呼ばない。
- 人に見せる文は `internal/i18n` の組 (日本語と英語)。GitHub から来た文字列は termsafe を通す。文書は日本語版と英語版を同じコミットで。
- artifacts の無い PR と、設定で切ったときは、画面の描画・JSON・指紋が変わらない (今あるテストの期待を変えずに通す)。
- マイグレーションの番号は、取り込む順にリーダーが決める。

## 0. 本物の GitHub で確かめる (design.md 9 章。小)

- [ ] 0.1 リーダーがユーザーに確かめてから、確認用のリポジトリの PR で、design.md 9 章の 13 項目を確かめる (ふだんのリポジトリでは行わない)
- [ ] 0.2 結果を design.md 9 章に書き、違っていた所 (`Mine` の決め方・本文の比べ方・`o` の URL・結ぶコミット) の設計を直す。直しが大きければ、もう一度ユーザーに見せる

## 1. 読む土台 (design.md 2・3・5〜7 章。中)

- [ ] 1.1 `internal/github/rest.go` (新しい): REST の土台 (定数の `https://api.github.com`、テスト用の差し替え、`Authorization`・`Accept`・`X-GitHub-Api-Version`、リダイレクトを追わない、`MaxResponse`、`RateLimitedError`、`clip`)。`artifacts.go`: `ListArtifacts(owner, name, number, perPage, page)` と値の確かめ (design.md 3.2)。`Endpoint` と同じホストであることのテスト
- [ ] 1.2 `internal/github` の viewer の読みに `databaseId` を足す
- [ ] 1.3 `internal/testsupport/fakegithub/artifacts.go`: REST の一覧と仕掛け (status・大きい応答・欄を足す/欠く・リダイレクト)
- [ ] 1.4 `internal/domain/review/artifact.go`: `Artifact`・上限 (`MaxArtifacts`・`MaxArtifactBody`)・名前の形・`Mine`・`Handed` の決まり (純粋な関数)
- [ ] 1.5 `internal/store/schema.go`: `pr_artifacts`・`pr_artifact_reads`。`internal/store/artifacts.go`: 置き換え (全部を読めた回だけ消す・渡した印を残す・`body_exact`)・読み
- [ ] 1.6 `internal/app` のポート (`ArtifactReader`)、`internal/ghsync/artifacts.go` (半分にして初めから読み直す・8 回まで・10 秒の時間切れ)、`internal/app/sync.go` (`SyncPR` の最後に別に読む。`NoPlace` では読まない。自動は 5 分に 1 回。失敗を取り込みの失敗にしない。401 と rate limit は今の道)。`internal/settings`・`internal/config` に `[github] artifacts`
- [ ] 1.7 `internal/readmodel/artifact.go`: `Artifact`・`Artifacts`。`internal/app/artifacts.go`: agent の面 (渡したもの・自分のものだけ) と、ユーザーの面 (全部)
- [ ] 1.8 `internal/cli/artifact.go`: `artifact list`・`show` (`--json`)。`internal/mcpserver`: 組 `artifact` (`groups.go`)、`list_artifacts`・`get_artifact` (`tools.go`・`text_tools.go`・`text_schema.go`)、instruction (`server.go`)、`get_review` の `pr.artifacts`。`cmd/yugao/main.go`・`internal/wire` でつなぐ
- [ ] 1.9 テスト: design-write.md 9 章の「読む」と「agent」のうち、TUI の要らないもの
- [ ] 1.10 文書: `docs/cli.md`・`docs/mcp.md`・設定の説明と英語版。`docs/design/adr/0103-github-api.md` の決定 1 (GraphQL だけ) を、「GraphQL が中心で、GraphQL に無い artifacts だけ REST」に書き直す。CLAUDE.md のパッケージの表の `internal/github` も

終わり: 取り込みで写り、CLI と MCP が自分の artifact と数を返す。ほかの人のものは出ない。画面は変わらない。

## 2. TUI で読む (design-tui.md。中)

- [ ] 2.1 `internal/app`: 渡す・渡さない (`HandArtifact`。`actor.OpHandArtifact` はユーザーだけ)。`internal/domain/actor` の表
- [ ] 2.2 `internal/tui/artifacts.go` (新しい画面: 一覧)・`artifact_view.go` (本文: Markdown は `preview.go` の描き方、HTML はソースの文字)・`artifacts_keys.go` (`keyTable`)・`text_artifacts.go`。`view.go` の画面の種類、`late_msgs_test.go` の表
- [ ] 2.3 `internal/tui/overview.go`: `a` (`key`)・GitHub の欄の 1 行 (`overviewLines`)・キーの案内 (`overviewKeysBody`)。`help_text.go`・`key_table_test.go`
- [ ] 2.4 `o`: `internal/tui` の URL の組み立て (段 0 で形が分かれば artifact のページ、分からなければ PR の URL)
- [ ] 2.5 テスト (偽 `fake_test.go`): design-tui.md の 4 つのモックと同じ描画、0 件、読めなかった PR、渡す・渡した後に変わる、端末のエスケープ、狭い幅
- [ ] 2.6 文書: `docs/tui.md`・`docs/guide/` (手引きに artifacts の項、`go run -C scripts/helpkeys .` で早見表) と英語版。カンプがあれば足す

終わり: ほかの人の PR の artifacts を yugao の中で読め、渡したものだけが agent に見える。

## 3. 付ける案 (design-write.md 1〜3 章。中)

- [ ] 3.1 `internal/domain/review/artifact_draft.go`: 名前 (畳んだ名前を含む)・本文・数の決まり、見ていた版 (`seen_*`)、書き手の決まり (ユーザーの案を agent が変えられない)。`internal/domain/actor`: `OpProposeArtifact`
- [ ] 3.2 `internal/store/schema.go`: `artifact_drafts`。`internal/store/artifact_drafts.go`
- [ ] 3.3 `internal/app/artifact_propose.go`: `ProposeArtifact`・`WithdrawArtifact` (対象の確かめ: 自分の・PR を出した後・開いた・fork でない)。`agent.go` の面に足す
- [ ] 3.4 `internal/cli/artifact.go`: `artifact propose` (`--name`・`--body-file`・`--withdraw`)。`internal/mcpserver`: `propose_artifact`、`list_artifacts` の `drafts`、`get_artifact` の `draft`
- [ ] 3.5 `internal/tui/artifacts.go`: 「付ける案」の節、`c` (名前 → 本文の入力欄)・`e`・`x`、`Mine` で `body_exact` の行からの付け直し
- [ ] 3.6 テスト: design-write.md 9 章の「案」
- [ ] 3.7 文書: `docs/cli.md`・`docs/mcp.md`・`docs/tui.md` と英語版

終わり: agent とユーザーが案を置ける。GitHub には何も届かない (偽の GitHub への書き込みが 0 回)。

## 4. 承認の種類を足す (design-write.md 5・6・8 章。中)

段 0 で、id が同じ数であること (design.md 9 章の 5) と名前の同じとみなし方 (13) を確かめてから始める。この段では GitHub に送らない。

- [ ] 4.1 `internal/domain/outbox/artifact.go`: `ApprovalArtifact`・`KindPutArtifact`・`ArtifactPayload` (`ViewerDBID` を含む)・`ArtifactDigest`・`CheckArtifact`・`ArtifactSeen`・`ArtifactCheck` (design-write.md 6 章の表の順)・畳んだ名前・違いの言葉。`outbox.go` の `KindOf`。`digest_golden_test.go`・`signed_v1_test.go` に足す
- [ ] 4.2 `internal/store/schema.go`: `outbox` (`approval_kind` と、承認と操作の組)・`events.approval` の CHECK に足す (表の作り直し)。`approval_group_items` は変えない。初めに種類の名前で `schema.go` を探して漏れを確かめる。既にある行・署名・指紋が変わらないテスト
- [ ] 4.3 `internal/readmodel`: 画面の型 `ArtifactPreview` (`Screen`)。`internal/app/approval_kinds.go`: `screenKinds` に `web`・`group` が偽の行。今のテストが全種類に求める `screenFlow`・`confirmKinds` の行は、この段では「段 5 で入れる」と断る `prepare`・`plan` で置く (テストにそのわけを書く)。`review.GroupKinds` には足さない。`approval_kinds_test.go`・`screen_kinds_test.go` の「全種類が組とブラウザで承認できる」「`screenKinds == GroupKinds`」の前提を、「`group` が真の行 == `GroupKinds`」に直す。`internal/app/groups.go` で `artifact_pr` を断る
- [ ] 4.4 `internal/domain/actor`: `OpApproveArtifact` (ユーザーの TUI だけ)
- [ ] 4.5 ほかの承認との分け (design-write.md 4 章): 今「`edit_pr` か、それ以外か」で分けている所を、「`put_artifact` は pending・sending の間だけ止め合う。承認し直しで捨てるのは同じ種類・同じ名前だけ」にする。`internal/app/approval_gate.go` (`againOf`・`mergeListGate`)、`webscreens.go` (`latestOf`)、`respond.go` (`canRespond`)、`edit.go` (`editOps`)、`internal/store/readonly_approval.go` (種類で分けている読み)、`internal/app/merge.go` (`mergeOps`: merge でない未完了の操作があると merge を止める)、`internal/tui/merge.go` (保留の見方)。ほかにも、`ApprovalKind` での分岐と `Unfinished()`・`unfinished()` の使われ方から探す
- [ ] 4.6 `internal/readmodel/approval.go`: 版 3 (`approvalOpsV2` の次)、`artifact_pr` の画面 (変更ごとに 1 つ、`sends[]` は案ごと)、版 1・2 での隠し方。`internal/cli/approval.go` (`--schema-version 1|2|3`)・`internal/mcpserver` (`get_approval`・`list_approvals`)
- [ ] 4.7 テスト: 指紋の欄を 1 つずつ変えると指紋が変わる、`ArtifactCheck` の表、マイグレーション、分け (保留・失敗の `put_artifact` があっても返信・merge が開いて送れ、返信・merge の承認し直しで捨てられない)、組に入れられない、版 1・2 の出力
- [ ] 4.8 文書: `docs/cli.md` (出力の版 3)・`docs/mcp.md` と英語版。ADR 0100 に操作の種類を足す

終わり: 種類と守りが入り、今ある承認の動きとテストの期待は変わらない。`put_artifact` を作る入り口はまだ無い。

## 5. 確かめの画面と送り出し (design-write.md 4・6・7 章。中)

- [ ] 5.1 `internal/github/artifacts.go`: `PutArtifact` (名前をパスの 1 区切りにエスケープ)・照合のための切らない一覧 (10 ページまで、半分にしたら初めから)。viewer の数の id の読み直し。`internal/ghsync/artifacts.go`。偽の GitHub に PUT と仕掛け (409・422・429・切る・受けてから切る・名前を畳んで同じとみなす設定)
- [ ] 5.2 `internal/app/artifact_send.go`: `PrepareArtifact(change, name)`・`ApproveArtifact`・`sendArtifact`・`artifactWrite`・`finishArtifact` (`edit.go` の `PrepareEdit`〜`finishEdit` と同じ分け方)。`sender.go` の送り表。見ていた版 (`seen_*`) との照合
- [ ] 5.3 `screenFlow`・`confirmKinds` の行を、段 4 の断る形から本物の `prepare`・`plan` に替える
- [ ] 5.4 `internal/tui/artifact_confirm.go` (`confirm_kinds.go` の表に足す。名前を受け取る入り口): 確かめの画面・開かないわけ・`y`/`e`/`d`/`m`/`x`、案の行の状態 (⏸・✗) と承認し直し、済んだ知らせ。ダッシュボードの承認待ち・`open_in_tui` からは artifacts の画面を開く
- [ ] 5.5 テスト: design-write.md 9 章の「承認と送り出し」。照合を 1 つずつ外すと落ちること (`/mutation`)
- [ ] 5.6 文書: `docs/tui.md`・`docs/guide/`・`docs/troubleshooting.md` (preview を有効にしていないとき) と英語版
- [ ] 5.7 仕上げ: archive と `npm run -s spec:validate`

終わり: 承認した案だけが、自分の PR に 1 回だけ届く。承認の後に head・GitHub の artifact・案が変わると届かない。
