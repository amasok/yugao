## ADDED Requirements

### Requirement: MCP の道具名の接頭辞
`yugao mcp --tool-prefix <接頭辞>` (任意、既定は空) を付けたときは、`tools/list` と `prompts/list` に出すすべての道具と prompt の名前を `<接頭辞><名前>` にし、その名前でだけ呼べる (MUST)。付けない名前の `tools/call`・`prompts/get` は断り、何も読み書きしない。付けないとき (空を渡したときを含む) は、名前・説明・引数・動きが今と同じ。書き込みの回数・同時の数・結果の上限・書き手は、接頭辞によらず同じに数え、決める。
根拠: 実装で書く (mcp-tool-prefix の design.md 1・3 章、Issue #189)

#### Scenario: 付けた名前で呼べる
- **WHEN** `--tool-prefix yugao_` で起動したサーバーの `tools/list` と `prompts/list` を呼ぶ
- **THEN** すべての名前が `yugao_` で始まり (`yugao_start_review`・`yugao_ask_review` など)、その名前の `tools/call` は動く

#### Scenario: 付けない名前では呼べない
- **WHEN** `--tool-prefix yugao_` のサーバーに、`start_review` の `tools/call` と `ask_review` の `prompts/get` を送る
- **THEN** どちらも断られ、store に何も書かれない

#### Scenario: 付けないときは今と同じ
- **WHEN** `--tool-prefix` を付けずに起動したサーバーの `tools/list`・`prompts/list`・`instructions` を読む
- **THEN** 変更の前の出力とちょうど同じ

### Requirement: 接頭辞の形
`--tool-prefix` は `[a-z0-9_]` だけの 1〜16 文字か空だけを受け付け、ほかは起動のときに断ってサーバーを始めない (MUST)。断るときは、リポジトリも store も開かない。
根拠: 実装で書く (mcp-tool-prefix の design.md 1 章)

#### Scenario: 形の違う接頭辞
- **WHEN** `--tool-prefix` に空白を含む値・大文字を含む値・17 文字の値・`-` を含む値を渡して `yugao mcp` を起動する
- **THEN** どれもエラーで終わり、`.git/yugao` が作られない

### Requirement: 案内の文の道具名も付けた名前にする
接頭辞を付けたサーバーは、道具の説明・入力の説明・`instructions`・prompt の説明と本文・道具のエラー・結果の `next_action` の中で名指しする道具と prompt の名前を、付けた名前で書く (MUST)。エージェントや GitHub から来た値 (prompt の質問・コメント・パスなど) は置き換えない。
根拠: 実装で書く (mcp-tool-prefix の design.md 2・4 章)

#### Scenario: 文に素の名前が残らない
- **WHEN** `--tool-prefix zz_` のサーバーの `instructions`・`tools/list`・`prompts/list`・`prompts/get` の本文、すべての `next_action`、名前を含むエラーを集める
- **THEN** どこにも素の道具名・prompt の名前が語として現れず、名指しされた `zz_` の名前はすべて `tools/list` か `prompts/list` にある

#### Scenario: エージェントの質問は変えない
- **WHEN** `--tool-prefix zz_` のサーバーで、質問に `get_diff を読んで` と書いた `zz_ask_review` を呼ぶ
- **THEN** 本文の質問の部分は `get_diff を読んで` のままで、答え方の部分は `zz_get_diff` と書く
