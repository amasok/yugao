# タスク

設計のレビューと利用者の確認 (`APPROVED`) の後に実装する。4 つの段に分け、1 段 1 PR にする (段ごとに担当を替える)。段 4 は #240 の質問者の返事 (outputSchema を読んでいるものがあるか) を待ち、段 1〜3 とは独立に進める。変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。文書は日本語版と `docs/en/` を同じコミットで。

## 1. 組と設定 (design.md 1〜7 章)

- [x] 1.1 `internal/mcpserver/groups.go` (新): `toolGroups` (design.md 1.1 の表)・`groupOrder`・`DefaultGroups`・`ToolSet`・`ParseToolSet` (組・道具の名前・`all`・`default`、接頭辞つきと `retiredTools` の名前を断る)・`AllTools`・`Has` (nil はすべて)・`Names`・`GroupOf`。断る文の組 (design.md 2.4) は `internal/mcpserver/text.go`
- [x] 1.2 `internal/mcpserver/listed.go` (新): `refuseNotListed` (道具のエラー、文は `tToolNotListed`、`ToolPrefix.Text` を通す)・`retiredTools` (`open_approval_page` は段 2 で足す)。`server.go`: `Server.Tools`、`New` で `s.notListed` を作って `srv.RemoveTools` (`list_repos` は外さない、design.md 1.2)、middleware の順 `safeErrors` → `refuseNotListed` → `publicNames`。`toolnames.go`: `publicNames` が `retiredTools` の名前も中の名前に戻して通す、`names()` は登録する名前のまま、重なりの確かめと `textNames` には `names()` + `retiredTools` の並び (`allNames()`、新) を使う
- [x] 1.3 `internal/mcpserver/server.go` の `tInstructions` を `tInstrCommon`・`tInstrCore`・`tInstrReview`・`tInstrApproval`・`tInstrWatch` に分け、`instructions()` で出している組だけをつなぐ (design.md 5.1。文はこの段では今の行を振り分けるだけで、短くするのは段 3)。いつも出す段落に「出ていない道具は `yugao mcp --tools`」の 1 行
- [x] 1.4 `internal/settings/settings.go`: `MCPConfig.Tools []string` (`toml:"tools"`)。`internal/config` は確かめない
- [x] 1.5 `cmd/yugao/mcp.go`: `--tools` (`StringArray`)、`mcpToolSet` (フラグ > 設定 > 既定)、`ParseToolPrefix` の後・`openMCP` の前で断る、`prepareMCP` で `srv.Tools`、既定と違うときの標準エラーの 1 行 (`openMCP` の後)、`config.toml` を読めないときの 1 行 (D12)。`cmd/yugao/text_help.go` の `hMCP` と `hMCPTools`
- [x] 1.6 `cmd/yugao/parity_test.go`: `mcpTools` に `Tools: mcpserver.AllTools()`、コメント (`all` で照らす)。`TestDefaultTools` (design.md 6 章)
- [x] 1.7 文書: `docs/mcp.md` (組の表・`--tools`・`[mcp] tools`・`default`/`all`・断り方・守りではないこと・既定が変わったこと)・`docs/agents.md` (道具が見えないときは利用者に頼む)・`docs/usecases.md` (`get_status`・`list_events` と hub の例に `--tools default,watch` が要ること)・`docs/cli.md` (MCP の `get_openspec`・`get_status` に触れる所に組を添える)・`README.ja.md` の機能の表 (MCP `get_status`) と、英語版 (`docs/en/`・`README.md`)。`CLAUDE.md` の `internal/mcpserver` の行 (道具の数と組)
- [x] 1.8 テスト: design.md 9 章の 1〜3・5〜8

## 2. `open_in_tui` の `web: true` (design-text.md 1 章)

- [x] 2.1 `internal/mcpserver/openintui.go`: `OpenInTUIInput.Web`、`openInTUI` の頭の組み合わせの確かめ (design-text.md 1.1)、`openInWeb` (新、1.2・1.3)。`pageGate`・`errNoOpenPage`・`tOpenPageSoon`・`tNotWaiting` を `openpage.go` から移す。sentinel `ErrWebNotRunning` と、`not_running`・`off` で枠を使わないこと (1.2)。`cmd/yugao/mcp.go` の `mcpOpenPage` は `mcpserver.ErrWebNotRunning` を返す
- [x] 2.2 `internal/mcpserver/openpage.go` を消す。`tools.go` の `addTools` の `s.addOpenPage`・`ToolNames` の `open_approval_page`、`text_tools.go` の `dOpenApprovalPage`、`text_schema.go` の `sChangePage` (ほかで使っていなければ) と `web` の説明 (新)、`groups.go` の表、`listed.go` の `retiredTools` に `open_approval_page` (design.md 3.2)
- [x] 2.3 `internal/readmodel/tuitarget.go`: `TUIOpened.Via` (`json:"via,omitempty"`、MCP の `web: true` だけ)
- [x] 2.4 `text_tools.go` の `dOpenInTUI` に 1 文 (design-text.md 1.5)、`server.go` の instructions の `open_approval_page` の行を消す
- [x] 2.4b `internal/app/text_group.go` の `tGroupNext` を `open_in_tui` の `web: true` に書き換える
- [x] 2.5 `cmd/yugao/parity_test.go`: `web open` の行の MCP を空に、`why` を足す。`internal/mcpserver/testdata/*.golden.json` を作り直す
- [x] 2.6 仕様のずれ: `openspec/specs/agent-interface` の「承認の画面を利用者のブラウザで開く道具」のシナリオのテスト (`open_approval_page` を呼ぶもの) を `open_in_tui` の `web: true` に書き換える
- [x] 2.7 文書: `docs/mcp.md` (`open_approval_page` の行を消し、`open_in_tui` に `web`)・`docs/agents.md`・`docs/web.md` (158 行)・`docs/en/`。`CLAUDE.md` の `internal/mcpserver` の行
- [x] 2.8 テスト: 開いた・web が動いていない (`not_running`、エラーでない)・`[web_approval]` 無し・範囲の外・承認を待っていない・1 分に 1 回・`lane` などとの組み合わせ・`#<番号>`・結果に URL とトークンが無い・`web_path` の無い件 (`no_web_path`)・web が動いていないときに枠を使わない・`open_approval_page` は案内で断る (design.md 9 章の 4)・mcpserver と app の文 (説明・instructions・`next_action`。`retiredTools` の案内と起動の誤りの文は除く) に `open_approval_page` が語として残らない

## 3. 説明と instructions を短くする (design-text.md 2 章)

- [x] 3.1 `internal/mcpserver/text_tools.go`: `dGetStatus`・`dListEvents` を書き直す (design-text.md 2.2 の下書き、日本語と英語)
- [x] 3.2 `internal/mcpserver/server.go`: 段 1 で分けた instructions の段落を短くする (design-text.md 2.3)
- [x] 3.3 `internal/mcpserver/budget_test.go` (新): design-text.md 2.1 の表の上限を、日本語と英語、`[mcp] repos` のありなしで確かめる。design.md 5.2 の名前の検査 (既定の組の文に `get_status`・`list_events`・`get_openspec` が語として無い)
- [x] 3.4 文書: `docs/mcp.md` の `get_status`・`list_events` の節に、説明から削った欄の意味を移す。`docs/en/mcp.md`

## 4. outputSchema (design-text.md 3 章。#240 の質問者の返事を受けて「やめる」に決めた)

返事を見てリーダーが「やめる」か「残す」を決める。残すなら 4.4 だけをして閉じる。段 4 が決まるまで、この変更は archive しない (4.2 で specs に足す先が要るため)。段 1〜3 を出したあとも返事が来ないときは、段 4 を別の変更に切り出してから archive する。

- [x] 4.1 (やめる) `internal/mcpserver/server.go` の `addTool`: `t.OutputSchema` を作らない。`toolnames.go` の出力の schema の置き換え (`schemaText` の出力の側) を消す
- [x] 4.2 (やめる) この変更の `specs/agent-interface/spec.md` に、「案内の文の道具名を見える名前に合わせる」の MODIFIED (「入力と出力の schema」→「入力の schema」) を足す
- [x] 4.3 (やめる) テスト: `tools/list` に `outputSchema` が無い・`structuredContent` が今と同じ
- [x] 4.4 文書: `docs/mcp.md` の大きさの節 (やめた / 残した理由)、`docs/en/mcp.md`
