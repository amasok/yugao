# タスク

設計のレビューと、利用者の確認 (`APPROVED`) のあとに実装する。設計を main に取り込んでから、1 段階で 1 ブランチ (`change-refs-<段階>`)・担当を替える。段階は順に取り込む。`hub-feed` (#214・#215) が `internal/readmodel/events.go`・`internal/mcpserver/tools.go`・`docs/cli.md`・`docs/mcp.md` を触るので、段階 2・3 は `hub-feed` を取り込んだあとに始める。マイグレーションは段階 1 の 1 つだけ (番号はリーダーが決める。今の見込みは 22)。

どの段階も: リポジトリは一時ディレクトリの `gitfixture`、`XDG_CONFIG_HOME`・`XDG_STATE_HOME` も一時ディレクトリ。新しい文は組 (`i18n.New`)。`go build ./... && go vet ./...` と、変えたパッケージの `go test -race` が通る単位にする。触った振る舞いの文書を `docs/` と `docs/en/` で同じブランチで直す。段階 1・2・3 は store・エージェントの入力を扱うので tester と reviewer の両方を呼び、reviewer にセキュリティの観点 (design.md 5 章: 形の確かめ、人の値の守り、書き手の詐称、読み出しの確かめ直し) を入れる。段階 4 は reviewer に人の値の守りとキーの重なりを見てもらう。

## 1. 値の形・決まり・store (domain・store)

- [ ] 1.1 `internal/domain/review/refs.go` (新): `Refs`・`RefsInput`・`ValidPrj`・`ValidAsagao`・`PlanRefs(cur, by actor.Kind, in)` (design.md 1・2.2)。誤り `ErrBadPrj`・`ErrBadAsagao`・`ErrRefUserSet`・`ErrNoRefs` (どちらも触らない) を組 (`i18n.Errorf`) で。`Change` に `Refs Refs` を足す
- [ ] 1.2 `internal/domain/actor/actor.go`: `OpSetRefs` (`{KindUser, KindAgent}`) を表と `Ops` に
- [ ] 1.3 `internal/store/schema.go`: マイグレーション (design.md 3 章の 4 列と CHECK)
- [ ] 1.4 `internal/store/review.go`: `changeSelect`・`scanChange` で 4 列を読み、形と書き手の集合を確かめ直す。`Tx.SetRefs(id, cur, next review.Refs) error` (design.md 2.4 の条件付きの更新。0 行なら `ErrRefUserSet`)。`internal/app` の Tx のポートに `SetRefs`
- [ ] 1.5 テスト: `PlanRefs` の表 (人・エージェント × 付ける・外す・同じ値・違う値・触らないキー、形の境 (64・65 字、先頭の `.`・`-`、大文字、20・21 桁、`desk:` + 15・16・17 字、大文字の 16 進、空白・改行・URL))、CHECK が形の違う値と `prj_by` のほかの値を断る、条件付きの更新が読んだあとの人の書き込みを上書きしない、移行 (前の版の行が変わらない・4 列が NULL・`foreign_key_check`)、`scanChange` が書き換えた値を無いものとして読む

## 2. ユースケースと出力 (app・readmodel・store の読み)

- [ ] 2.1 `internal/app/refs.go` (新): `Review.SetRefs(ctx, by, changeRef, in review.RefsInput) (review.Change, error)` (`actor.Check(by, OpSetRefs)`・1 つの Tx で読む → `PlanRefs` → `Tx.SetRefs`。`updated_at` と出来事は書かない)。`internal/app/agent.go` の `AgentReview` に `SetRefs`、`internal/archtest/agentface_test.go` の固定を直す
- [ ] 2.2 `internal/readmodel/readmodel.go`: `ChangeSummary` に `Prj`・`Asagao`・`PrjBy`・`AsagaoBy` (`omitempty`)、`FromChange` で入れる
- [ ] 2.3 `internal/readmodel/request.go`・`internal/app/requests.go`: `Request` に `Prj`・`Asagao`、`RequestOf` に変更の参照を渡す (`listRequests`・`RequestTaken` の `tx.Change` から)
- [ ] 2.4 `internal/domain/review/board.go` の `CrossChange` と `internal/store/readonly.go` の `crossSummary` (開いた変更・閉じた変更の 2 つの読み、`txt(…, "64")`)・`crossColumns` に参照、`internal/readmodel/cross.go` の `CrossRow` に `Prj`・`Asagao` (`CrossRowOf` で確かめ直す)。`status --json` のキーの集合を固定したテストの表を直す
- [ ] 2.5 `internal/domain/review/event.go` の `EventChange`、`internal/store/events.go` の `EventChanges`、`internal/readmodel/events.go` の `EventIn`・`EventLine`・`EventLineOf`、`internal/wire/events.go` で `EventChange` から `EventIn` へ (design.md 4 章。GitHub の行には出さない、`v` は 1)
- [ ] 2.6 テスト: `SetRefs` の書き手ごと (`user:tui`・`agent:cli`・`agent:mcp:x`・`user:web` は断る)・閉じた変更とほかの人の PR の変更にも付く・`updated_at` が変わらない・出来事が増えない。出力: 要約・状態の行・頼みごと・出来事の行に出る、無いときは欄が無い、付け直すと前の出来事の行も新しい値、書き換えた store の値 (制御文字・長い値・形の違う値・`prj_by` のほかの値) が出ない

## 3. MCP と CLI の口

- [ ] 3.1 `internal/mcpserver/tools.go`: `set_change_refs` (`SetRefsInput{Repo, Change string; Prj, Asagao *string}`。write。説明は design.md 7.1。結果は `{"change": ChangeDetail}`)。道具の名前の一覧 (`ToolNames`・`ToolNamesFor`)、`guides.go`、instructions、`testdata/repos_off.golden.json`・`names_off.golden.json` など道具の数を見るテスト
- [ ] 3.2 `internal/cli/review.go`: `reviewRefs` (`yugao review refs [<change>] [--prj] [--asagao] [--json]`。`Flags().Changed` で触らない・値・外すを分ける。どちらも無ければ 2)。`Long`・`Example`
- [ ] 3.3 文書: `docs/cli.md`・`docs/mcp.md`・`docs/agents.md` (prj と asagao を付ける例、人の値は変えられない) と英語版。`events` の行の欄・`status --json` の欄の説明に `prj`・`asagao`。`CLAUDE.md` の `internal/mcpserver` の行 (道具の数 27・28)
- [ ] 3.4 テスト: CLI と MCP で同じ形・欄が無い / 空 / 値の区別・どちらも無い呼び出し・形の違う値でエラーに値が無い・人の値で断られる・書き込みの回数に数える・`--tool-prefix` の名前・`repos` があるときの `repo`

## 4. TUI

- [ ] 4.1 `internal/tui/overview.go`: `overviewLeft` に参照の行 (design.md 6.1)、`key` の最後の `switch` に `R` (開いた画面の変更で `refsView` を開く)
- [ ] 4.2 `internal/tui/refs.go` (新): `refsView` (`grabView`。2 つの欄、`Tab`・`shift+Tab`・`↑`・`↓`・`backspace`・`ctrl+u`・`Enter`・`Esc`。打てる字は 1 章の字だけ。変えた欄だけを `RefsInput` に。形の誤りは欄の下に出して閉じない)。`ports.go` の画面のポートに `SetRefs`、`fake_test.go` の偽にも
- [ ] 4.3 `internal/tui/help_screens_text.go`: `tOverviewHelp` に `R 参照 (prj・asagao)`。文書 `docs/tui.md` と英語版
- [ ] 4.4 テスト: 概要の行 (両方・片方・無し・人と エージェントの印)、`R` で開いて保存すると変えた欄だけが人の値になる、開いて閉じただけでは書かない、Ctrl+s で何も起きない、形の違う値で閉じない、入力中の `q`・`y` は字として入り、`?`・`R` は入らず、ヘルプも開かない、ほかの人の PR の変更・閉じた変更でも開ける、概要の今のキー (design.md 6.2 の一覧) が今までどおり動く
- [ ] 4.5 archive (`yugao-coder.md` の 6.)
