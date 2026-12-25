# 作業: 積んだ PR (`stacked-prs`)

1 段 = 1 PR。ブランチは `stacked-prs-<段>`。順に取り込む。段 1 と 2 は同じリリースに入れる。段 9 は 8a のあと。

どの段も、終わりの条件に次を含める。
- `gofmt -l ./cmd ./internal` が空、`go build ./... && go vet ./...`、変えたパッケージのテスト (`internal/tui`・`internal/wire` は `-run` で絞る) が通る。
- テストは偽の GitHub (`internal/testsupport/fakegithub`) と `gitfixture` だけを使い、sleep を使わない (時計を進める・合図を送る・`await`)。
- 人に見せる文は `internal/i18n` の組 (日本語と英語)。GitHub から来た文字列は termsafe を通す。
- 重なりの無い変更では、画面の描画・JSON・指紋が変わらない (今あるテストの期待を変えずに通す)。
- 画面を変える段は、デザインカンプとの照合をレビューに入れる (design-tui.md 12 章の違いは、わけを確かめる)。
- GitHub か store に書く段 (1・2・3・7・8a・8b・9) は、セキュリティの観点を入れたレビューと、tester の両方。表を作り直すマイグレーションは、既にある行・署名・指紋が変わらないテストを付ける。

## 1. #367: 取り込める・送らない・抜け出せる (design-base.md 1〜3 章)

- [x] 1.1 `internal/ghsync/importer.go` の `checkRead`: base の名前の違いを断らず、`review.PRRead` に GitHub の base を入れる (自分の PR・ほかの人の PR)。`internal/app/theirs.go` の同じ照合も。ほかの違いは今のまま
- [x] 1.2 `internal/app/sync.go` (`syncRead`・`apply`): 取り込みを進め、`pr_snapshots.base_branch` に書く。`internal/domain/review` に、snapshot と変更から「base が変わった」を引く関数 (`RemoteBase`)。列は足さない
- [x] 1.3 送る直前: `internal/domain/outbox/respond.go` の `Seen` に base の名前、その問い合わせ (`internal/github/respond.go`・`review.go`・`text.go`・`reviewers.go` の look)、照合 (`internal/app/respond_send.go`・`review_send.go`・`edit.go`・`sender.go`。push も)。違えば送らず、同じ承認の残りの操作と一緒に `discarded` にして、わけを残す (merge の `MergeCheck` の「変わった」も、base の違いなら同じ)
- [x] 1.4 準備で断る: `PrepareRespond`・`PrepareReview`・`PrepareEdit`・`PrepareMerge` と依頼の準備の初め
- [x] 1.5 抜け出す: `internal/domain/review` の `CheckClosable` に「base が変わった」、`internal/tui/github.go` の `X` の条件と確かめの文。結び直す (`B`) は変えない
- [x] 1.6 読む型: `readmodel` の変更の型に `BaseMoved {From, To}`。`internal/cli/status.go`・`review.go`、`internal/mcpserver/tools.go` (`get_status`・`get_review`)。`docs/cli.md`・`docs/mcp.md` (日英)
- [x] 1.7 TUI: 概要の GitHub の欄 (`overview.go` の `overviewLines`)、一覧の行 (`dash.go` の `tallLines`・`dashColumns`)、取り込みの結果の 1 行
- [x] 1.8 テスト: design-base.md 6 章の初めの 2 項目。偽の GitHub に「PR の base を変える」操作と、look が base を返すこと

終わり: 取り込み・閉じる・閉じたあと新しい base で始め直す、が GitHub で base を戻さずにできる (結び直しは段 2 の `b`)。取り込みのあとに base が変わっても、承認済みの操作が送られない。1.3 の照合を種類ごとに外すとテストが落ちる (`/mutation`)。

## 2. #367: `b` で base を合わせる (design-base.md 4・5 章、design-tui.md 8 章)

- [x] 2.1 `internal/domain/actor`: `OpApproveAlignBase` (ユーザーだけ)。`internal/domain/outbox` (か `review`): 指紋 (design-base.md 4 章の 3)
- [x] 2.2 `internal/app/align_base.go`: `PrepareAlignBase`・`ApproveAlignBase`。前の署名の確かめは `link_approve.go` の `linkVerified` と同じ確かめ、署名し直しは `linkApproval.apply` と同じ書き方。`under_oid` (段 3 のあとは) を書き換えない。ほかの人の PR の起点の作り直し (`theirs.go` の `followTheirs` の道)
- [x] 2.3 `internal/app/approval_kinds.go` の `screenKinds` に種類 (組: 不可、ブラウザ: 可)。`readmodel` に `AlignBasePreview` (`Screen` を満たす)
- [x] 2.4 TUI: `internal/tui/align_base.go` (`confirm_kinds.go` の表に足す)、`b` のキー (`dash.go` の `dashKey`・`overview.go`)、`key_table.go`・`help_text.go`。段 1 の文を「`b` で合わせる」に変える
- [x] 2.5 ブラウザ: マイグレーション (`web_approvals.kind` の CHECK に `align_base`。表の作り直し)、`internal/app/webscreens.go` (`webScreenOf`)・`webapprove.go`・`internal/webui/approve.go`
- [x] 2.6 テスト: design-base.md 6 章の残り (`lower_landed` の項は段 3 で足す)

終わり: カンプ (base) と照合済み。`ApproveAlignBase` の照合 (GitHub の base・head、前の署名、登録済みのリポジトリ、書き手) を 1 つずつ外すとテストが落ちる。

## 3. 重なりを読む (design.md 2・3 章、design-github.md 1.1)

- [x] 3.1 マイグレーション: `changes.under_oid`・`stack_number`・`stack_position`・`stack_size`
- [x] 3.2 一覧と取り込みの欄: `internal/github/others.go` の `pullFields` に `headRefOid`・`stack {number size baseRefName}`・`stackEntry {position}`、`prhead.go`・`pulls.go` の PR の読み込みにも。`domain/review` の `OtherPR` に head・base・fork かどうか・head の oid、`MinePR` に fork かどうか・head の oid、`PRRead`・`OpenPR` と合わせて `StackRef {Number, Position, Size}`。`readmodel/cross.go` の対応する型。値の検査 (枚数 20 まで・位置 ≦ 枚数)。偽の GitHub (`fakegithub/stacks.go`) に stack の表と欄
- [x] 3.3 `under_oid` と `Stale`: `internal/app/refresh.go` (`refreshPlan`)・`sync.go` の読み直しで design.md 3.1 の決まり (祖先の確かめは `gitrepo`)。わけ 5 つ。`trunk_moved` は、取り込みで読む PR の merge の状態から
- [x] 3.4 `internal/domain/review/stack.go`: つなぐ決まり (同じリポジトリ・fork でない・枝分かれの選び方・輪と 20 枚の上限)。ファイルにもプロセスにも触れない純粋な関数
- [x] 3.5 `internal/readmodel/stack.go`: `Stack`・`StackLayer`・`StackNext`・`StackPos` と「次」の順 (`fix_base` を含む)。`internal/app/stack.go`: 変更と一覧から組み立てる
- [x] 3.6 CLI: `internal/cli/status.go`・`review.go` の `--json` に `stack`、人向けに位置と「次」の 1 行ずつ。MCP: `get_review`・`get_status {reviews: true}`。`docs/cli.md`・`docs/mcp.md` (日英)
- [x] 3.7 テスト: 決まりの表 (3 枚・混ざったつなぎ目・セクションまたぎ・枝分かれ・fork・輪・merge 済みの段・絞り込み)。「次」の順 (GitHub の stack の `merge` は、段 8a まで「GitHub で」)。`under_oid` と `Stale` (下にコミットが入る・下が rebase される・下が squash で入る・前からある変更・土台が進む)。重なりの無い変更の JSON が変わらない。一覧の問い合わせの回数が増えない

終わり: CLI と MCP が、位置・段の一覧・「次」を同じ形で返す。画面は変わらない。

## 4a. 重なりを見せる: 一覧 (design-tui.md 1・2・10 章)

- [x] 4a.1 `internal/readmodel/dash.go`: `DashRow.Stack`、薄い行の種類 `DashStackRef`、`DashRows` で重なりを続けて並べる、`SortDash` の「重なりはまとめて並べる」
- [x] 4a.2 `internal/tui/dash.go` (`tallLines`・`dashColumns`・`line`)・新しい `dash_stack.go`: 線 (実線・点線)・位置・`⚠`・薄い行・凡例。`dash_merged.go` (`dashCounted`): 薄い行を数えない
- [x] 4a.3 `internal/tui/dash_preview.go` (`dashPreview`・`previewLocal`): 段の一覧と「次」
- [x] 4a.4 テスト (偽 `fake_test.go`): カンプの 4 枚 (Main・dash-local・dash-theirs・narrow の一覧) と同じ並びの描画、色なしでも線の形が違う、薄い行の `enter`、絞り込みで一部だけ残る

終わり: カンプと照合済み。

## 4b. 重なりを見せる: タブと概要 (design-tui.md 1・3・4 章)

- [x] 4b.1 `internal/tui/tabs.go`: 位置の行 (5 つのタブ共通、狭い幅の短い形)
- [x] 4b.2 `internal/tui/overview.go` (`overviewLines`)・`overview_local.go`・`overview_split.go`: 段の一覧と「次」、スレッドの見出しの「この段の分」
- [x] 4b.3 `J`/`K`: `internal/tui/nav.go`・`history.go` (履歴に残す)・`key_table.go`・`help_text.go`・`hints.go`。移る先が無いときの 1 行
- [x] 4b.4 テスト: カンプの 2 枚 (overview・narrow の概要)、`J`/`K` と `H`/`L`、取り込んでいない段へ移らない
- [x] 4b.5 ほかの人の段の「✓ 承認した」: `readmodel.StackLayer` にあなた自身のレビューの状態を持たせ、一覧のプレビューと概要の段の一覧に出す (4a は GitHub 全体の承認を出さず「まだ見ていない」「レビュー中」だけ)

終わり: カンプと照合済み。キーの早見表 (`go run -C scripts/helpkeys . -check`) が合う。設計・カンプと変えた所は [design-tui-notes.md](design-tui-notes.md)。

## 5. 差分 (design-local.md 1 章、design-tui.md 5 章)

- [x] 5.1 `internal/app/diff.go`: 範囲 `RangeTrunk` (`DiffRange`・`rangeFrom`)。`internal/gitrepo`: ファイル 1 つの blame を読む関数 (確かめた設定で動かす。出力の大きさの上限)
- [x] 5.2 `internal/app/stack_marks.go`: `↑ #n` (上の段の差分との対応) と `#n` (コミット → 段)。ずれているときは印を出さない
- [x] 5.3 `internal/tui/rangeview.go` (`nextRange`・`cycleRange`)・`diff.go`・`diff_rows.go` (`rowMaker.rows`): 見出しの範囲、行の右の印、ファイルの一覧の印、コメントを断る行。裏の読み込みは `internal/tui/late` (新しい `…Msg` を `late_msgs_test.go` の表に)
- [x] 5.4 `J`/`K` で同じ行へ (対応する行が無いときの落ち着き先)
- [x] 5.5 テスト: カンプの 3 枚 (diff・diff-upper・diff-all)。下が変わっているときは印が出ず、見出しに注意が出る。main から全部で、ほかの段の行と消えた行にコメントできない。印が遅れて届いてもカーソルが動かない

終わり: カンプと照合済み。印の計算は、開いているファイルの分しか git を呼ばない (呼び出しの数をテストで数える)。

## 6. 積み直しの画面と merge の守り (design-tui.md 7 章、design-local.md 2 章)

- [x] 6.1 `internal/app/restack.go`: `Query.Restack(changeRef)` (わけ・段・下に入ったコミット・ぶつかりそうなファイル・コマンドの材料: remote の名前・載せる先・`under_oid`・GitHub にある oid)。コマンドの文字列は `CheckBranch`・`ValidOID`・remote の名前の検査を通った値だけで作り、引用する
- [x] 6.2 `internal/tui/restack.go`: 画面、`c` (写す。`copyref.go` と同じ道)・`@` (今の頼む道)・`o` (GitHub の stack のときだけ)。`b` の振り分け (design-tui.md 1 章の 5 つ)
- [x] 6.3 CLI・MCP: 変更の `stack.restack` (わけ・段・載せる先・前の下の head)。`yugao review restack <変更>` が同じコマンドを出す (読むだけ)
- [x] 6.4 merge の守り: `internal/app/merge.go` の `PrepareMerge` に、base のブランチを head にする PR の確かめ (`internal/github/pulls.go` に問い合わせ)。`fix_base` を「次」に。偽の GitHub にも
- [x] 6.5 `docs/design/adr/0102-one-fix-one-commit.md` に、積み直しの扱いを書き足す
- [x] 6.6 テスト: わけの 5 通り、`under_oid` が空のとき、変な名前のブランチ (空白・`;`・`$()`) がコマンドに引用されて出る、ほかの人の段を入れない。merge の守りの 2 通り (下が開いている・下が merge 済み) と、ふつうの PR が今までどおり merge できること

終わり: カンプ (restack) と照合済み。yugao が rebase・push を 1 度も動かさない (git の呼び出しをテストで見る)。

## 7. 始める・base を変える (design-local.md 2 章、design-tui.md 11 章)

- [x] 7.1 `internal/app/planned.go`・`startmine.go`: base の候補 (`BaseCandidates`。多くて 5 つ、近い順)。`StartMine` に base と「一緒に始める」
- [x] 7.2 `internal/tui/cross_planned.go` (`startPlanned`)・`start.go`、`internal/wire/planned_start.go` (`OpenPlanned`): 始める画面。候補が既定のブランチだけなら今までどおり
- [x] 7.3 `internal/app/set_base.go`: `SetBase` (PR の前の変更だけ。`actor` に `OpSetBase`)。TUI の `b`、CLI `yugao review base --set`、MCP `set_base`
- [x] 7.4 CLI `review start`・MCP `start_review` の結果に `base_candidates`。`base` を渡さないときの動きは変えない
- [x] 7.5 テスト: 候補の順、下が rebase されていて見つからないとき、一緒に始めて途中で失敗したとき、PR を出したあとの `SetBase` を断る、base を変えたあとスレッドの位置が読み直される

終わり: カンプ (start) と照合済み。agent も base を変えられる (design.md 12 章 A)。

## 8a. GitHub の stack の merge: 頼む・結果を見る (design-github.md 2 章・3.1〜3.4、design-tui.md 9 章)

- [x] 8a.1 `docs/design/adr/0103-github-api.md` を書き直す。`internal/github/rest.go` (決まったパス・ヘッダー・上限・エラーの分け方・`strictjson` の `BytesNewer`)・`merge_async.go` (頼む・結果)、stack の段の読み込み (`stack {entries}`)
- [x] 8a.2 偽の GitHub: `fakegithub/stacks.go` に、合図で結果を出す非同期の merge (202・200 の 2 通り・409・`failed`)、stack の PR への `mergePullRequest` を断ること、余分な欄
- [x] 8a.3 マイグレーション: `outbox` の `state` に `waiting`・`request_ref` (表の作り直し)、新しい表 `outbox_layers`。`internal/domain/outbox/outbox.go` の状態と、`waiting` を取り戻さない・捨てない決まり
- [x] 8a.4 段をまたぐ操作: `internal/app/publish.go` の `readOps` (と store の読み口) が `outbox_layers` を通すこと、段と payload が同じことの確かめ、段の変更での「進んでいる操作」の扱い (承認を作れない・閉じられない)
- [x] 8a.5 `internal/domain/outbox/merge.go`: `MergePayload.Stack`・`Layers`、`MergeDigest` (今の指紋は変えない)。`internal/app/merge.go`: `PrepareMerge` (入れる段・自分の取り込んだ変更だけ・そろわない段)・`build`・`sendMerge` (design-github.md 3.3 の 1〜5)・段ごとの記録 (`recordMerged`)。`internal/ghsync/merge.go` にポートの実装。送信のロックを待つ間は放す
- [x] 8a.6 TUI: `internal/tui/merge.go` (`mergeFlow`。入れる段・`J`/`K`・残る段・待つ表示)。片付けの段は、この段では出さない (「片付けは次の版で」ではなく、今の 1 枚ずつの片付けを merge のあとに案内する)
- [x] 8a.7 テスト: design-github.md 3.4 の表を 1 行ずつ。応答が切れたあとに merge が済んでいても成功になる。200 の `enqueued`。409 で `bypass_rules`・`merge_action` が違う依頼を引き継がない。承認のあとに下の段へ push されたら送らない。`failed` のとき 1 枚も閉じない。待つ間、段の変更で返信・merge の承認を作れない・ほかの変更の送信は進む。ほかの人の段・取り込んでいない段が入ると断る。段を変えると指紋が変わる。REST の宛先が偽のサーバーだけ (ほかのホスト・リダイレクトを拒む)

終わり: カンプ (merge) と照合済み (片付けの枠を除く)。照合を 1 つずつ外すとテストが落ちる。

## 8b. GitHub の stack の merge: 片付け・知らせ・ブラウザ (design-github.md 3.5、design-tui.md 2.2・9 章)

- [x] 8b.1 段ごとの片付け: payload の `MergeLayer.Cleanup`、`internal/app/cleanup.go`・`cleanup_remote.go` (段ごとの `delete_branch`)・`cleanup_retry.go` (base の付け替えを見てからの 1 回)。`internal/tui/merge_cleanup.go`
- [x] 8b.2 merge のあとの知らせ: `internal/tui/dash_results.go` (「残り 1 枚」)、merge 済みの薄い行と重なりの位置
- [x] 8b.3 ブラウザ: `internal/app/webscreens.go`・`webpicks.go`・`internal/webui` の merge の画面に、入れる段・残る段・段ごとの片付け (design.md 12 章 C)
- [x] 8b.4 テスト: 片付けは全部の段が入ってから。片付けの失敗で merge を戻さない。merge された head が承認と違う段は片付けない。いちばん上に入れた段のブランチを、付け替えのあとに消す

終わり: カンプ (merge・merged) と照合済み。設計・カンプと変えた所は [design-tui-notes-merge.md](design-tui-notes-merge.md)。

## 9. 2 枚以上を出す (design-github.md 4 章、design-tui.md 6 章)

- [x] 9.1 マイグレーション: `outbox` の承認と操作の種類の CHECK に `publish_stack` (表の作り直し)。`internal/domain/outbox`: payload・指紋。`internal/app/approval_kinds.go` に種類
- [x] 9.2 準備: `internal/app/approval_local.go` (`approvalLocal.current`) と `publish.go` (`Prepare`・`githubBase`) に「下の段が同じ承認で先に出る」段の読み方 (base は下の段の手元の head、`base_oid` は下の承認する `head_oid`)。`PrepareStack`
- [x] 9.3 送る: `internal/app/publish.go` (`sendPublish` に当たる所)・`internal/ghsync/sender.go`: design-github.md 4.3 の 1〜4。段ごとの記録 (`finishCreate`)。stack の REST (`internal/github/stacks.go`)
- [x] 9.4 TUI: `internal/tui/publish.go` (`pubFlow`。出す順・見た印・`s`・全部見るまで `y` を通さない)
- [x] 9.5 ブラウザ: `webscreens.go`・`internal/webui` に、出す順と段ごとの中身と stack にするか
- [x] 9.6 テスト: 2 枚目の push が失敗 → 1 枚目の PR は残り、上の段へ進まず、続きから送れる。応答が切れても PR を 2 つ作らない。下のブランチが承認した oid でなければ上を出さない。stack が 422・404 → PR はつないだだけで見える。見ていない段があると `y` が通らない。段の中身が変わると承認が外れる。`s` で外すと stack の呼び出しが無い。下がほかの人の PR のとき

終わり: カンプ (publish) と照合済み。

## 10. 文書と archive

- [x] 10.1 `docs/guide/` に手引き (積んだ PR)、`keys.md` (`go run -C scripts/helpkeys .`)、`glossary.md` (重なり・段・積み直し)、`respond-merge.md`・`open-pr.md`・`trouble.md` (base が変わった)。英語版 `docs/en/`。`site/.vitepress/config.mjs` の目次
- [x] 10.2 `docs/design/tui-views.md`、デザインカンプの更新 (実装に合わせた所)
- [x] 10.3 `openspec archive stacked-prs`、参照のパスを直す、`npm run -s spec:validate`
