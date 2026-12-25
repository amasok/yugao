# タスク

設計のレビューと利用者の確認 (`APPROVED`) のあとに始める。1 段 (1 PR)・小。文言は `internal/i18n` の組で、文書は日本語版と英語版を同じコミットで。マイグレーションは無い。`internal/app`・`internal/domain`・store は変えない。

## 1. 差分の行の `i` で質問だけのスレッドを作る (design.md 2〜7 章)

- [x] 1.1 `internal/tui/input.go`: 入力の種類 `inQuestion`。`openLineQuestion` (ほかの人の開いた PR だけ。head の確かめと `lineTarget` は `openLineComment` と同じ。同じ行・同じ側・同じ範囲の未解決の質問だけのスレッドがあれば、いちばん新しいものへの `Say` の入力欄を枠の下に開く)。`saysNow` に `inQuestion`。`save` の `inQuestion` で `Review.StartThread` (レーンは `inLine` の会話のときと同じ)。保存のあと、カーソルを、読み直したあとにできたスレッドの見出しに置く (`dview.want`)
- [x] 1.2 `internal/tui/diff.go`: `diffView.key` の、スレッドの外の `i` (今は `tThreadKeysOn` を出す所) で、ほかの人の PR なら `openLineQuestion`。案内 (`hintItems`) を design.md 2.1 の表のとおりに (ほかの人の PR では `c 送る下書き`・`i 質問だけ`、6 個に収める外し方、`V` で範囲を選んでいる間の枝、会話の欄の枝)。`internal/tui/agent.go` の `paneKey` の `i` は、ほかの人の PR の差分の行の上では `openLineQuestion` に渡す (行でない所は今の `sayOnLine` のまま)。欄の見出し `tConvPaneKeys` を、ほかの人の PR では `i 質問だけ` に
- [x] 1.3 文言: `internal/tui/text_read.go` (`c 送る下書き`・`i 質問だけ`・「差分の行の上で i を押してください」)、`text_frame.go` か `diff_tree.go` (入力欄の枠の頭。`tQuestionOnly` を使う)、`help_screens_text.go` の `tDiffHelp` (日本語と英語)
- [x] 1.4 テスト (`internal/tui`。`question_test.go` に足す): design.md 7 章。幅 80 の案内のテスト (今の表) に、ほかの人の PR の場面を足す
- [x] 1.5 文書: `docs/tui.md` (質問だけのスレッド・キーの表の差分・下のキーの案内・差分の横の会話) と `docs/en/tui.md`、`docs/mcp.md`・`docs/chrome.md` と英語版 (TUI でも作れること)、`go run -C scripts/helpkeys .` で `docs/guide/keys.md` と英語版
- [ ] 1.6 仕上げ: archive と `npm run -s spec:validate`

取り込んだあとに、リーダーがデザインカンプ (リポジトリの外) の差分の画面と入力欄を直す。レビューでは、design.md 2 章のモックと実際の画面を照合する。
