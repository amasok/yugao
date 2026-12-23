# タスク

設計のレビューと利用者の確認 (`APPROVED`) のあとに始める。1 つの段で、実装担当 1 人で済む大きさ。文言は `internal/i18n` の組で。

- [x] 1.1 `internal/approvalkey/tuilayout.go`: `tui-layout.json` の読み書き (design.md 3 章)。`internal/wire`: 組み立て
- [x] 1.2 `internal/tui/ports.go` の `Layout`、`cmd/yugao/tui.go` で 1 つ作って全部の画面に渡し、終わりに書く
- [x] 1.3 `internal/tui/overview.go`: `overviewLines` の割合と片方だけの表示、`overviewView.key` の 4 つのキー、書き込みの `tea.Cmd`。`tui.go` の `enter` で `z` の状態を戻す
- [x] 1.4 `internal/tui/help_screens_text.go` の `tOverviewHelp`
- [x] 1.5 テスト: 4 章
- [x] 1.6 文書: `docs/tui.md` (概要のタブ・キーの表)・`docs/troubleshooting.md` (ファイルの表) と英語版
- [x] 1.7 仕上げ: archive と `npm run -s spec:validate`

取り込んだあとに、リーダーがデザインカンプ (リポジトリの外) を直す。
