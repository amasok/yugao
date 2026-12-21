# MCP の道具を組に分け、既定で出す数と説明を減らす (`mcp-tool-groups`)

振る舞いを変える変更。Issue #240 に応える。決めてほしいことの 1〜3 (既定で出す組・conversation を出す・フラグと設定の両方) はユーザーが #240 のコメントで決めた。4 (outputSchema) は質問者の返事待ちなので、独立した段 (tasks の 4) にして、design-text.md 3 章に「やめる場合」と「残す場合」の両方を書く。asagao にも同じ提案 (amasok/asagao#314) があり、フラグ名・設定のキー・組の書き方・断るときのエラーの形をそろえる (design-asagao.md)。

## なぜ

エージェントは、道具の一覧を読んで道具を選ぶだけでもトークンを使う。yugao の `yugao mcp` は 30 個 (`[mcp] repos` あり) の道具と、6,370 字の instructions、説明 21,585 字・入力の schema 28,888 字を出している (#240 の測り方: v0.13.0 の後の main、`--tool-prefix yugao_`、`[mcp] repos` 1 件)。asagao と同じ gateway に並べると 100 個を超え、instructions は後ろに付いた側が切られて届かないことがある。一方で、ひと月の会話記録でエージェントが呼んだのは 4 個、手順書で使う道具を足しても 15 個ほどだった。

## 何を変えるか

1. **道具を組に分ける** (design.md 1 章): core (13)・review (4)・approval (4)・request (3)・conversation (2)・watch (2)・openspec (1)。既定で出すのは core・review・approval・request・conversation の 26 個 (`[mcp] repos` が無ければ `list_repos` が無いので 25 個)。watch (`list_events`・`get_status`) と openspec (`get_openspec`) は設定で出す。
2. **出す組の設定** (design.md 2 章): フラグ `yugao mcp --tools <組か道具>,…` と `config.toml` の `[mcp] tools = ["<組か道具>", …]`。出すのは書いた組の道具と書いた道具の和 (`--tools default,get_status`)。フラグがあれば設定より勝つ (足し合わせない)。`all` はすべて、`default` は既定の組。知らない名前・接頭辞つきの名前・消した道具の名前・空の並びは、リポジトリと store を開く前にエラーで起動しない (文は asagao の言い回し)。
3. **出していない道具を断る** (design.md 3 章): 登録したうえで `tools/list` から外し、名前で呼ばれたら道具のエラー (`IsError: true`) で、その道具の組と「利用者に `--tools` へ足すよう頼む。自分で設定を変えない」を返す (asagao の `tool_not_listed` と同じ形)。`--tool-prefix` のときは見える名前で書く。
4. **instructions を出している組に合わせる** (design.md 5 章): instructions を「いつも出す段落」と組ごとの段落に分け、出している組の段落だけをつなぐ。
5. **`open_approval_page` を `open_in_tui` の `web: true` にまとめる** (design-text.md 1 章): `open_approval_page` は別名を残さずに消し、呼ばれたら代わりを案内して断る (asagao の `retiredTools` と同じ)。道具は全部で 29 個 (`[mcp] repos` があるとき) になる。
6. **説明と instructions を短くする** (design-text.md 2 章): `get_status` の説明を 1,200 字まで、`list_events` を 1,000 字まで、既定の組の instructions を 3,000 字まで (英語と日本語のどちらでも。テストで確かめる)。細かいことは `docs/mcp.md` に移す。
7. **outputSchema** (design-text.md 3 章、返事待ち): やめるなら asagao と同じく `tools/list` に出さず、結果 (structuredContent と文) は今のまま。
8. **文書**: `docs/mcp.md`・`docs/agents.md` とその英語版、`yugao mcp --help`、`CLAUDE.md` の `internal/mcpserver` の行。

## やらないこと

- 組の名前を、エージェントから変えられるようにすること (道具・環境変数の追加)。
- 出していない道具を、説明や結果の案内の欄 (`next_action` など) から消すこと。既定の組では起きないことだけをテストで確かめる (design.md 5.2)。
- CLI・TUI・`yugao web` の振る舞いを変えること (`yugao web open`・`yugao tui open` はそのまま)。
- 守りの境界にすること。組は道具の一覧を短くするためのもので、出していない道具も CLI からは使える (design.md 2.6)。
- `ask_review` (prompt) を組に入れること。prompt はいつも出す。

## 影響

- `internal/mcpserver` (組の表・`ParseToolSet`・`Server.Tools`・`refuseNotListed`・`retiredTools`・instructions・`open_in_tui`・説明の文)、`internal/settings` (`MCPConfig.Tools`)、`internal/readmodel` (`TUIOpened.Via`)、`cmd/yugao/mcp.go` (`--tools` と設定の読み)、`cmd/yugao/parity_test.go`。
- 既定の道具が減る (watch・openspec の 3 つ)。今これらを使っている利用者は `--tools default,watch,openspec` (道具だけなら `default,get_status` など) か `[mcp] tools = ["all"]` が要る。呼べば断りの文がそれを案内する。リリースノートに書く。
- `open_approval_page` を呼んでいる手順書は `open_in_tui` の `web: true` に書き換える。
