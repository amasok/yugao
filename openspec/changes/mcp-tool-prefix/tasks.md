# タスク

設計のレビューと、利用者の確認 (`APPROVED`) のあとに実装する。段ごとに 1 つのブランチ (`fix-189-a`・`fix-189-b`・`fix-189-c`) で、`go build ./... && go vet ./...` と、変えたパッケージの `go test -race` が通る単位にする。3 つの段で 1 つの PR。段 a・b は複数の層にまたがり、エージェントの入力を扱うので tester と reviewer の両方を呼ぶ (reviewer にセキュリティの観点: エージェントや GitHub から来た値を置き換えないこと、付けない名前で呼べないこと、形の検査を抜けられないこと)。段 c は文書だけ。

## a. 文の道具名を引数にする (出力は変わらない)

- [ ] a.1 `internal/mcpserver/names_golden_test.go`・`testdata/names_off.golden.json` (新): 今の `tools/list`・`prompts/list`・`instructions` (日本語・英語、`[mcp] repos` ありとなし)・`next_action` の表を書き出して比べる (design.md 4.3)。最初のコミットで今のまま作る
- [ ] a.2 `internal/i18n/tool.go` (新): `Tool`・`SetToolPrefix`・`ToolPrefix`・`SetToolPrefixForTests`。`internal/i18n/i18n.go`: `Each` (design.md 2.2)
- [ ] a.3 組の道具名を `%s` と `i18n.Tool` に: `internal/readmodel/text.go`・`readmodel.go`・`fastforward.go`、`internal/domain/review/text.go` と使う所、`internal/wire/text.go` と使う所、`internal/mcpserver/text.go`。`internal/mcpserver` の `errors.New` (`server.go` の `errTooManyWaits`・`errTooManyDiffs`・`tooLargeText`、`openpage.go` の `errNotWaiting`、`tools.go` の `fitWait`) を組に (design.md 2.2 の表)
- [ ] a.4 `internal/mcpserver/prefix.go` (新): `PromptNames`・`Names()`
- [ ] a.5 `internal/archtest/toolnames_test.go` (新): design.md 4.1 の 1〜4。`serialTests` の表
- [ ] a.6 確かめ: a.1 の golden が一致する

## b. フラグと登録

- [ ] b.1 `internal/mcpserver/prefix.go`: `ParseToolPrefix`・`rewriteNames`・`rewriteSchema`。`text.go` に `tBadToolPrefix` (design.md 1 章・2.1)
- [ ] b.2 `internal/mcpserver/server.go`: `Server.ToolPrefix`、`New` で `i18n.ToolPrefix()` と比べる、`addTool` で写しの名前・説明・schema の説明、`instructions()`。`prompt.go`: `addPrompts`・`askPromptTextIn` の固定の部分だけ (design.md 3 章)
- [ ] b.3 `cmd/yugao/mcp.go`: `--tool-prefix`、`openMCP` の前に `ParseToolPrefix`→`i18n.SetToolPrefix`→`srv.ToolPrefix`、起動のときの 1 行 (design.md 5 章)、`Long`
- [ ] b.4 テスト: design.md 4.2 (`internal/mcpserver/prefix_test.go`・`prefix_attack_test.go`)、`cmd/yugao/mcp_test.go` の形の違う値、a.1 の golden がまだ一致する

## c. 文書

- [ ] c.1 `docs/mcp.md` に「道具名の接頭辞」の節、`docs/agents.md` の「許可の設定」「sbx で使う」「CLAUDE.md に貼るブロック」の注記 (design.md 5・6 章)。`docs/en/mcp.md`・`docs/en/agents.md` も
- [ ] c.2 `CLAUDE.md` の `internal/mcpserver`・`internal/i18n` の行
