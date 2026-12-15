# タスク

設計のレビューと、利用者の確認 (`APPROVED`) の後に実装する。段ごとに 1 つのブランチ (`fix-189-a`・`fix-189-b`・`fix-189-c`) で、担当を替える。どの段も `--tool-prefix` を付けなければ今のテストがそのまま通り (段 b の `reply` のバッククォートの差を除く)、`go build ./... && go vet ./...` と、変えたパッケージの `go test -race` が通る単位にする。新しい文言は `internal/i18n` の組で書く。3 つの段で 1 つの PR。段 a・b はエージェントの入力を扱うので tester と reviewer の両方を呼ぶ (reviewer にセキュリティの観点: 付けない名前で呼べないこと、中の名前で数え・決めること、形と衝突の検査を抜けられないこと、エージェントや GitHub から来た値を置き換えないこと、`unknown tool` の来た名前が termsafe を通ること)。段 c は文書だけ。

## a. フラグと名前の付け外し

- [x] a.1 `internal/mcpserver/testdata/names_off.golden.json` と `internal/mcpserver/names_golden_test.go` (新): 今の `tools/list`・`prompts/list`・instructions を ja・en × `[mcp] repos` ありとなしで書き出して比べる。最初のコミットで今の出力のまま作る (design.md 3.4-7)
- [x] a.2 `internal/mcpserver/toolnames.go` (新): `ToolPrefix`・`ParseToolPrefix` (形と「別の道具になる値」)・`Public`・`Internal`・`PromptNames`・`names()`。組 `tBadToolPrefix`・`tToolPrefixCollides`・`tToolPrefixNotice` を `internal/mcpserver/text.go` に (design.md 1 章)
- [x] a.3 `internal/mcpserver/server.go`: `Server.ToolPrefix`、`addTool`・`addPrompts` で登録した名前と見える形 (`s.publicTools`・`s.publicPrompts`。登録したものは書き換えない) を覚える、`New` で P があるときだけ `safeErrors` の後に `srv.AddReceivingMiddleware(s.publicNames)`。`toolnames.go` の `publicNames`: `tools/list`・`prompts/list` を見える形に差し替え、`tools/call`・`prompts/get` の名前を戻す・戻らない・登録に無ければ来た名前で `unknown tool`/`unknown prompt` (`safeError` を通す) (design.md 2 章)
- [x] a.4 `cmd/yugao/mcp.go` の `mcpCommand`: `--tool-prefix`、`openMCP` の前に `ParseToolPrefix`、`srv.ToolPrefix`、付けたときの標準エラーの 1 行
- [x] a.5 テスト (`internal/mcpserver/toolnames_test.go`・`cmd/yugao/mcp_test.go`): design.md 3.4 の 1・7 と「あわせて」の全部

## b. 案内の文の置き換え

- [x] b.1 `internal/mcpserver/toolnames.go`: `ToolPrefix.Text` (design.md 3.1)
- [x] b.2 道具の `reply` を名指しする決まった文をバッククォートに: `internal/mcpserver/server.go` の `instructions` (3 か所)・`tools.go` の `draft_reply` の説明・`internal/readmodel/text.go` の `tNextPublishedAgent`・`tNextAgent`・`internal/domain/review/text.go` の `tUserReply`。`names_off.golden.json` はこの差だけ直す。文書に写しがあれば合わせる
- [x] b.3 見える形の `Description`・`InputSchema`・`OutputSchema` の `description`・prompt の説明に `Text` (登録のとき)。`publicNames`: `tools/call` の `IsError` の `TextContent`、JSON-RPC の誤りの `Message`、prompt の誤り (`wrappedSafe` と同じ形の包み)、成功の結果の案内の欄 (design.md 3.3: `guideFields`・`keepFields`、`Out` の型から作る JSON の道筋、元のバイトを写す書き直しと最後の `termsafe.JSON`)
- [x] b.4 `server.go` の `New`: instructions を `Text` に通す。`prompt.go` の `askPromptTextIn`: 固定の部分だけを通してから値を差し込む。`addTool`: `Out` の型を `s.outTypes` に覚え、案内の欄の道筋を作る
- [x] b.5 `internal/i18n/i18n.go`: `Each(func(ja string, en ...string))` (テストからだけ使う)
- [x] b.6 テスト (`internal/mcpserver/toolnames_text_test.go`): design.md 3.4 の 2〜6 (5b を含む)。`Text` の単体 (日本語の隣・`yugao thread draft-reply`・パスの中・`%q` の中・「」の中・裸の `reply` は替えずバッククォートの中は替える・`reply` と `draft_reply`・P = `get_` で二重に付かない)

## c. 文書

- [x] c.1 `docs/mcp.md`・`docs/agents.md` (design.md 5 章) と `docs/en/mcp.md`・`docs/en/agents.md`。sbx の例は `sbx help mcp add` で複数の引数 (`mcp --tool-prefix yugao_`) の渡し方を確かめてから書く
- [x] c.2 `CLAUDE.md` の `internal/mcpserver` の行、`cmd/yugao/mcp.go` の `Long`・`Example`
- [x] c.3 archive (yugao-coder の手順 6)
