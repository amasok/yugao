# 作業: PR の artifacts (`pr-artifacts`)

設計のレビューと利用者の確認 (`APPROVED`) のあとに始める。1 段 = 1 PR。ブランチは `pr-artifacts-<段>`。順に取り込む。段 1・2 は同じリリース、段 3・4 は同じリリースに入れる。

どの段も、終わりの条件に次を含める。
- `gofmt -l ./cmd ./internal` が空、`go build ./... && go vet ./...`、変えたパッケージのテスト (`internal/tui`・`internal/wire` は `-run` で絞る) が通る。
- テストは偽の GitHub (`internal/testsupport/fakegithub`) と `gitfixture` だけを使い、sleep を使わない。本物の GitHub を呼ばない。
- 人に見せる文は `internal/i18n` の組 (日本語と英語)。GitHub から来た文字列は termsafe を通す。文書は日本語版と英語版を同じコミットで。
- artifacts の無い PR と、設定で切ったときは、画面の描画・JSON・指紋が変わらない (今あるテストの期待を変えずに通す)。
- マイグレーションの番号は、取り込む順にリーダーが決める。

## 0. 本物の GitHub で確かめる (design.md 9 章。小)

- [ ] 0.1 リーダーがユーザーに確かめてから、確認用のリポジトリの PR で、design.md 9 章の 12 項目を確かめる (ふだんのリポジトリでは行わない)
- [ ] 0.2 結果を design.md 9 章に書き、違っていた所 (`Mine` の決め方・本文の比べ方・`o` の URL・結ぶコミット) の設計を直す。直しが大きければ、もう一度ユーザーに見せる

## 1. 読む土台 (design.md 2・3・5〜7 章。中)

- [ ] 1.1 `internal/github/rest.go` (新しい): REST の土台 (定数の `https://api.github.com`、テスト用の差し替え、`Authorization`・`Accept`・`X-GitHub-Api-Version`、リダイレクトを追わない、`MaxResponse`、`RateLimitedError`、`clip`)。`artifacts.go`: `ListArtifacts(owner, name, number, perPage, page)` と値の確かめ (design.md 3.2)。`Endpoint` と同じホストであることのテスト
- [ ] 1.2 `internal/github` の viewer の読みに `databaseId` を足す
- [ ] 1.3 `internal/testsupport/fakegithub/artifacts.go`: REST の一覧と仕掛け (status・大きい応答・欄を足す/欠く・リダイレクト)
- [ ] 1.4 `internal/domain/review/artifact.go`: `Artifact`・上限 (`MaxArtifacts`・`MaxArtifactBody`)・名前の形・`Mine`・`Handed` の決まり (純粋な関数)
- [ ] 1.5 `internal/store/schema.go`: `pr_artifacts`・`pr_artifact_reads`。`internal/store/artifacts.go`: 置き換え (全部を読めた回だけ消す・渡した印を残す)・読み
- [ ] 1.6 `internal/app` のポート (`ArtifactReader`)、`internal/ghsync/artifacts.go` (半分にして読み直す・8 回まで)、`internal/app/sync.go` (`SyncPR` の最後に別に読む。失敗を取り込みの失敗にしない)。`internal/settings`・`internal/config` に `[github] artifacts`
- [ ] 1.7 `internal/readmodel/artifact.go`: `Artifact`・`Artifacts`。`internal/app/artifacts.go`: agent の面 (渡したもの・自分のものだけ) と、ユーザーの面 (全部)
- [ ] 1.8 `internal/cli/artifact.go`: `artifact list`・`show` (`--json`)。`internal/mcpserver`: 組 `artifact` (`groups.go`)、`list_artifacts`・`get_artifact` (`tools.go`・`text_tools.go`・`text_schema.go`)、instruction (`server.go`)、`get_review` の `pr.artifacts`。`cmd/yugao/main.go`・`internal/wire` でつなぐ
- [ ] 1.9 テスト: design-write.md 9 章の「読む」と「agent」のうち、TUI の要らないもの
- [ ] 1.10 文書: `docs/cli.md`・`docs/mcp.md`・設定の説明と英語版。`docs/design/adr/0103-github-api.md` に REST を使う所を足す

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

- [ ] 3.1 `internal/domain/review/artifact_draft.go`: 名前・本文・数の決まり、書き手の決まり (ユーザーの案を agent が変えられない)。`internal/domain/actor`: `OpProposeArtifact`
- [ ] 3.2 `internal/store/schema.go`: `artifact_drafts`。`internal/store/artifact_drafts.go`
- [ ] 3.3 `internal/app/artifact_propose.go`: `ProposeArtifact`・`WithdrawArtifact` (対象の確かめ: 自分の・PR を出した後・開いた・fork でない)。`agent.go` の面に足す
- [ ] 3.4 `internal/cli/artifact.go`: `artifact propose` (`--name`・`--body-file`・`--withdraw`)。`internal/mcpserver`: `propose_artifact`、`list_artifacts` の `drafts`、`get_artifact` の `draft`
- [ ] 3.5 `internal/tui/artifacts.go`: 「付ける案」の節、`a` (名前 → 本文の入力欄)・`e`・`x`、古いコミットの自分の行からの付け直し
- [ ] 3.6 テスト: design-write.md 9 章の「案」
- [ ] 3.7 文書: `docs/cli.md`・`docs/mcp.md`・`docs/tui.md` と英語版

終わり: agent とユーザーが案を置ける。GitHub には何も届かない (偽の GitHub への書き込みが 0 回)。

## 4. 承認と送り出し (design-write.md 4〜8 章。大)

- [ ] 4.1 `internal/domain/outbox/artifact.go`: `ApprovalArtifact`・`KindPutArtifact`・`ArtifactPayload`・`ArtifactDigest`・`CheckArtifact`・`ArtifactSeen`・`ArtifactCheck` (design-write.md 6 章の表)・違いの言葉。`outbox.go` の `KindOf`。`digest_golden_test.go`・`signed_v1_test.go` に足す
- [ ] 4.2 `internal/store/schema.go`: 承認の種類・操作の種類・出来事・`web_approvals` の CHECK に足す (表の作り直し)。既にある行・署名・指紋が変わらないテスト
- [ ] 4.3 `internal/github/artifacts.go`: `PutArtifact` (名前をパスの 1 区切りにエスケープ)・照合のための切らない一覧 (10 ページまで)。`internal/ghsync/artifacts.go`。偽の GitHub に PUT と仕掛け (409・422・429・切る・受けてから切る)
- [ ] 4.4 `internal/app/artifact_send.go`: `PrepareArtifact`・`ApproveArtifact`・`sendArtifact`・`artifactWrite`・`finishArtifact` (`edit.go` の `PrepareEdit`〜`finishEdit` と同じ分け方)。`sender.go` の送り表、`approval_kinds.go` の `screenKinds` (`group`・`web` は偽)、`review.GroupKinds`
- [ ] 4.5 `internal/readmodel`: `ArtifactPreview` (`Screen`)、`approval.go` の `approvalOpsV2` の次の版と古い版の隠し方。`internal/cli/approval.go`・`internal/mcpserver` (`get_approval`・`list_approvals`)
- [ ] 4.6 `internal/tui/artifact_confirm.go` (`confirm_kinds.go` の表に足す): 確かめの画面・開かないわけ・`y`/`e`/`d`/`m`/`x`、案の行の状態 (⏸・✗) と承認し直し、済んだ知らせ
- [ ] 4.7 テスト: design-write.md 9 章の「承認と送り出し」。照合を 1 つずつ外すと落ちること (`/mutation`)
- [ ] 4.8 文書: `docs/tui.md`・`docs/cli.md` (出力の版)・`docs/mcp.md`・`docs/guide/`・`docs/troubleshooting.md` (preview を有効にしていないとき) と英語版。ADR 0100 に操作の種類を足す
- [ ] 4.9 仕上げ: archive と `npm run -s spec:validate`

終わり: 承認した案だけが、自分の PR に 1 回だけ届く。承認の後に head・GitHub の artifact・案が変わると届かない。
