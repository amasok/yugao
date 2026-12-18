# タスク

設計のレビューと、利用者の確認 (`APPROVED`) のあとに実装する。設計を main に取り込んでから、1 段階で 1 ブランチ (`change-refs-<段階>`)・担当を替える。段階は順に取り込む。`hub-feed` (#214・#215) が `internal/readmodel/events.go`・`internal/app/events.go`・`internal/mcpserver/tools.go`・`docs/cli.md`・`docs/mcp.md` を触るので、段階 3・4 は `hub-feed` を取り込んだあとに始める (段階 1・2 は待たずに始めてよい)。マイグレーションは段階 1 の 1 つだけ (番号はリーダーが決める。今の見込みは 22)。

どの段階も: リポジトリは一時ディレクトリの `gitfixture`、`XDG_CONFIG_HOME`・`XDG_STATE_HOME` も一時ディレクトリ。新しい文は組 (`i18n.New`)。`go build ./... && go vet ./...` と、変えたパッケージの `go test -race` が通る単位にする。触った振る舞いの文書を `docs/` と `docs/en/` で同じブランチで直す。段階 1〜4 は store・エージェントの入力を扱うので tester と reviewer の両方を呼び、reviewer にセキュリティの観点 (design.md 5 章: 形の確かめ、人の値の守り、書き手の詐称、読み出しの確かめ直し) を入れる。段階 5 は reviewer に人の値の守りとキーの重なりを見てもらう。

## 1. 値の形・決まり・store (domain・store)

- [x] 1.1 `internal/domain/review/refs.go` (新): `Refs`・`RefsInput`・`ValidPrj`・`ValidAsagao`・`PlanRefs(cur, by actor.Kind, in)` (design.md 1・2.2)。誤り `ErrBadPrj`・`ErrBadAsagao`・`ErrRefUserSet`・`ErrRefUserCleared`・`ErrRefsChanged`・`ErrNoRefs` (どちらも触らない) を組 (`i18n.Errorf`) で。`Change` に `Refs Refs` を足す
- [x] 1.2 `internal/domain/actor/actor.go`: `OpSetRefs` (`{KindUser, KindAgent}`) を表と `Ops` に
- [x] 1.3 `internal/store/schema.go`: マイグレーション (design.md 3 章の 4 列と CHECK)
- [x] 1.4 `internal/store/review.go`: `changeSelect`・`scanChange` で 4 列を読み、形と書き手の集合を確かめ直す。`Tx.SetRefs(id, cur, next review.Refs) error` (design.md 2.4 の読んだ値との比較。変えたキーだけ。0 行なら `ErrRefsChanged`)。`internal/app` の Tx のポートに `SetRefs`
- [x] 1.5 テスト: `PlanRefs` の表 (人・エージェント × 付ける・外す・同じ値・違う値・触らないキー・人が空にしたあと (エージェントの付ける・`""`・人の付け直し)、形の境 (64・65 字、先頭の `.`・`-`、大文字、20・21 桁、`desk:` + 0・1・32・33 字、`desk:` の後ろの大文字・`.`・`-`、空白・改行・URL))、CHECK が形の違う値と `prj_by` のほかの値を断る、比較の更新が読んだあとの人の書き込みを上書きしない (0 行で `ErrRefsChanged`)、移行 (前の版の行が変わらない・4 列が NULL・`foreign_key_check`)、`scanChange` が書き換えた値 (65 字の正しい字だけの `prj` を含む) を無いものとして読む

## 2. ユースケースと、要約・状態・頼みごとの出力 (app・readmodel・store の読み)

- [x] 2.1 `internal/app/refs.go` (新): `Review.SetRefs(ctx, by, changeRef, in review.RefsInput) (review.Change, error)` (`actor.Check(by, OpSetRefs)`・1 つの書き込みの Tx で読む → `PlanRefs` → `Tx.SetRefs`。`updated_at` と出来事は書かない)。`internal/app/agent.go` の `AgentReview` に `SetRefs`、`internal/archtest/agentface_test.go` の固定を直す
- [x] 2.2 `internal/readmodel/readmodel.go`: `ChangeSummary` に `Prj`・`Asagao`・`PrjBy`・`AsagaoBy` (`omitempty`。`*By` は値のあるキーだけ)、`FromChange` で入れる
- [x] 2.3 `internal/readmodel/request.go`・`internal/app/requests.go`: `Request` に `Prj`・`Asagao`。`RequestOf` に変更の参照を渡す (`listRequests`・`RequestTaken` の `tx.Change` から)。`finish_request` (`internal/mcpserver/tools.go`)・`yugao agent finish` (`internal/cli/requests.go`) は今の `RequestOf(r, 0, …)` のまま、参照を出さない (design.md 4 章)
- [x] 2.4 `internal/domain/review/board.go` の `CrossChange` と `internal/store/readonly.go` の `crossSummary` (開いた変更・閉じた変更の 2 つの読み。`prj` は `txt(…, "65")`、`asagao` は `txt(…, "38")`)・`crossColumns` に参照、`internal/readmodel/cross.go` の `CrossRow` に `Prj`・`Asagao` (`CrossRowOf` で確かめ直す)。`status --json` のキーの集合を固定したテストの表を直す
- [x] 2.5 テスト: `SetRefs` の書き手ごと (`user:tui`・`agent:cli`・`agent:mcp:x`・`user:web` は断る)・閉じた変更とほかの人の PR の変更にも付く・`updated_at` が変わらない・出来事が増えない。出力: 要約・状態の行・頼みごと (`wait`・`take`・`list`) に出る、無いときは欄が無い、書き換えた store の値 (制御文字・長い値・形の違う値・`prj_by` のほかの値) が出ない

## 3. 出来事の行 (store・app・readmodel。`hub-feed` のあと)

- [ ] 3.1 `internal/domain/review/event.go` の `EventChange` に `Prj`・`Asagao`、`internal/store/events.go` の `EventChanges` で読む (`txt` は 2.4 と同じ長さ。確かめ直す)
- [ ] 3.2 `internal/readmodel/events.go` の `EventIn`・`EventLine` (`prj`・`asagao`、`omitempty`)・`EventLineOf`、`internal/app/events.go` の `eventLine` で `EventChange` から `EventIn` へ。GitHub の行には出さない、`v` は 1
- [ ] 3.3 文書: `docs/cli.md`・`docs/mcp.md` の出来事の行の欄に `prj`・`asagao` と英語版
- [ ] 3.4 テスト: PR の無い変更の行に出る・付け直すと前の行も新しい値・無いときは欄が無い・GitHub の行に出ない・書き換えた値が出ない・CLI と MCP の行が同じ形

## 4. MCP と CLI の口 (`hub-feed` のあと)

- [ ] 4.1 `internal/mcpserver/tools.go`: `set_change_refs` (`SetRefsInput{Repo, Change string; Prj, Asagao *string}`。write。`s.face(ctx, in.Repo, Target{Change: in.Change}, true)`。説明は design.md 7.1 (null は触らない)。結果は `Query.Summary` の `{"change": ChangeSummary}`)。道具の名前の一覧 (`ToolNames`・`ToolNamesFor`)、`guides.go`、instructions、`testdata/repos_off.golden.json`・`names_off.golden.json` など道具の数を見るテスト
- [ ] 4.2 `internal/cli/review.go`: `reviewRefs` (`yugao review refs [<change>] [--prj] [--asagao] [--json]`。`Flags().Changed` で触らない・値・外すを分ける。どちらも無ければ 2。`--json` は MCP と同じ形)。`Long`・`Example`
- [ ] 4.3 文書: `docs/cli.md`・`docs/mcp.md`・`docs/agents.md` (prj と asagao を付ける例、人の値は変えられない) と英語版。`status --json` の欄の説明に `prj`・`asagao`。`CLAUDE.md` の `internal/mcpserver` の行 (道具の数 27・28)
- [ ] 4.4 テスト: CLI と MCP で同じ形・欄が無い / null / 空 / 値の区別・どちらも無い呼び出し・形の違う値でエラーに値が無い・人の値と人が空にしたキーで断られる (それぞれの誤り、`prj_by: "user"` だけが出る)・閉じた変更と取ってきていない PR の変更でも結果が返る (git を読まない)・書き込みの回数に数える・`--tool-prefix` の名前・`repos` があるときの `repo` と bare の形

## 5. TUI

- [ ] 5.1 `internal/tui/overview.go`: `overviewLeft` に参照の行 (design.md 6.1。人が空にしたキーは「あなたが空にした」、両方無く人が空にしたキーも無ければ出さない)、`key` の最後の `switch` に `R` (開いた画面の変更で `refsView` を開く)
- [ ] 5.2 `internal/tui/refs.go` (新): `refsView` (`grabView`。2 つの欄、`Tab`・`shift+Tab`・`↑`・`↓`・`backspace`・`ctrl+u`・`Enter`・`Esc`。打てる字は 1 章の字だけ。変えた欄だけを `RefsInput` に。形の誤りは欄の下に出して閉じない)。`internal/tui/tui.go` の `tea.PasteMsg` の分岐に `refsView` を足す (termsafe を通し、使える字だけ)。`ports.go` の画面のポートに `SetRefs`、`fake_test.go` の偽にも
- [ ] 5.3 `internal/tui/help_screens_text.go`: `tOverviewHelp` に `R 参照 (prj・asagao)`。文書 `docs/tui.md` と英語版
- [ ] 5.4 テスト: 概要の行 (両方・片方・無し・人とエージェントの印・人が空にした)、`R` で開いて保存すると変えた欄だけが人の値になる、開いて閉じただけでは書かない、Ctrl+s で何も起きない、形の違う値で閉じない、貼り付け (`desk:` の id、改行や大文字の混じったもの)、入力中の `q`・`y` は字として入り、`?`・`R` は入らずヘルプも開かない、ほかの人の PR の変更・閉じた変更でも開ける、概要の今のキー (design.md 6.2 の一覧) が今までどおり動く
- [ ] 5.5 archive (`yugao-coder.md` の 6.)
