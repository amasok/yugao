## ADDED Requirements

### Requirement: MCP の道具名に接頭辞を付ける
`yugao mcp --tool-prefix <P>` を付けたときだけ、`tools/list` と `prompts/list` に出す名前を `<P><中の名前>` にし、その名前でだけ呼べる (MUST)。付け外しは受け取りの一番外の middleware の 1 か所でする。付けない名前の呼び出しは `unknown tool` (prompt は `unknown prompt`) で、来た名前を添えて断り、何も読み書きしない。付けない (または空の) ときは、名前・引数・動きが今と同じ。書き手・書き込みの回数・同時の数・結果の上限・監査と承認の記録・サーバーの中の道具の表は中の名前のまま。設定ファイルでは指定できない。
根拠: Issue #189 (mcp-tool-prefix の design.md 1・2 章)

#### Scenario: 付けない
- **WHEN** `--tool-prefix` なしで起動して `tools/list` と `prompts/list` を呼ぶ
- **THEN** 名前と引数が今と同じ

#### Scenario: 付けて呼ぶ
- **WHEN** `--tool-prefix yugao_` で起動し、`tools/list` を読んでから `yugao_start_review` を呼ぶ
- **THEN** すべての道具と prompt の名前が `yugao_` で始まり、`start_review` として動き、書き手は `agent:mcp:<クライアントの名前>`

#### Scenario: 付けない名前で呼ぶ
- **WHEN** `--tool-prefix yugao_` で起動し、`start_review` の `tools/call` と `ask_review` の `prompts/get` を送る
- **THEN** `unknown tool "start_review"`・`unknown prompt "ask_review"` で断り、store に何も書かない

#### Scenario: 中の名前で数える
- **WHEN** `--tool-prefix yugao_` で、`yugao_wait_for_review` を同時に 5 つ呼ぶ
- **THEN** 接頭辞なしのときと同じく 5 つ目が断られる

### Requirement: 接頭辞の形を起動のときに確かめる
`--tool-prefix` の値は空か、`[a-z0-9_]` だけの 1〜16 文字で、付けた名前がほかの道具・prompt の中の名前にならないもの (MUST。今の一覧では `draft_` が `draft_reply` になるので断る)。違えば、リポジトリと store を開く前に、値を添えたエラーで起動しない。
根拠: Issue #189 (mcp-tool-prefix の design.md 1 章)

#### Scenario: 大文字と記号
- **WHEN** `yugao mcp --tool-prefix 'Yugao-'` を実行する
- **THEN** 使える文字と長さを書いたエラーで終わり、`.git/yugao` が作られない

#### Scenario: 長すぎる・空白
- **WHEN** 17 文字の値、または空白を含む値を渡す
- **THEN** 起動しない

#### Scenario: 別の道具の名前になる
- **WHEN** `yugao mcp --tool-prefix draft_` を実行する
- **THEN** `draft_reply` を挙げたエラーで起動しない

### Requirement: 案内の文の道具名を見える名前に合わせる
`--tool-prefix` を付けたとき、道具と引数の説明 (入力と出力の schema)・instructions・prompt の説明と本文の固定の部分・道具のエラー・返り値の案内の欄 (`next_action` など) の中で、道具・prompt の中の名前を見える名前に替える (MUST)。`_` を含む名前は語として、含まない名前 (`reply`) はバッククォートで囲んだ所だけを替える。`yugao <コマンド>`、引用符の中の値、パス、「」の中は替えない。テストで、すべての言語と `[mcp] repos` のありなしの見える文に接頭辞の付かない中の名前が残らないこと、名前の一覧が登録した道具・prompt と同じことを確かめる。
根拠: Issue #189 (mcp-tool-prefix の design.md 3 章)

#### Scenario: 説明とエラーの中の別の道具
- **WHEN** `--tool-prefix zz_` で、`tools/list` を読み、`[mcp] repos` で許していない `repo` を渡して道具を呼ぶ
- **THEN** 説明とエラーは `zz_list_repos` を案内し、素の `list_repos` は語として現れない

#### Scenario: next_action
- **WHEN** `--tool-prefix zz_` で、ユーザーのレビュー中の変更に `get_review` を呼ぶ
- **THEN** `next_action` は `zz_wait_for_review` で待つよう案内する

#### Scenario: 道具を足して一覧を忘れる
- **WHEN** 新しい道具を登録し、名前の一覧に足さない
- **THEN** テストが失敗する

### Requirement: 利用者の値と結果の守りを変えない
接頭辞を付けたときも、エージェントや GitHub から来た値だけを持つ欄と引数 (prompt の質問・`repo`・コメントの本文・コミットメッセージ・`propose_review` の理由) は替えず、結果の書き直しで termsafe のエスケープ・数・ほかの値を変えない (MUST)。例外として、サーバーの決まった文 (エラー・案内の欄) に埋め込まれた外の値が、`_` を含む道具名とちょうど同じ語を引用符やパスの外に裸で含むときは、その語も替わる。`request_review` の結果の `warnings` (`RequestResult.Warnings`) と、`get_approval` の確認の画面の `warnings` (`ApprovalScreen.Warnings`) は、yugao の案内の欄として通すが、外から来た語 (ブランチ名・GitHub の文など) が混じりうるので、この例外に当たる。
根拠: Issue #189 (mcp-tool-prefix の design.md 3.3 章)

#### Scenario: エージェントの質問は変えない
- **WHEN** `--tool-prefix zz_` で、質問に `get_diff を読んで` と書いた `zz_ask_review` を呼ぶ
- **THEN** 本文の質問の部分は `get_diff を読んで` のままで、答え方の部分は `zz_get_diff` と書く

#### Scenario: 案内の欄に混じった外の語
- **WHEN** `--tool-prefix zz_` で、確認の画面の `warnings` の 1 つに、外から来た語として裸の `get_diff` が埋め込まれている
- **THEN** `get_approval` の結果のその語は `zz_get_diff` になる (例外として受け入れる)。引用符やパスの区切りのすぐ隣の `get_diff` (`"get_diff"`・`a/get_diff`) は替わらない

#### Scenario: エージェントの理由は変えない
- **WHEN** `--tool-prefix zz_` で、理由に `get_diff を見た` と書いて `zz_propose_review` を呼ぶ
- **THEN** 結果の理由は `get_diff を見た` のまま
