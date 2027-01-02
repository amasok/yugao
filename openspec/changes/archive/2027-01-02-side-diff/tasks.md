# 作業: 差分を左右に並べる (`side-diff`)

`APPROVED` が置かれたあとに始める。1 ステージ = 1 PR。1 と 2 だけは並行できる (触るファイルが重ならない)。3 からは順番に進める。

どのステージも、終わりの条件に次を含める。
- `gofmt -l ./cmd ./internal` が空、`go build ./... && go vet ./...`、変えたパッケージのテスト (`internal/tui` は `-run` で絞る) が通る。
- 左右を選んでいないときの描画は、変わった語の強調のほか、1 文字も変わらない (今ある 1 列のテストを書き換えない)。
- 人に見せる文は `internal/i18n` の組。使い方の文書は日本語版と英語版を同じコミットで直す。
- 画面を変えたら、カンプと照合する。

## 1. 左右の対応・送り・溝の計算 (design.md 2 章の表・3 章・5 章。小〜中。2 と並行できる)

触るファイル: `internal/tui/side_path.go`・`side_gutter.go` (どちらも新)・`glyph.go`

- [x] 1.1 `side_path.go`: 入力は `row` ではなく、側・種類・前と後の段の数・案の組だけの小さな型 `sideRow` (3 で `row` から作る)。`makeSides([]sideRow) *sides` (前と後の段 = 行と何段目か、道、段ごとのコマ、かたまり)
- [x] 1.2 `side_path.go`: `(*sides) tops(cursor, side, room) (left, right int)` (案の中では、全部入る高さ)、`(*sides) across(cursor, to) int`、`sideHigh(room)` (A)・`sideMost(room)` (1 行の段の上限)
- [x] 1.3 `side_gutter.go`: `(*sides) gutter(left, right, room, cursorY)` (文字の種類と、追加・削除・変更)。`glyph.go` の `glyphSet`・`glyphASCII`・`makeGlyphs` に `┬`・`┴`・`┤`・`▁`・`▔`・`»`
- [x] 1.4 テスト: 決まった種から作った並び (1〜上限の段の行、左右で段の数が違う両側の行、枠、案) で、下へ動く間に左右とも後戻りしない・カーソルの行と入る案が全部見える・変わらない行の相手は自分自身・枠の間は反対側が止まる・線が重ならない・途中で切れる線が無い (design.md 5 章の決まり 5 を除く)。カンプの溝の形と合うこと。空の並び・高さ 1

終わり: 画面を変えずに、カンプと同じ溝が文字の表として出せる。

## 2. 変わった語の強調 (design-words.md。中。1 と並行できる)

触るファイル: `internal/tui/diff_words.go` (新)・`theme.go`・`diff_color.go`・`diff_search.go` (`paintFoundAt`)・`diff.go` (`renderRowIn` と、行を描く所)・`rows.go` (`row` に変わった語の位置)・`tui.go` (知らせの受け口)・`late_msgs_test.go` (知らせの型の表)・`docs/tui.md` と英語版

- [x] 2.1 `diff_words.go`: 語の切り方 `wordsOf`、似ている度合いと共通の語、かたまりの組 `wordPairs`、上限 (40 行・200 語・2,000 万回)。結果は hunk と行ごとのバイトの位置
- [x] 2.2 `diff_words.go`: 裏で計算する `wordCmd`・`gotWords` (`late.Reply`、8 ファイル分)。`codeCmd` を呼ぶ所に並べる
- [x] 2.3 `theme.go` の `palette` に `AddWord`・`DelWord`。`diff_color.go` の `codeLook.code` で地を替え、ファイルの頭の説明を直す。`renderRowIn` の 24 bit でない側は下線
- [x] 2.4 テスト: 組の決め方 (1 行足してずれたとき、似ていない行、0.5 の境目)、日本語・タブ・幅 2 の文字・結合する文字の位置、上限、優先の順 (検索・範囲・agent の行・`~`)、NO_COLOR で検索中は出ない、古い計算の結果を捨てる、地の色の濃さの差 4.5 以上。強調の無い行は今と 1 バイトも変わらない
- [x] 2.5 文書: `docs/tui.md` (差分・見た目と色) と英語版

終わり: 1 列の差分で、変わった語だけが濃く出る。

## 3. 左右の画面 (design.md 2〜6 章。大)

触るファイル: `internal/tui/side_view.go` (新)・`diff.go`・`diff_tree.go`・`diff_color.go` (`codeLook.row`)・`rows.go`・`diff_space.go` (`oldThread`)・`threadtalk.go`・`nav.go`・`help_screens_text.go`・`nav_text.go`・`text_read.go`・文書

- [x] 3.1 `rows.go` の `row` に `left` (スレッドが base 側) を足し、`diff.go` の `threadCard` と `diff_space.go` の `oldThread` で入れる。`side_view.go` に `row` → `sideRow` (段の数はまだ全部 1)
- [x] 3.2 `diff.go`: `diffView` に「左右を選んだ」と「いる側」、`diffState` に `sides`。`build` は**左右のときだけ**、会話の欄を除いた差分の幅と列の幅で行を作る (`newRowMaker` の `w`・`col`・`cardW`)。key に左右かどうかと列の幅
- [x] 3.3 `side_view.go`: 左右で出すか (`sideShown`。幅・`f.Hunks` が片側だけか空・`m.input != nil`)、足りない桁数、同じ幅の 2 つの列と溝。`lines` の 1 行を描く所を関数に出し、両方で使う。`renderRowIn`・`lineNums`・`codeLook.row` は、側があれば番号を 1 つだけ出す
- [x] 3.4 `diff.go` の `key`: `|`・`h`・`l` (`ctrl+w` も)、`moveTo` はいる側の行だけ。`treeKey` でも `|`。1 列へ戻すときの `off`。`h` のすぐあとの `l` は元の行へ。**「いる側」は 1 か所でそろえる**: カーソルを動かす所 (`toHit`・`gotoLine`・`placeMade`・`applyDiffWant`・`unfoldIn`・`keepCursor`・`stackLanding`・`nav.go` の戻る) では触らず、`build` とキーの処理の終わりに、行の出る側に合わせる関数を 1 つ呼ぶ
- [x] 3.5 **案を見てから受け入れる** (design.md 3 章): 画面に出ている段を返す関数を 1 つ作り、`lines` と `threadtalk.go` の `readFirst`・`readIn` で使う (`bodyview.go` は今のまま)
- [x] 3.6 左右では `V` を「`|` で 1 列にして選びます」と断る (5 まで)。1 列で範囲の途中に左右へ入れ替わったら (幅・`A`)、範囲をやめて `tDiffRangeDropped`
- [x] 3.7 `diff_tree.go`: `treeWidth` に左右のときの幅 (127 から)、`diffPanelTitle` に「左右まであと n 桁」「追加だけ」「削除だけ」(幅が足りないときは、隠し中の数・見た・残りより先に落とす)、`t` の案内
- [x] 3.8 `hintItems` に `h/l` (`n/N` か `p` の場所、無ければ最後の 1 つと入れ替え)、切り替えたときの下の行。`tDiffHelp`・`tHintCtrlW`
- [x] 3.9 テスト: **下が画面の外の案・切れている案は 1 回目の `a` で受け入れない (差分と会話の欄の両方)、全部見えている案は 1 回で受け入れる**、カンプの画面 (幅 96・120・128・160、NO_COLOR、ASCII)、幅 95・96・126・127、切り替えで同じ行に残る (消した行・足した行・枠の中)、検索・`}`・`:42`・履歴で側が決まる、`h`→`l` で元の行、1 行のコメントの位置 (前と後)、会話の欄、ほかの人の PR と Markdown の行でも `h/l` が出る、入力欄を開くと 1 列で閉じると左右、どの段も画面の幅を超えない、1 万行と 5,000 行のファイル
- [ ] 3.10 いくつかの端末で、`▁▔` と縦線が続いて見えるかを実際に見る。離れて見える端末があれば、利用者に見せて決める
  - 残り: リリースの前に人が見る
- [x] 3.11 文書: `go run -C scripts/helpkeys .`、`docs/tui.md` (差分・曖昧幅の章) と英語版。`docs/requirements.md` 7 章と `docs/design/stages.md` の「side-by-side」の行を、差分のタブには入ったことに直す

終わり: `|` で左右に切り替え、消した行と足した行に 1 行のコメントを書き、スレッドを読んで 1 列に戻れる。

## 4. 左右の長い行の折り返し (design-fold.md。中)

触るファイル: `internal/tui/side_fold.go` (新)・`side_view.go`・`diff.go` (`renderRowIn`・`ctrl+d` など)・`diff_color.go`・`diff_search.go`・文書

- [x] 4.1 `side_fold.go`: 行の文を段に分ける `foldLine(text, width, most)` (段ごとのバイトの範囲と字下げ、切れたか)。語の切れ目は 2 の `wordsOf` と同じ分け方。`build` で段の数を数えて `sideRow` に入れる (key に高さも)
- [x] 4.2 `codeLook.code`・`paintFoundAt`・`renderRowIn` が、行の一部 (段) だけを描けるようにする。続きの段の `»`・符号・`▌`・`▍`。1 列と 1 段の行は今と 1 バイトも変えない
- [x] 4.3 `ctrl+d/u/f/b` を段で数える。段の印のある行は両側とも狭い幅で折る
- [x] 4.4 テスト: 段をつなぐと元の文に戻る (折り目の空白のほか)、幅 2 の文字・結合する文字・タブ・字下げだけで 1 段を超える行 (幅 36 で空白 60 + `return x`)・確認の問いが 2 行以上のとき画面が動かない・切れ目の無い長い語、変わらない行は左右で同じ段の数 (幅が奇数・段の印あり)、色・検索の一致・変わった語が段をまたぐ、上限と `…` の先の一致、1 万字の行と 100 万字の行で遅くならない、`ctrl+d` で読まない行ができない、案を見てから受け入れる決まりが折った行のある画面でも守られる
- [x] 4.5 文書: `docs/tui.md` と英語版

終わり: 幅 96 でも、左右の長い行を切り替えずに読める。

## 5. 左右の範囲と、コメントの位置・題 (design.md 4 章。小〜中)

触るファイル: `internal/tui/diff.go` (`pickLines`・`moveTo`・`key`)・`diff_rows.go`・`input.go`・`ask_question.go`・`agent.go` (断りの文)・文書

- [x] 5.1 左右の `V`: いる側の行だけを選ぶ。途中の `|`・`h`・`l` の断り、1 列と左右が入れ替わったら範囲をやめる (両方の向き)。3.6 の断りを外す
- [x] 5.2 `pickLines`: いる側の行だけを数え、前の範囲が足した行を挟むときは base。足した行を挟んだときの断りの文を分ける。`diff_rows.go` の `lineThreads.ranged` を側ごとに
- [x] 5.3 `input.go` の `openLineComment`・`openLineDraft`・`openLineQuestion` の題に側を足す (左右のときだけ)
- [x] 5.4 テスト: 前と後それぞれの範囲の位置、範囲が消した行・足した行をまたぐとき、折り返した行を含む範囲、範囲の途中に幅・`A` で入れ替わる、題の文
- [x] 5.5 文書: `docs/tui.md` と英語版

終わり: 左右のまま、前と後のどちらでも範囲にコメントできる。

## 6. 残す・空白と検索の仕上げ (design.md 7・8 章。小〜中)

触るファイル: `internal/approvalkey/tuilayout.go`・`internal/tui/ports.go`・`overview_split.go`・`diff.go` (`|`)・`diff_space.go`・`diff_search.go`・`side_view.go`・文書

- [x] 6.1 `tuilayout.go`: `tuiLayoutDoc` に `diff_side`、`DiffSide()`・`SetDiffSide(bool)`。項目ごとの「変えた」の印、`write` の前の読み直し、`read` の項目ごとの確かめ。`ports.go` の `Layout` と `overview_split.go` の `memoryLayout` にも。`|` で `Save` (残せないときの知らせは `layoutMsg`)
- [x] 6.2 `diff_space.go`: `shownLine.del` を `row` まで持ち回り、前の列に前の文・その色・`was` の一致を出す (`diff_search.go` の `searchRow`。`was` の一致は前の側だけに付ける)。6 までの間は、前にも後の文を出す
- [x] 6.3 テスト: 2 つの TUI が別々の項目を書いても両方残る、幅の値がおかしくても左右の選びが残る、古い形のファイル、残せない置き場。`w` で隠した行の前と後の文、左右で段の数が違うとき
- [x] 6.4 文書: 残ることを `docs/tui.md` と英語版に。archive し、`review-tui` の Purpose の「unified の差分」を直す

終わり: 左右を選んで TUI を閉じ、開き直すと左右で始まる。
