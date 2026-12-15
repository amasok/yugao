# MCP の道具名に接頭辞を付ける任意のフラグ (`mcp-tool-prefix`)

振る舞いを足す変更。Issue #189 に応える (Issue の「決めたこと」はユーザーが承認済み)。asagao にも同じものを入れる (amasok/asagao#258。その設計 `openspec/changes/mcp-tool-prefix/` と、形・断る値・エラーの英語の文・置き換えの決まり・付け外しの場所をそろえる)。

## なぜ

Docker Sandboxes (`sbx`) の MCP gateway は、道具名をサーバーごとに分けずに平らに並べる。yugao と asagao の MCP を同じ sandbox に入れると、`add_comment`・`get_approval`・`list_approvals` がぶつかって 502 で断られる。

```
tool "add_comment" from server "asagao" collides with an existing tool already registered for server "yugao"
```

## 何を変えるか

1. **フラグ**: `yugao mcp --tool-prefix <P>`。任意で、既定は空。設定ファイル・環境変数には足さない。
2. **形と断る値**: `[a-z0-9_]` だけの 1〜16 文字。加えて、P を付けると別の道具の名前になる値 (今の一覧では `draft_`: `draft_` + `reply` = `draft_reply`) も断る。空 (`--tool-prefix ""`) は付けないのと同じ。断るのは store とリポジトリを開く前 (design.md 1 章)。
3. **付け外しは 1 か所**: 受け取りの一番外の middleware (`publicNames`) で、`tools/list`・`prompts/list` の名前に P を付け、`tools/call`・`prompts/get` の名前から P を外す。P で始まらない名前は SDK と同じ `unknown tool "<来た名前>"` (prompt は `unknown prompt`) で断る。中の処理 (書き手・書き込みの回数・同時の数・結果の上限・`homeOnly`・監査・承認) は今の名前のまま動く (design.md 2 章)。
4. **案内の文**: 道具と引数の説明 (入力と出力の schema)・instructions・prompt の説明と本文の固定の部分・道具のエラー・結果の案内の欄 (`next_action` など) の中の道具名を、見える名前に替える。`_` を含む名前は語としてちょうど当たる所、含まない名前 (今は `reply`) はバッククォートで囲んだ所だけ。そのため、道具の `reply` を名指しする今の決まった文をバッククォートで書き直す (design.md 3 章)。
5. **起動のときの 1 行**: P を付けたときだけ、標準エラーに「道具名が変わったので許可 (allow・deny・ask) とフックの matcher を書き直すこと」を 1 行出す。
6. **文書**: `docs/mcp.md`・`docs/agents.md` とその英語版、`CLAUDE.md` の `internal/mcpserver` の行、`yugao mcp --help`。

## やらないこと

- 付けない名前を別名として残すこと。
- サーバー名 (`serverInfo.name`)・道具の `title`・引数名・JSON のキー・結果の値 (コメントの本文など) を変えること。
- CLI・TUI・`yugao web` の文を変えること (別のプロセスで、P を知らない)。
- yugao にない `doctor`・手元への書き込みを確認なしで通すフックを足すこと (yugao にはどちらも無い。design.md 4 章)。
- 道具の説明を英語にすること (i18n の段は止めている)。
