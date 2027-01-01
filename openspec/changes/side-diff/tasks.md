# 作業: 差分を左右に並べる (`side-diff`)

設計のレビューと利用者の確認 (`APPROVED`) のあとに始める。1 段 = 1 PR で、順番に進める。

どの段も、終わりの条件に次を含める。
- `gofmt -l ./cmd ./internal` が空、`go build ./... && go vet ./...`、変えたパッケージのテスト (`internal/tui` は `-run` で絞る) が通る。
- 左右を選んでいないときの描画が、変更の前と 1 文字も変わらない (今ある 1 列のテストを書き換えない)。
- 人に見せる文は `internal/i18n` の組。使い方の文書は日本語版と英語版を同じコミットで直す。
- 画面を変えた段は、カンプと照合する。

## 1. 振り分け・道・溝の計算 (design.md 2 章の表・3 章・5 章。小〜中)

- [ ] 1.1 `internal/tui/side_path.go` (新): `sideKind` (前・後・両方)、行の側 `sideOf(row)`、`makeSides(rows []row) *sides` (前と後の行の番号、道、かたまり)。スレッドの側は作るときに要るので、`rows.go` の `row` に `left` (スレッドが base 側) を足し、`diff.go` の `threadCard` と `diff_space.go` の `oldThread` で入れる
- [ ] 1.2 `side_path.go`: `(*sides) tops(cursor int, side sideKind, room int) (left, right int)` と、反対側の行 `(*sides) across(cursor int, to sideKind) int`
- [ ] 1.3 `internal/tui/side_gutter.go` (新): `(*sides) gutter(left, right, room, cursorY int) [][sideGutterW]gutterCell` (文字の種類と、追加・削除・変更)。`glyph.go` の `glyphSet`・`glyphASCII`・`makeGlyphs` に `┬`・`┴`・`┤`・`▁`・`▔` を足す
- [ ] 1.4 テスト `side_path_test.go`・`side_gutter_test.go`: 決まった種から作った差分で、下へ動く間に左右とも後戻りしない・カーソルの行が必ず見える・線が重ならない・途中で切れる線が無い (design.md 5 章の決まり 5 を除く)。カンプの溝の形と合うこと。追加だけ・削除だけ・行数の違う変更・かたまりの中の枠・空の並び・高さ 1

終わり: 画面を変えずに、カンプと同じ溝が文字の表として出せる。

## 2. 左右の画面 (design.md 2〜6 章。大)

- [ ] 2.1 `diff.go`: `diffView` に「左右を選んだ」と「いる側」、`diffState` に `sides`。`build` で列の幅に合わせて行を作り (`newRowMaker` の `w`・`col`・`cardW`)、`sides` を作る。`build` の key に左右かどうかと列の幅を足す。幅は、会話の欄を除いた差分の幅にする (`shownRows` と同じ求め方を 1 つの関数に出して、`build` と `lines` で使う)
- [ ] 2.2 `internal/tui/side_view.go` (新): 左右で出すか (`sideShown`。幅・片側だけ・行が無い)、足りない桁数、2 つの列と溝を並べて描く。`diff.go` の `lines` の 1 行を描く所を関数に出し、1 列と左右の両方で使う。`renderRowIn`・`lineNums`・`diff_color.go` の `codeLook.row` は、列の側があれば番号を 1 つだけ出す
- [ ] 2.3 `diff_tree.go`: `treeWidth` に左右のときの幅 (128 から) を足す。`diffPanelTitle` に「左右まであと n 桁」「追加だけ」「削除だけ」(幅が足りないときは、隠し中の数・見た・残りより先に落とす)。`t` の案内
- [ ] 2.4 `diff.go` の `key`: `|`・`h`・`l` (`ctrl+w` も)。`moveTo` はいる側の行だけを動く。範囲の途中の断り。`treeKey` でも `|`。1 列へ戻すときの `off`
- [ ] 2.5 `diff.go` の `pickLines`: いる側の行だけを数え、前の範囲が足した行を挟むときは base (`lineTarget`・`agent.go` の `sayLine`・`ask_question.go` の `questionLine` は、この関数を通るので変えない)。`diff_rows.go` の `lineThreads.ranged` を側ごとに
- [ ] 2.6 `hintItems` の `n/N` を `h/l` に、切り替えたときの下の行。`help_screens_text.go` の `tDiffHelp`、`nav_text.go` の `tHintCtrlW`
- [ ] 2.7 テスト: カンプの 15 枚のうち画面のもの (幅 80・96・120・128・160、NO_COLOR、ASCII)、切り替えで同じ行に残る (消した行・足した行・枠の中)、前と後それぞれの 1 行と範囲の位置、範囲が消した行・足した行をまたぐとき、検索・`}`・`:42`・履歴で側が決まる、幅を変えたとき、会話の欄を出したとき、どの行も画面の幅を超えない、1 万行と 5,000 行のファイル
- [ ] 2.8 いくつかの端末で、`▁▔` と縦線が続いて見えるかを実際に見る。離れて見える端末があれば、利用者に見せて決める
- [ ] 2.9 文書: `go run -C scripts/helpkeys .`、`docs/tui.md` (差分・見た目と色・曖昧幅の章) と英語版。`docs/requirements.md` 7 章と `docs/design/stages.md` の「side-by-side」の行を、差分のタブには入ったことに直す

終わり: `|` で左右に切り替え、消した行と足した行の両方にコメントを書き、スレッドを読んで 1 列に戻れる。

## 3. 残す・空白と検索の仕上げ (design.md 7・8 章。小〜中)

- [ ] 3.1 `internal/approvalkey/tuilayout.go`: `tuiLayoutDoc` に `diff_side`、`DiffSide()`・`SetDiffSide(bool)`。項目ごとの「変えた」の印、`write` の前の読み直し、`read` の項目ごとの確かめ。`internal/tui/ports.go` の `Layout` と `overview_split.go` の `memoryLayout` にも。`|` で `Save` (残せないときの知らせは `layoutMsg`)
- [ ] 3.2 `diff_space.go`: `shownLine.del` を `row` まで持ち回り、前の列に前の文・その色・`was` の一致を出す (`diff_search.go` の `searchRow`)
- [ ] 3.3 テスト: 2 つの TUI が別々の項目を書いても両方残る、幅の値がおかしくても左右の選びが残る、古い形のファイル、残せない置き場。`w` で隠した行の前と後の文
- [ ] 3.4 文書: 残ることを `docs/tui.md` と英語版に。archive し、`review-tui` の Purpose の「unified の差分」を直す

終わり: 左右を選んで TUI を閉じ、開き直すと左右で始まる。
