# タスク

設計のレビューと利用者の確認 (`APPROVED`) のあとに始める。2 段を 1 つの PR に入れ、段ごとに担当を替える。文書は日本語版と英語版を同じコミットで。

## 1. 基本の情報と見出し (design.md 1・2・4・8 章)

- [x] 1.1 `internal/tui/theme.go` の `setStyles`: `stTitle`・`stAuthor`。`ColorsFor` は `mdrender` の `Theme.Light()` で見る
- [x] 1.2 `internal/tui/overview.go`: `headLine` (新)・`overviewHead` (折ってから塗る、項目ごとの色、最後の空の行)。書き手の色は `render.go` の `whoMade` の隣の `whoStyle` (新)
- [x] 1.3 `internal/mdrender/render.go`: `plainTheme`・`WithNoColor`・`Theme.Light`・`normal`。`draw.go`: `fixStyle` (見出しの 6 段)、`plainHeadings` (新、`NO_COLOR` の形)、`styles`・`styleFor`、`colorDiffs` の明るい・暗いの見方
- [x] 1.4 `internal/tui/markdown.go` の `mdTheme`: `WithNoColor(th().noColor)`
- [x] 1.5 テスト (どれも今のコードで落ちる)
  - `internal/tui` `-run TestOverviewHead`: 題・書き手・枝・行の数の色、折り返した 2 行目の色、空の行、幅 40・80・120、項目より狭い幅でもはみ出さない、`NO_COLOR` と明るい背景 (`useColors` を呼ぶので `archtest` の `serialTests` に足す)、PR の前・出したあと・ほかの人の PR
  - `internal/tui` `-run TestHeadingColors`: `mdrender` の見出しの色が `palette` の `Accent`・`Muted` と同じ
  - `internal/mdrender` `-run TestHeadings`: 6 段の SGR、`#` が無い、`NO_COLOR` では 1 段目も `#` がある、暗い・明るい・ASCII、リストと引用の中の見出しの行が離れない、本文の `\#` はそのまま、`NO_COLOR` を付けても diff のコードの色の明るい・暗いが変わらない、控えが `NO_COLOR` で分かれる
  - 今のテストで `##` や行の番号を見ているものを直す
- [x] 1.6 文書: `docs/tui.md` の「Markdown の整形」(見出しと `NO_COLOR`) と概要の説明、`docs/en/tui.md` の同じ所

## 2. 絵文字・隠れたコメント・長い URL (design.md 3・5・6・7・8 章)

- [ ] 2.1 `internal/mdrender/emoji.go` (新): inline の parser と、幅のそろう形だけを通す `emojiText`。`draw.go` の `draw` で足し (`newParser` には足さない)、`makeSafe` で節を字に替える。`plainText` は字のまま。`go.mod` の `goldmark-emoji` を直接の依存に、`internal/archtest/rules_test.go` の `external` と ADR 0004 の表に 1 行
- [ ] 2.2 `internal/mdrender/render.go`: `wholeTheme`・`WithWhole`・`Result.Hidden`・`shortURL` (新、`clipURL` のあと)。`hidden.go` (新): `closedComments`。`draw.go` の `makeSafe`: `RawHTML`・`HTMLBlock`・`Link`・`Image`・`AutoLink`、`plainText` は隠さない `RawHTML` を字で出す
- [ ] 2.3 `internal/tui/markdown.go`: `mdJob.whole`・`mdWant`・`mdText`・`mdLines` (隠れたコメントの行)・`mdLinesWhole` (新)・`mdCmd`、`diff.go` の `askMD`。`view.go` の `hidesView` と、それを満たす概要・コメント・差分・スレッド・対応・`tabsView`。`Model.hides`・`Model.peeking` (`dash_peek.go` の `peekStart` が立てる)。文は `tabs_text.go` の `tMDHidden` (`NewN`)
- [ ] 2.4 「全部出す」所を `mdLinesWhole` に: `publish.go` の `all`、`sendall.go` の `textLines`、`input.go` の `renderInput`、`openspec.go`、`response_proposal.go` の `replyFrame`、`response.go` の積んだ返信と届かなかった返信、`commentbox.go` の `commentBlocks` (`ghDraft`)、`threadcard.go` の `planItemOf` (`waiting` のとき)。`preview.go` の `refresh`・`build` は `WithWhole(true)`。`commentbox.go` の `commentBlock.mdWhole`・`boxKey.mdWhole`・`framedBody`
- [ ] 2.5 テスト (どれも今のコードで落ちる)
  - `internal/mdrender` `-run TestEmoji`: design.md 5 章の表の形ごと、知らない名前、`main.go:100:`、`完了:tada:です`、コード・URL・HTML・alt・`\:car:`、ASCII。名前の表の全部を回し、替えた字の `ansi.StringWidth` と 1 字ずつの幅の和が同じ
  - `internal/mdrender` `-run TestHiddenComments`: 6.1 の表の行ごと、文の途中・続けて 2 つ・リスト・引用・表の中、画像の alt の中、コメントだけの本文、yugao の印も数える、`WithWhole` では全部出て `Hidden` は 0
  - `internal/mdrender` `-run TestShortURL`: 7 章の表の行ごと、相手がいつも全部残る (でたらめな URL の fuzz も)、上限の前後、字の途中で切らない、`WithWhole` では縮まない、ASCII の `...`
  - `internal/mdrender` `-run TestWholeCache`: 同じ本文と幅で、縮めた結果と全部の結果が混ざらない
  - `internal/tui` `-run TestMDPlaces`: 3 章の表の行ごとに、コメントの中身と長い URL が出るか・知らせる行が出るか。同じ文のコメントと下書きを続けて描いても枠の控えが混ざらない。本文に偽の行 (`###### 隠れたコメント 0 件…` も) を書いても、本物が先頭に出る。`m` を受けない画面 (agent のタブ・題と本文の行・ダッシュボードのプレビュー) では全部出る。まとめの 4 行・切った枠で行が見える。幅 40
  - 今のテスト (`mdrender_attack_test.go` の `hidden-comment` など) を新しい決まりに直す。守りのテスト (termsafe・SGR・OSC 8・時間の上限) は変えずに通す
- [ ] 2.6 文書: `docs/tui.md` の「Markdown の整形」(絵文字・隠れたコメント・長い URL・どこで全部出るか・縮めた URL は `m` で写す) と PR を出す確認の画面の説明、`docs/en/tui.md` の同じ所、`CLAUDE.md` の `internal/mdrender` の行
- [ ] 2.7 仕上げ: archive と `npm run -s spec:validate`
