# 作業: 積んだ PR (`stacked-prs`)

1 段 = 1 PR。ブランチは `stacked-prs-<段>`。順に取り込む (段 8 と 9 は入れ替えてよい)。

どの段も、終わりの条件に次を含める。
- `gofmt -l ./cmd ./internal` が空、`go build ./... && go vet ./...`、変えたパッケージのテスト (`internal/tui`・`internal/wire` は `-run` で絞る) が通る。
- テストは偽の GitHub (`internal/testsupport/fakegithub`) と `gitfixture` だけを使い、sleep を使わない (時計を進める・合図を送る・`await`)。
- 人に見せる文は `internal/i18n` の組 (日本語と英語)。GitHub から来た文字列は termsafe を通す。
- 重なりの無い変更では、画面の描画・JSON・指紋が変わらない (今あるテストの期待を変えずに通す)。
- 画面を変える段は、デザインカンプとの照合をレビューに入れる (design-tui.md 12 章の違いは、わけを確かめる)。
- GitHub か store に書く段 (1・2・3・7・8・9) は、セキュリティの観点を入れたレビューと、tester の両方。

## 1. #367: base が変わっても取り込める・閉じられる (design.md 4.1)

- [ ] 1.1 `internal/store/schema.go`: `changes.remote_base` を足すマイグレーション。`store/review.go` の `changeCols` と読み書き。`domain/review/review.go` の `Change.RemoteBase`
- [ ] 1.2 `internal/ghsync/importer.go` の `checkRead`: base の名前の違いを断らず、`review.PRRead.RemoteBase` に入れる。ほかの違い (番号・node id・head・リポジトリ) は今のまま
- [ ] 1.3 `internal/app/sync.go` (`syncRead`・`apply`): 取り込みを進めて `remote_base` を書く・戻っていれば空にする。結び付きの照合は「base 以外が合う」
- [ ] 1.4 送るのを止める: `internal/app/approval_gate.go` (準備と送信の共通の門) に `remote_base` の確かめを足す。対象は `approval_kinds.go` の表の GitHub に書く種類すべて。承認済みで送っていない操作は保留にする (`sender.go`)
- [ ] 1.5 読む型: `readmodel` の変更の型に `BaseMoved {From, To}`。`internal/cli/status.go`・`review.go`、`internal/mcpserver/tools.go` (`get_status`・`get_review`) が出す
- [ ] 1.6 TUI: 概要の GitHub の欄 (`overview.go` の `overviewLines`) と一覧の行 (`dash.go` の `tallLines`・`dashColumns`) に `⚠ base が … に変わった`。取り込みの結果の 1 行 (`github.go`)
- [ ] 1.7 テスト: 偽の GitHub で PR の base を変える → 取り込みが通る・`remote_base` が入る・返信と merge の準備が断られる・GitHub で merge 済みなら閉じられる・base を戻すと空になる。承認済みの返信が送られない

終わり: #367 の 3 つ (取り込み・閉じる・始め直し) が、GitHub で base を戻さずにできる。1.4 の確かめを外すとテストが落ちる (`/mutation`)。

## 2. #367: `b` で base を合わせる (design.md 4.2、design-tui.md 8 章)

- [ ] 2.1 `internal/domain/actor`: `OpApproveAlignBase` (ユーザーだけ)。`internal/domain/outbox`: `AlignBaseDigest` (変更・PR・head・前と新しい base・承認する人)
- [ ] 2.2 `internal/app/align_base.go`: `PrepareAlignBase` (GitHub を読み直す・差分の大きさ・古くなるスレッド・使えなくなる承認を数える)・`ApproveAlignBase` (1 つのトランザクションで `base_branch`・`base_oid`・スレッドの位置・承認の取り消し・結び付きの署名・`remote_base`)。結び付きの署名は `link_approve.go` の `linkApproval.apply` と同じ道
- [ ] 2.3 `internal/app/approval_kinds.go` の `screenKinds` に種類を足す (組: 不可、ブラウザ: 可)。`readmodel` に `AlignBasePreview` (`Screen` を満たす)
- [ ] 2.4 TUI: `internal/tui/align_base.go` (確認の画面。`confirm_kinds.go` の表に足す)、`b` のキー (`dash.go` の `dashKey`・`overview.go`)、`key_table.go`・`help_text.go`
- [ ] 2.5 ブラウザ: `internal/app/webscreens.go` (`webScreenOf`)・`internal/webui/approve.go` に描画
- [ ] 2.6 テスト: 合わせたあと取り込み・返信の準備が通る。承認の直前に GitHub の base がまた変わると断る。新しい base の参照が手元に無いと断る。agent (`agent:cli`・`agent:mcp:*`) は承認できない。前の base で作った承認が送られない。指紋の固定値

終わり: カンプ (base) と照合済み。`ApproveAlignBase` の照合を 1 つずつ外すとテストが落ちる。

## 3. 重なりを読む (design.md 2・3 章、design-github.md 1.1)

- [ ] 3.1 マイグレーション: `changes.under_oid`・`stack_number`・`stack_position`・`stack_size`
- [ ] 3.2 `internal/github` (`prhead.go`・`pulls.go`・`others.go` の問い合わせ) に stack の欄。`domain/review` の `PRRead`・`OpenPR`・`MinePR`・ほかの人の PR の型に `StackRef {Number, Position, Size}`。値の検査 (枚数 20 まで・位置 ≦ 枚数)。偽の GitHub (`fakegithub/stacks.go`) に stack の表と欄
- [ ] 3.3 `under_oid` の更新: `internal/app/refresh.go`・`sync.go` の読み直しで、下の段の head が祖先なら書き換える (`gitrepo` の祖先の確かめを使う)
- [ ] 3.4 `internal/domain/review/stack.go`: つなぐ決まり (同じリポジトリ・fork でない・枝分かれの選び方・輪と 20 枚の上限)。ファイルにもプロセスにも触れない純粋な関数
- [ ] 3.5 `internal/readmodel/stack.go`: `Stack`・`StackLayer`・`StackNext`・`StackPos` と「次」の順。`internal/app/stack.go`: 変更と一覧から組み立てる (`Query.Stack(changeRef)`・一覧用)
- [ ] 3.6 CLI: `internal/cli/status.go`・`review.go` の `--json` に `stack`、人向けに位置と「次」の 1 行ずつ。MCP: `get_review`・`get_status {reviews: true}`。`docs/cli.md`・`docs/mcp.md` (日英)
- [ ] 3.7 テスト: 決まりの表 (3 枚・混ざったつなぎ目・セクションまたぎ・枝分かれ・fork・輪・merge 済みの段・絞り込み)。「次」の 6 つの順。`under_oid` (下にコミットが入る・下が rebase される・下が squash で入る)。重なりの無い変更の JSON が変わらない

終わり: CLI と MCP が、位置・段の一覧・「次」を同じ形で返す。画面は変わらない。

## 4. 重なりを見せる (design-tui.md 1〜4・10 章)

- [ ] 4.1 `internal/readmodel/dash.go`: `DashRow.Stack`、薄い行の種類 `DashStackRef`、`DashRows` で重なりを続けて並べる、`SortDash` の「重なりはまとめて並べる」
- [ ] 4.2 `internal/tui/dash.go` (`tallLines`・`dashColumns`・`line`)・新しい `dash_stack.go`: 線 (実線・点線)・位置・`⚠`・薄い行・凡例。`dash_merged.go` (`dashCounted`): 薄い行を数えない
- [ ] 4.3 `internal/tui/dash_preview.go` (`dashPreview`・`previewLocal`): 段の一覧と「次」
- [ ] 4.4 `internal/tui/tabs.go`: 位置の行 (5 つのタブ共通、狭い幅の短い形)
- [ ] 4.5 `internal/tui/overview.go` (`overviewLines`)・`overview_local.go`・`overview_split.go`: 段の一覧と「次」、スレッドの見出しの「この段の分」
- [ ] 4.6 `J`/`K`: `internal/tui/nav.go`・`history.go` (履歴に残す)・`key_table.go`・`help_text.go`・`hints.go`。移る先が無いときの 1 行
- [ ] 4.7 テスト (偽 `fake_test.go`): カンプの 5 枚 (dash-local・dash-theirs・overview・narrow・merged の一覧) と同じ並びの描画、色なしでも線の形が違う、`J`/`K` と `H`/`L`、薄い行の `enter`

終わり: カンプと照合済み。大きすぎれば 4a (4.1〜4.3) と 4b (4.4〜4.7) に分ける。

## 5. 差分 (design-local.md 1 章、design-tui.md 5 章)

- [ ] 5.1 `internal/app/diff.go`: 範囲 `RangeTrunk` (`DiffRange`・`rangeFrom`)。`internal/gitrepo`: ファイル 1 つの blame を読む関数 (確かめた設定で動かす。出力の大きさの上限)
- [ ] 5.2 `internal/app/stack_marks.go`: `↑ #n` (上の段の差分との対応) と `#n` (コミット → 段)。ずれているときは印を出さない
- [ ] 5.3 `internal/tui/rangeview.go` (`nextRange`・`cycleRange`)・`diff.go`・`diff_rows.go` (`rowMaker.rows`): 見出しの範囲、行の右の印、ファイルの一覧の印、コメントを断る行。裏の読み込みは `internal/tui/late` (新しい `…Msg` を `late_msgs_test.go` の表に)
- [ ] 5.4 `J`/`K` で同じ行へ (対応する行が無いときの落ち着き先)
- [ ] 5.5 テスト: カンプの 3 枚 (diff・diff-upper・diff-all)。下が変わっているときは印が出ず、見出しに注意が出る。main から全部で、ほかの段の行と消えた行にコメントできない。印が遅れて届いてもカーソルが動かない

終わり: カンプと照合済み。印の計算は、開いているファイルの分しか git を呼ばない (呼び出しの数をテストで数える)。

## 6. 積み直しの画面と merge の守り (design-tui.md 7 章、design-local.md 2 章)

- [ ] 6.1 `internal/app/restack.go`: `Query.Restack(changeRef)` (わけ・段・下に入ったコミット・ぶつかりそうなファイル・コマンドの材料)。コマンドの文字列は `CheckBranch`・`ValidOID` を通った値だけで作り、引用する
- [ ] 6.2 `internal/tui/restack.go`: 画面、`c` (写す。`copyref.go` と同じ道)・`@` (今の頼む道)・`o` (GitHub の stack のときだけ)。`b` の振り分けに足す
- [ ] 6.3 CLI・MCP: 変更の `stack.restack` (段・載せる先・前の下の head)。`yugao review restack <変更>` が同じコマンドを出す (読むだけ)
- [ ] 6.4 merge の守り: `internal/app/merge.go` の `PrepareMerge` に、base のブランチを head にする PR の確かめ (`internal/github/pulls.go` に問い合わせ)。偽の GitHub にも
- [ ] 6.5 `docs/design/adr/0102-one-fix-one-commit.md` に、積み直しの扱いを書き足す
- [ ] 6.6 テスト: わけの 3 通り、`under_oid` が空のとき、変な名前のブランチ (空白・`;`・`$()`) がコマンドに引用されて出る、ほかの人の段を入れない。merge の守りの 2 通り (下が開いている・下が merge 済み) と、ふつうの PR が今までどおり merge できること

終わり: カンプ (restack) と照合済み。yugao が rebase・push を 1 度も動かさない (git の呼び出しをテストで見る)。

## 7. 始める・base を変える (design-local.md 2 章、design-tui.md 11 章)

- [ ] 7.1 `internal/app/planned.go`・`startmine.go`: base の候補 (`BaseCandidates`。多くて 5 つ、近い順)。`StartMine` に base と「一緒に始める」
- [ ] 7.2 `internal/tui/cross_planned.go` (`startPlanned`)・`start.go`、`internal/wire/planned_start.go` (`OpenPlanned`): 始める画面。候補が既定のブランチだけなら今までどおり
- [ ] 7.3 `internal/app/set_base.go`: `SetBase` (PR の前の変更だけ。`actor` に `OpSetBase`)。TUI の `b`、CLI `yugao review base --set`、MCP `set_base`
- [ ] 7.4 CLI `review start`・MCP `start_review` の結果に `base_candidates`。`base` を渡さないときの動きは変えない
- [ ] 7.5 テスト: 候補の順、下が rebase されていて見つからないとき、一緒に始めて途中で失敗したとき、PR を出したあとの `SetBase` を断る、base を変えたあとスレッドの位置が読み直される

終わり: カンプ (start) と照合済み。決めてほしいこと A の答えに合わせる (agent が base を変えられるか)。

## 8. GitHub の stack の merge (design-github.md 2・3 章、design-tui.md 9 章)

- [ ] 8.1 `docs/design/adr/0103-github-api.md` を書き直す。`internal/github/rest.go` (決まったパス・ヘッダー・上限・エラーの分け方)・`stacks.go` (読む)・`merge_async.go` (頼む・結果)
- [ ] 8.2 偽の GitHub: `fakegithub/stacks.go` に REST の 5 つのパスと、合図で結果を出す非同期の merge、stack の PR への `mergePullRequest` を断ること
- [ ] 8.3 マイグレーション: `operations.request_ref`。`internal/domain/outbox/merge.go`: `MergePayload.Stack`・`Layers`、`MergeDigest` (今の指紋は変えない)
- [ ] 8.4 `internal/app/merge.go`: `PrepareMerge` (入れる段・そろわない段)・`build`・`sendMerge` (読み直し・頼む・結果を見る・あいまいなときの照合)・段ごとの片付け (`cleanup.go`)。`internal/ghsync/merge.go` にポートの実装
- [ ] 8.5 TUI: `internal/tui/merge.go` (`mergeFlow`。入れる段・`J`/`K`・残る段・待つ表示)・`merge_cleanup.go` (段ごと)・`dash_results.go` (「残り 1 枚」)
- [ ] 8.6 ブラウザ: `webscreens.go`・`internal/webui` の merge の画面に段 (決めてほしいこと C の答えに合わせる)
- [ ] 8.7 テスト: design-github.md 3.4 の表を 1 行ずつ (応答が切れる・uuid を書く前に落ちる・404・409・head が違う)。承認のあとに下の段へ push されたら送らない。`failed` のとき 1 枚も閉じない。段を変えると指紋が変わる。REST の宛先が偽のサーバーだけ (ほかのホスト・リダイレクトを拒む)

終わり: カンプ (merge・merged) と照合済み。照合を 1 つずつ外すとテストが落ちる。

## 9. 2 枚以上を出す (design-github.md 4 章、design-tui.md 6 章)

- [ ] 9.1 `internal/domain/outbox`: 操作 `stack_prs` の payload と指紋。`internal/app/approval_kinds.go` に種類
- [ ] 9.2 `internal/app/publish.go`: `Prepare` を段の並びに広げる (`PrepareStack`)・承認の組でのまとめ (`group_approve.go`・`group_digest.go`)・下から順に送る・途中の失敗で止める・`stack_prs` の送信と照合 (`internal/ghsync/sender.go`)
- [ ] 9.3 TUI: `internal/tui/publish.go` (`pubFlow`。出す順・見た印・`s`・全部見るまで `y` を通さない)
- [ ] 9.4 ブラウザ: 組の承認の画面 (`group_web.go`) に、出す順と stack にするか
- [ ] 9.5 テスト: 2 枚目の push が失敗 → 1 枚目の PR は残り、続きから送れる。応答が切れても PR を 2 つ作らない。`stack_prs` が 422・404 → PR はつないだだけで見える。見ていない段があると `y` が通らない。段の中身が変わると全部の承認が外れる。`s` で外すと `stack_prs` が無い

終わり: カンプ (publish) と照合済み。

## 10. 文書と archive

- [ ] 10.1 `docs/guide/` に手引き (積んだ PR)、`keys.md` (`go run -C scripts/helpkeys .`)、`glossary.md` (重なり・段・積み直し)、`respond-merge.md`・`open-pr.md`・`trouble.md` (base が変わった)。英語版 `docs/en/`。`site/.vitepress/config.mjs` の目次
- [ ] 10.2 `docs/design/tui-views.md`、デザインカンプの更新 (実装に合わせた所)
- [ ] 10.3 `openspec archive stacked-prs`、参照のパスを直す、`npm run -s spec:validate`
