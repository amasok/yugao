# MCP の道具名に接頭辞を付ける任意のフラグ (`mcp-tool-prefix`)

振る舞いを足す変更。Issue #189 に応える (Issue の「決めたこと」はユーザーが承認済み)。asagao にも同じものを入れる (amasok/asagao#258)。

## なぜ

Docker Sandboxes (`sbx`) の MCP gateway は、道具名をサーバーごとに分けずに平らに並べる。yugao と asagao の MCP を同じ sandbox に入れると、`add_comment`・`get_approval`・`list_approvals` がぶつかって 502 で断られる。

```
tool "add_comment" from server "asagao" collides with an existing tool already registered for server "yugao"
```

## 何を変えるか

1. **フラグ**: `yugao mcp --tool-prefix <文字列>`。任意で、既定は空。設定ファイルには足さない。
2. **形**: `[a-z0-9_]` だけの 1〜16 文字。形が違えば、起動のときに断る (サーバーは始まらない)。空 (`--tool-prefix ""`) は付けないのと同じにする。
3. **付けたとき**: `tools/list` と `prompts/list` に出す名前を `<接頭辞><名前>` にする (例: `yugao_start_review`・`yugao_ask_review`)。付けない名前では呼べない (SDK の「知らない道具」のエラー)。
4. **案内の文**: 道具の説明・入力の説明・サーバーの instructions・prompt の説明と本文・道具のエラー・結果の `next_action` の中の道具名も、付けた名前にする。仕組みは 2 つ (design.md 2 章):
   - 経路 A: mcpserver が持つ日本語だけの固定の文は、登録のときに語の切れ目で置き換える。
   - 経路 B: i18n の組の中の道具名は、新しい型 `i18n.Tool` の引数 (`%s`) で書く。`yugao mcp` のプロセスだけが起動のときに 1 度、接頭辞を決める (`i18n.SetToolPrefix`。言語の `SetDefault` と同じ形)。
5. **漏れの確かめ**: 静的な検査 (archtest。i18n の組の日本語の側と、組でない日本語の文字列に、素の道具名が無いこと) と、動かす検査 (接頭辞つきのサーバーの出すすべての文に、素の道具名が無いこと)。道具の名前の表 (`mcpserver.ToolNamesFor(true)` と prompt の名前) から作るので、道具を足すと自動で検査に入る (design.md 4 章)。
6. **中の名前は今のまま**: 書き込みの回数・同時の数の種類 (`busy.enter("get_diff")` など)、結果の上限 (`outputLimit`)、`homeOnly` の判定、監査の書き手 (`agent:mcp:<クライアントの名前>`)、`ToolNames` の表。
7. **起動のときの 1 行**: 接頭辞を付けたときだけ、標準エラーに「道具名に接頭辞を付けています。許可やフックの道具名も合わせてください」と例を 1 行出す (design.md 5 章)。
8. **文書**: `docs/mcp.md`・`docs/agents.md` (許可の設定と sbx の節) とその英語版、`CLAUDE.md` の `internal/mcpserver` の行、`yugao mcp --help`。

## やらないこと

- 設定ファイル (`config.toml`) の項目。環境変数。
- 付けない名前を別名として残すこと (Issue の「付けない名前では呼べない」)。
- サーバー名 (`initialize` の `serverInfo.name` = `yugao`)・引数名・JSON のキー・結果の値を変えること。
- CLI と TUI の文を変えること (`yugao mcp` のプロセスの外では、道具名はいつも素の名前)。
- yugao にない `doctor` を足すこと (design.md 6 章)。
- 道具の説明を英語にすること (i18n の段は止めている)。
