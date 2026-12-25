# 作業: 差分を読みやすくする (`diff-reading`)

設計のレビューと利用者の確認 (`APPROVED`) のあとに始める。1 段 = 1 PR。段 1〜3 は互いに独立していて、順番を入れ替えてよい。`send-all` と同じファイル (`internal/tui/key_table.go`・`diff.go`・`internal/store/schema.go`・`internal/domain/actor/actor.go`) を触るので、始める前に main を取り込む。

どの段も、終わりの条件に次を含める。
- `gofmt -l ./cmd ./internal` が空、`go build ./... && go vet ./...`、変えたパッケージのテスト (`internal/tui` は `-run` で絞る) が通る。
- 人に見せる文は `internal/i18n` の組 (日本語と英語)。使い方の文書は日本語版と英語版を同じコミットで直す。
- キーを足したら `go run -C scripts/helpkeys .` で早見表を作り直す。
- カンプと照合し、変えた所はカンプも直す。

## 1. ファイルの「見た」 (design-seen.md。中)

- [ ] 1.1 `internal/domain/anchor/anchor.go`: `File` に `OldMode`・`NewMode`・`OldOID`・`NewOID`、`Line` に `NoEOL`。`internal/domain/anchor/digest.go` (新): `FileDigest(File) [32]byte`
- [ ] 1.2 `internal/gitrepo/diff.go`: `Diff` に `--full-index`、`ParseDiff` で `index`・`old mode`・`new mode`・`new file mode`・`deleted file mode`・`\ No newline` を読む
- [ ] 1.3 `internal/store/schema.go` の末尾に `file_seen`、`internal/store/file_seen.go` (新): 読み・置く・消す・件数の上限
- [ ] 1.4 `internal/domain/actor/actor.go`: `OpMarkFileSeen` (`user:tui` だけ)。`internal/app/file_seen.go` (新): `MarkFileSeen(ctx, by, changeRef, base, head, pathKey, digest, seen)` (今の base・head と違えば断る)、`Query.FileSeen(ctx, viewer, changeRef)` (path_key → 指紋)
- [ ] 1.5 `internal/readmodel/readmodel.go`: `DiffFile` に `PathKey`・`Digest` (JSON に出さない)、`FromDiff` で埋める (同じパスの分は 1 つの指紋)
- [ ] 1.6 TUI: `internal/tui/file_seen.go` (新) に印の持ち方 (`m.diff` の指紋と比べる)・overview と一緒の読み直し・出している差分と `m.diff` の head が同じかの確かめ・`v`・`]v`・`[v` と下の行の文。新しい `…Msg` を `late_msgs_test.go` の表に。`diff.go` の `key`・`hintItems` (design.md 2 章の表)・`motion.go` の `twoKeys`・`motionHints`、`diff_tree.go` の `treeRows`・`treeTitle`・`treeKey`・`diffPanelTitle`、`files_view.go` の `lines`・`title`・`key`、`key_table.go`・`help_text.go`、`ports.go`
- [ ] 1.7 `internal/mcpserver` の `get_diff` の説明と、CLI の `--json` に `seen`: `readmodel.DiffFile` の `Seen` を、`internal/app/diff.go` の `DiffRange` が全体の範囲のときだけ埋める。`diffmemo.go` には控えない (design.md 5 章の 1 で「読ませる」と決まったときだけ)。schema の写しがあれば直す
- [ ] 1.8 `internal/archtest`: `file_seen` を読むのは差分の読み取りだけ
- [ ] 1.9 テスト: design-seen.md 7 章
- [ ] 1.10 文書: `docs/guide/keys.md`・`docs/tui.md` と英語版

終わり: 数ファイルの変更を `v` だけで読み終えられ、修正コミットを積むと変わったファイルだけが `↻` になる。

## 2. 空白だけの変更を隠す (design-space.md。中)

- [ ] 2.1 `internal/domain/anchor/space.go` (新): `Spaces(File) SpaceView` (対・hunk ごとの「全部空白だけ」・隠さなかった数・上限)、言語の表。行を番号に置き換え、頭と終わりの一致を除いてから LCS
- [ ] 2.2 `internal/gitrepo/diff.go` と `anchor.Line` の `NoEOL` (段 1 が先なら済み)
- [ ] 2.3 `internal/app/diff.go`: `DiffSpaces(ctx, viewer, DiffInput)` (base と head の oid が画面のものと違えば断る)。`internal/readmodel` に行の番号だけの写し
- [ ] 2.4 TUI: `internal/tui/diff_space.go` (新) に状態・裏の計算 (`late`。新しい `…Msg` は `late_msgs_test.go` の表に)・`w`。`hintItems` に `w 空白を戻す`。`diff_rows.go` の `rowMaker.hunks` で対と「⋯」の行、`lineThreads.under`・`between` で両側のスレッド。`diff.go` の `build` の key・`idOf`・`keepCursor`・`renderRowIn` の `~`・`enter`、`pickLines`・`lineTarget`
- [ ] 2.5 `diff_search.go` の `hits`・`nextHit`・`toHit`・`searchRow` (対の両側を 1 つの行として数える)、`motion.go` の `:行`、コメントの一覧からの移動: 移動先の hunk を開く
- [ ] 2.6 `diff_tree.go` の `treeRows`・`diffPanelTitle`、`files_view.go`: 「空白」と隠し中の数。`key_table.go`・`help_text.go`
- [ ] 2.7 `send-all` の push の見た記録を付ける所: 差分全体のどこかに隠した行がある間は付けない (その段が main にあるとき。無ければ `send-all` の tasks に書き足す)
- [ ] 2.8 テスト: design-space.md 6 章
- [ ] 2.9 文書: `docs/guide/keys.md`・`docs/tui.md` と英語版

終わり: 字下げだけが変わった Go のファイルが「⋯」の案内だけになり、同じ変更の Python のファイルは全部出る。

## 3. 差分のタブの色 (design-color.md。中〜大)

- [ ] 3.1 `go.mod` で chroma を直接の依存に (版は同じ)。`internal/archtest/rules_test.go` の `layers`・`external` と、ADR 0004 の表
- [ ] 3.2 `internal/codelex/codelex.go` (新): `Lines`・種類の表・許可する言語の表・上限・期限・panic の受け止め・行の一致の確かめ。`TestMain` の `testguard`、CLAUDE.md のパッケージの表
- [ ] 3.3 `internal/app/filetext.go` (新): `Query.FileText(ctx, viewer, changeRef, rng, path)`。差分にあるパスの base 側と head 側だけを読み、`VisibleText` を通す。512 KiB まで
- [ ] 3.4 `internal/tui/theme.go`: `palette` の 7 色と、24 ビットのときだけの明るい表の Add・Del、`makeTheme`・`setStyles`。`tui.go` の `Update` で `tea.ColorProfileMsg`
- [ ] 3.5 `internal/tui/diff_color.go` (新): 裏の読みと字句分け (`late`・`late_msgs_test.go` の表・`context`・控え 8 つ・置き去りの数)、行に色を付ける関数 (地の順は design.md 4 章)
- [ ] 3.6 `internal/tui/diff.go` の `renderRowIn` と `diffView.lines` (agent が指した行の `ansi.Strip`)、`diff_search.go` の `paintFound`、段の印の色
- [ ] 3.7 テスト: design-color.md 7 章。1,000 行の画面の描画のベンチマークを足す
- [ ] 3.8 文書: `docs/tui.md` の色の表と英語版

終わり: 行をまたぐコメントのある Go の差分が正しい色で出て、NO_COLOR と 256 色の描画は今と 1 文字も変わらない。

## 4. ほかの画面の色 (design-color.md 6 章。小〜中。段 3 のあと)

- [ ] 4.1 `internal/tui/response.go` の修正の差分、`thread.go`・`diff_code.go` の `originRows`・`headRows`
- [ ] 4.2 `send-all` の push の中身の画面 (その段が main に入ってから)
- [ ] 4.3 テスト: 行と印が減らないこと、色を除くと今の描画と同じこと

終わり: 同じコードが、差分のタブと対応の画面で同じ色に見える。
