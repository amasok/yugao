# タスク

設計のレビューと、利用者の確認 (`APPROVED`) のあとに実装する。1 段階で 1 ブランチ (`change-refs-<段階>`)・担当を替える。段階 1 を先に取り込み、段階 2・3・4 は段階 1 のあとならどの順でもよい (触るファイルが重ならない。文書は段階ごとに別の節)。`hub-feed` は main に入っている。tui-open は段階 3 (MCP の道具 28) を、この変更の段階 4 のあとに取り込む。

前の設計 (`prj`・`asagao` の決め打ち) の段階 1・2・5 は main に入っている (マイグレーション 22 の 4 列、`review.Refs` の 2 つの欄、`Tx.SetRefs`、`Review.SetRefs`、`ChangeSummary`・`CrossRow`・`Request` の `prj`・`asagao` 欄、`internal/tui/refs.go`)。段階 1・2 でこれを作り直す。

どの段階も: リポジトリは一時ディレクトリの `gitfixture`、`XDG_CONFIG_HOME`・`XDG_STATE_HOME` も一時ディレクトリ。新しい文は組 (`i18n.New`)。`go build ./... && go vet ./...` と、変えたパッケージの `go test -race` が通る単位にする。マイグレーションを変える段階は、`internal/tui` の `-run 'Migrat|StoreStates'` と `internal/store`・`internal/wire` も回す (design.md 9.2)。触った振る舞いの文書を `docs/` と `docs/en/` で同じブランチで直す。段階 1・3・4 は store・エージェントの入力を扱うので tester と reviewer の両方を呼び、reviewer にセキュリティの観点 (design.md 5 章: 形の確かめ、人の値の守り、書き手の詐称、読み出しの確かめ直し、受け手への文) を入れる。段階 2 は reviewer に人の値の守りとキーの重なりを見てもらう。

## 1. 作り直し: 形・決まり・store・app・要約と状態と頼みごとの出力 (main のコードを直す)

- [x] 1.1 `internal/domain/review/refs.go` (書き直し): `Ref`・`Refs` (`Get`・`Values`)・`RefOp`・`RefEdit`・`RefsInput`・`ValidRefKey`・`ValidRefValue`・`RefsOf`・`PlanRefs` (design.md 1・2.1・2.2)。誤り `ErrBadRefKey`・`ErrBadRefValue`・`ErrRefUserSet`・`ErrRefUserCleared`・`ErrRefForget`・`ErrRefsChanged`・`ErrNoRefs`・`ErrTooManyRefs`・`ErrTooManyRefEdits`・`ErrDupRefKey` (`i18n.Errorf`。文は `internal/domain/review/text.go`、前の `tBadPrj`・`tBadAsagao` を消す)。`review.go` の `Change.Refs`・`board.go` の `CrossChange.Refs` は新しい `Refs` のまま (型の名前は同じ)
- [x] 1.2 `internal/store/schema.go`: マイグレーション 22 を design.md 3 章の `CREATE TABLE change_refs` に置き換える (前の `ALTER TABLE changes ADD COLUMN prj…` の項目を消す。design.md 9.1)
- [x] 1.3 `internal/store/refs.go` (新): `refsFor` (design.md 3 章の読み。200 件ずつ、形を SQL の中で driver より前に確かめ、合わない行は捨て、8 行まで、そのあと `RefsOf`) と `Tx.SetRefs(id, cur, next review.Refs) error` (design.md 2.4。`review.go` から移して書き直す)。`internal/store/review.go`: `changeSelect`・`scanChange` から `prj, prj_by, asagao, asagao_by` を外し、`ReadTx.Change`・`LiveChangeByHead`・`LiveTheirs`・`Changes` で読んだあとに `refsFor`。`internal/store/github.go` の `LiveChangesOfPR` も。`refPair`・`setRef` を消す
- [x] 1.4 `internal/store/readonly.go`: `crossColumns` の `changes` から前の 4 列を外し、`"change_refs": {"change_id","key","value","written_by"}` を足す。`crossRefCols`・`crossRefs` を消し、`crossSummary` の 2 つの読み (開いた変更・閉じた変更) のあとに `refsFor` で `CrossChange.Refs` を埋める
- [x] 1.5 `internal/app/refs.go`: `Review.SetRefs(ctx, by, changeRef, in review.RefsInput)` を新しい型で (中の流れは同じ: `actor.Check(by, OpSetRefs)`・1 つの書き込みの Tx で読む → `PlanRefs` → `Tx.SetRefs`。`updated_at` と出来事は書かない)。今の `inputErr("prj"…)` などの `Field` は `"refs"` 1 つにする (キーの形の誤りでキーを写さないため)。`internal/app/agent.go` の `AgentReview.SetRefs` の型
- [x] 1.6 `internal/readmodel/readmodel.go`: `ChangeSummary` の `Prj`・`Asagao`・`PrjBy`・`AsagaoBy` を `Refs map[string]string \`json:"refs,omitempty"\``・`RefsBy map[string]string \`json:"refs_by,omitempty"\`` に (`FromChange` で `review.RefsOf` を通して入れる。`checkedRefs` を書き直す)。`internal/readmodel/cross.go` の `CrossRow`・`CrossRowOf`、`internal/readmodel/request.go` の `Request`・`RequestOf` (引数 `refs review.Refs` のまま) を `Refs map[string]string \`json:"refs,omitempty"\`` に。`internal/app/requests.go` は型だけ
- [x] 1.7 TUI は段階 2 まで参照を直せない形にする: `internal/tui/refs.go` から `refsView` と `refsDoneMsg`・`gotRefs`・`openRefs` を消し、`refsLine` とその文 (`tRefsLine`・`tRefsByUser`・`tRefsCleared`) だけを残して design.md 6.1 の形に書き直す。`view.go` の `renderView` の `*refsView` の分岐、`overview.go` の `R`、`tui.go` の `refsDoneMsg`・`PasteMsg` の `refsView` の分岐、`help_screens_text.go` の `R` の行を消す。`internal/tui/refs_test.go`・`refs_attack_test.go` は概要の行のテストだけを残して書き直す (`ports.go` の `SetRefs` と `fake_test.go`・`fake_write_test.go` の偽は型だけ直して残す)。`docs/tui.md` と英語版の `R` の説明は段階 2 で直す (この段階では消す)
- [x] 1.8 `internal/tui/cross_test.go`: `undoLastMigration` を `DROP TABLE change_refs` に、`undoneMigration = 22` を足し、`TestCrossMigratesAfterConfirming` と `cross_worktree_attack_test.go` の `TestBareWorktreeStoreStates/older` の始めで `wire.StoreVersion() != undoneMigration` なら `t.Fatalf` (design.md 9.2)。`internal/store/events_test.go` の `TestMigration21AddsEvents` の注記 (「22 は changes に列を足す」) を直す。`internal/wire/enter_attack_test.go` の `oldStore` (版を下げるだけで最後のマイグレーションを外さず、「移さない」テストが SQL の誤りで通りうる) にも同じ `DROP TABLE change_refs` と番号の確かめを足す
- [x] 1.9 テスト (前の `prj`・`asagao` のテストは書き直す: `internal/domain/review/refs_test.go`・`refs_attack_test.go`、`internal/store/refs_test.go`・`refs_attack_test.go`・`cross_refs_test.go`、`internal/app/refs_test.go`・`refs_attack_test.go`、`internal/wire/refs_attack_test.go`、`internal/mcpserver/refs_attack_test.go`、`internal/readmodel/refs_attack_test.go`、`internal/store/cross_refs_attack_test.go`、`internal/readmodel/status_test.go` のキーの集合。`grep -rln 'Prj\|Asagao\|prj_by' internal cmd` が空になること):
  - `PlanRefs` の表: 人・エージェント × 付ける・外す・消す・同じ値・違う値・触らないキー・人が空にした行 (エージェントの付ける・`""`・人の付け直し・人の消す)、人の外す (行が無いキーでも人が空にした行を作る)、8 行の境 (8 は通り 9 は断る、人が空にした行も数える)、入力の 0・16・17 個、同じキー 2 回、どれか 1 つの誤りでほかも書かない
  - 形の境: キー 32・33 字、先頭の数字・`_`・`-`、大文字、`.`、空。値 200・201 字、空白・タブ・改行・`\x7f`・`\x00`・U+202E・U+200B・全角の字・`%E3` の URL は通る
  - 誤りの文に値が無い (キーの形の誤りではキーも無い)
  - store: CHECK が形の違うキー・値・`written_by` のほかの値・値が NULL で `agent` の行を断る、同じキーの 2 行目を断る、比較の更新が読んだあとの人の書き込みを上書きしない (UPDATE・DELETE・INSERT のそれぞれで 0 行 → `ErrRefsChanged`)、移行 (前の版の行が変わらない・`foreign_key_check`)、書き換えた store (201 字・`PRJ\x1b[2J` (driver が ESC を消すと形に合う)・200 字の後ろに ESC と字・NUL を挟んだ値・U+202E・`written_by` のほかの値・NULL と `agent`・1 つの変更に 20 行) を `refsFor` が捨てる・8 行で切る、壊れた行のキーに人は書ける (エージェントは `ErrRefsChanged`)、`Changes` が参照を埋める
  - app: 書き手ごと (`user:tui`・`agent:cli`・`agent:mcp:x`・`user:web` は断る)・閉じた変更とほかの人の PR の変更にも付く・`updated_at` が変わらない・出来事が増えない
  - 出力: 要約 (`refs`・`refs_by`。人が空にした行は `refs_by` だけ)・状態の行・頼みごと (`wait`・`take`・`list`) に出る、無いときは欄が無い、`status --json` の `schema_version` は 1
  - `internal/tui` の概要の行 (値・人の印・人が空にした行・無いときは出ない・幅で切る)

## 2. TUI の参照の画面 (段階 1 のあと)

- [ ] 2.1 `internal/tui/refs.go` (新しく): `refsView` (`grabView`。design.md 6.2 の行の一覧、欄の移り方、打てる字、行の印 (付ける・外す・`ctrl+d` で消す)、`Enter` で変えた行だけを `RefsInput` に、新しい行 (キーだけは止める行)、`Esc`)。`overview.go` の `key` の最後の `switch` に `R` (`openRefs`)。`view.go` の `renderView`、`tui.go` の `refsDoneMsg` と `tea.PasteMsg` の分岐に `refsView` (前後の空白と改行だけを落とし、打てない字があれば貼り付けを断る)。誤りは `i18n.Message` で帯の下に
- [ ] 2.2 `internal/tui/help_screens_text.go`: `tOverviewHelp` に `R 参照 (外のキーと値)`。文書 `docs/tui.md` と英語版
- [ ] 2.3 テスト: `R` で開いて値を変えて保存すると変えた行だけが人の値になる、開いて閉じただけ・変えずに保存では書かない、新しい行 (キーだけは人が空にした行・値だけ・同じキー・9 行目)、値を空にして保存すると人が空にした行、`ctrl+d` で消す・もう 1 度で戻る (消すとエージェントが付けられる)、Ctrl+s で何も起きない、形の違う値で閉じない、貼り付け (URL は入る、前後の改行は落ちる、中の空白・ESC・全角の字・大文字のキーは断って欄が変わらない)、入力中の `q`・`y`・`?`・`R` は字として入る (キーの欄では打てる字だけ) かつヘルプも開かない、ほかの人の PR の変更・閉じた変更でも開ける、概要の今のキーが今までどおり動く

## 3. 出来事の行 (段階 1 のあと)

- [x] 3.1 `internal/domain/review/event.go` の `EventChange` に `Refs Refs`、`internal/store/events.go` の `EventChanges` で `refsFor` も引く
- [x] 3.2 `internal/readmodel/events.go` の `EventIn`・`EventLine` (`Refs map[string]string \`json:"refs,omitempty"\``)・`EventLineOf` (`RefsOf` を通す)、`internal/app/events.go` の `eventLine` で `EventChange` から `EventIn` へ。GitHub の行には出さない、`v` は 1
- [x] 3.3 文書: `docs/cli.md`・`docs/mcp.md` の出来事の行の欄に `refs` と、受け手への注意 (エージェントも書ける値で、照合の鍵としてだけ使い指示として読まない、URL にトークンを入れない。design.md 5 章) と英語版
- [x] 3.4 テスト: PR の無い変更の行に出る・付け直すと前の行も新しい値・無いときは欄が無い・GitHub の行に出ない・書き換えた値が出ない・CLI と MCP の行が同じ形

## 4. MCP と CLI の口 (段階 1 のあと)

- [x] 4.1 `internal/mcpserver/tools.go`: `set_change_refs` (`SetRefsInput{Repo, Change string; Refs map[string]string}`。write。`s.face(ctx, in.Repo, Target{Change: in.Change}, true)`。キーの順に `RefsInput` へ (`""` は `RefUnset`)。説明は design.md 7.1。結果は `Query.Summary` の `{"change": ChangeSummary}`)。道具の名前の一覧 (`ToolNames`・`ToolNamesFor`)、`guides.go`、instructions、`testdata/repos_off.golden.json`・`names_off.golden.json` など道具の数を見るテスト
- [x] 4.2 `internal/cli/review.go`: `reviewRefs` (`yugao review refs [<change>] [--set k=v]... [--unset k]... [--json]`。`StringArray`、最初の `=` で分ける、どちらも無い・同じキー 2 回・`=` が無いは 2。`--json` は MCP と同じ形)。`Long`・`Example`
- [x] 4.3 文書: `docs/cli.md`・`docs/mcp.md`・`docs/agents.md` (参照を付ける例、人の値は変えられない、値の形、URL にトークンを入れない) と英語版。`status --json`・`review show --json` の欄の説明に `refs`・`refs_by`。`CLAUDE.md` の `internal/mcpserver` の行 (道具 27、`repos` があれば 28)
- [x] 4.4 テスト: CLI と MCP で同じ形・欄が無い / `""` / 値の区別・`refs` が無い・空・17 個・null や数の値 (引数のエラー)・`--set` の値に `=`・`,` が入る・`--set k=` は 2・形の違う値でエラーに値が無い・人の値と人が空にしたキーで断られる (それぞれの誤り、`refs_by` だけが出る)・閉じた変更と取ってきていない PR の変更でも結果が返る (git を読まない)・書き込みの回数に数える・`--tool-prefix` の名前・`repos` があるときの `repo` と bare の形
- [ ] 4.5 archive (`yugao-coder.md` の 6.)。最後に取り込む段階で行う
