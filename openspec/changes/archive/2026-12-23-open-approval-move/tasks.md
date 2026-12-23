# タスク

設計のレビューと利用者の確認 (`APPROVED`) のあとに始める。1 段で入れる。文書は日本語版と英語版を同じコミットで。

## 1. 移る決まりと `held_reason` (design.md 2〜6 章)

- [x] 1.1 `internal/tui/remote.go`: 覚えるだけのわけを決める関数、`approvalOnShow` (4 を外し、組の画面を足す)、4 を出しているときの `help` とプレビューの途中、`Remote.Deliver` の語。`remote_keys.go` の `remoteBand` (帯に名前)
- [x] 1.2 `internal/tui/start.go` の `startDue`: 待つ間にキーが押された外からの `--approval` は開かず印にする。`startOpen`: 4 から開いた `--approval` の戻り先を 4 にする
- [x] 1.3 `internal/tuiopen` (`tuiopen.go`・`server.go`・`client.go`・`tuiopen_other.go`): `why` の要求と答え、`bad request` のときの送り直し、語の検査
- [x] 1.4 `internal/readmodel/tuitarget.go`・`cmd/yugao/tui.go`・`tui_open.go`: `held_reason`。MCP には出さない。`text_help.go` の `tui open` の説明 (日英)
- [x] 1.5 テスト: design.md 6 章。今の「4 では覚えるだけ」のテストを書き替える
- [x] 1.6 文書: `docs/tui.md` (移らない条件・4 から移ること・戻り先)、`docs/cli.md` (`held_reason` の表と移り方、無いとき・知らない語の扱い、`opened` は移り始めたの意味)、`docs/mcp.md` (`held_reason` は出さない) と `docs/en/`
- [x] 1.7 仕上げ: archive と `npm run -s spec:validate`
