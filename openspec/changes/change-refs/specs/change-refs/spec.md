## ADDED Requirements

### Requirement: 変更に参照を付ける
yugao は、変更に `prj` と `asagao` の 2 つのキーの値を、各 1 つまで持たせる (MUST)。`prj` は英小文字・数字・`.`・`_`・`-` の 1〜64 字で、先頭は英小文字か数字。`asagao` は数字 1〜20 桁 (Asana のタスクの gid) か、`desk:` と英小文字・数字の 1〜32 字 (asagao のローカルのタスク)。形に合わない値は、空白を削る・小文字にする・切るなどをせずに断り、その呼び出しでは何も書かない。asagao・Asana にあるかは確かめない。PR の本文などほかの人が書ける文からは読まない。変更の状態・役・PR の有無を問わず付けられ、付けても変更の `updated_at` と出来事は変わらない。
根拠: Issue #216 (change-refs の design.md 1・2 章)

#### Scenario: PR の無い変更に付ける
- **WHEN** PR に結ばれていない開いた変更に、エージェントが `set_change_refs` で `prj: "prj-security"`・`asagao: "desk:3f9a0c1d2e4b5a69"` を付ける
- **THEN** `get_review` の `change` に `prj: "prj-security"`・`asagao: "desk:3f9a0c1d2e4b5a69"`・`prj_by: "agent"` が出る

#### Scenario: 形の違う値
- **WHEN** エージェントが `prj: "Prj Security"` と `asagao: "1209876543210987"` を一緒に渡す
- **THEN** `prj` の形の誤りで断られ、`asagao` も書かれず、エラーの文に渡した値が無い

#### Scenario: URL を渡す
- **WHEN** エージェントが `asagao: "https://app.asana.com/0/1/2"` か `asagao: "desk:3F9A0C1D2E4B5A69"` か `asagao: "desk:"` か `desk:` の後ろが 33 字の値を渡す
- **THEN** どれも断られ、何も書かれない

#### Scenario: 外す
- **WHEN** エージェントが付けた `prj` を、エージェントが `prj: ""` で外す
- **THEN** `prj` と `prj_by` が出なくなり、`asagao` は変わらない

### Requirement: 人が付けた参照をエージェントは変えられない
yugao は、人 (`user:tui`) が付けたキーの値を、エージェント (`agent:cli`・`agent:mcp:*`) が MCP・CLI から別の値にする・外すことを断り、人が空にしたキーにエージェントが値を付けることも断り、その呼び出しでは何も書かない (MUST)。人が外したキーは「人が空にした」状態 (値なし・`prj_by` は `user`) として残る。守るのはキーごとで、人が触っていないキーはエージェントが付けられる。人が付けた・空にしたキーを付け直せるのは人だけ。エージェントが人の値と同じ値を渡したときは、何も変えずに成功とする。人とエージェントが同時に書いても、人の値をエージェントの値で上書きしない (読んだ値との比較で書く)。store のファイルを直接書き換えることは、この守りの外とする。
根拠: Issue #216 (change-refs の design.md 2.2・2.4)

#### Scenario: 人の値を変えようとする
- **WHEN** 人が TUI で `prj` を `prj-security` にしたあと、エージェントが `prj: "prj-web"` を渡す
- **THEN** 「人が付けた prj は変えられません」の意味のエラーで断られ、`prj` は `prj-security`・`prj_by` は `user` のまま

#### Scenario: 人が外したキー
- **WHEN** 人が TUI で `asagao` を空にして保存したあと、エージェントが `asagao: "1209876543210987"` を渡す
- **THEN** 人が空にしたことを言うエラーで断られ、`get_review` には `asagao` が無く `asagao_by: "user"` が出る

#### Scenario: 人が空にしたキーを人が付け直す
- **WHEN** 人が空にした `asagao` に、人が TUI で `desk:3f9a0c1d2e4b5a69` を付ける
- **THEN** `asagao` が付き、`asagao_by` は `user`

#### Scenario: 読んだあとに人が書く
- **WHEN** エージェントの呼び出しが参照を読んだあと、書く前に、人が同じキーを付ける
- **THEN** エージェントの書き込みは 0 行で断られ、人の値と `user` の印が残る

#### Scenario: 人が触っていないキー
- **WHEN** 人が `prj` だけを付けた変更に、エージェントが `asagao: "1209876543210987"` を渡す
- **THEN** `asagao` が付き、`asagao_by` は `agent`、`prj` は変わらない

#### Scenario: 同じ値を付け直す
- **WHEN** 人が `prj` を `prj-security` にした変更に、エージェントが `prj: "prj-security"` を渡す
- **THEN** 成功し、`prj_by` は `user` のまま

### Requirement: 参照を付ける 3 つの口
yugao は、参照を MCP の道具 `set_change_refs` (`change`・`prj`・`asagao`)、CLI の `yugao review refs [<change>] [--prj <値>] [--asagao <値>] [--json]`、TUI の変更の概要の `R` で付けられるようにする (MUST)。MCP と CLI では、欄や旗が無いキーは触らず、空の値はそのキーを外す。どちらのキーも渡さない呼び出しは引数のエラーにする。CLI の `--json` は MCP の結果と同じ `{"change": …}` を出す。MCP の道具は書き込みの回数に数え、GitHub には何も送らない。TUI の入力欄は Ctrl+s を使わず (開くのは `R`、保存は `Enter`、やめるのは `Esc`)、貼り付けも受け、人が変えた欄だけを書く。MCP と CLI の結果は git を読まずに作る。
根拠: Issue #216 (change-refs の design.md 6・7 章)

#### Scenario: CLI と MCP で同じ形
- **WHEN** 同じ変更に `yugao review refs --prj prj-security --json` と `set_change_refs` を呼ぶ
- **THEN** 2 つの出力の `change` の JSON のキーと値の集合が同じ

#### Scenario: TUI で付ける
- **WHEN** 人が概要で `R` を押し、`prj` の欄に `prj-security` と打って `Enter` を押す
- **THEN** `prj` が `prj-security`・`prj_by` が `user` になり、`asagao` は触られず (書き手も変わらず)、概要の行に `prj prj-security (あなた)` が出る

#### Scenario: TUI で形の違う値
- **WHEN** 人が `prj` の欄に 65 字を打って `Enter` を押す
- **THEN** 入力欄が閉じずに形の誤りが出て、何も書かれない

#### Scenario: Ctrl+s を使わない
- **WHEN** 参照の入力欄を開いている間に Ctrl+s を押す
- **THEN** 何も保存されず、入力欄の値も変わらない

### Requirement: 参照を状態・変更・頼みごとの出力に出す
yugao は、変更の参照を、`get_review`・`review show --json` など変更の要約 (`prj`・`asagao` と、値のあるキー・人が空にしたキーの `prj_by`・`asagao_by`)、`get_status`・`status --json` の変更の行 (`prj`・`asagao`)、頼みごとの行 (`wait_for_request`・`take_request`・`yugao agent list|wait|take`。その変更の今の `prj`・`asagao`) に出し、値が無いキーの欄は出さない (MUST)。`status --json` の `schema_version` は 1 のままにする。store から読んだ値は形を確かめ直し、合わないもの (長すぎて切れば合うものを含む) は無いものとして出す。
根拠: Issue #216 (change-refs の design.md 4・5 章)

#### Scenario: 状態に出す
- **WHEN** `prj` を付けた変更と付けていない変更がある store で `yugao status --json` を動かす
- **THEN** 付けた変更の行にだけ `prj` があり、もう一方の行には `prj` も `asagao` も無く、`schema_version` は 1

#### Scenario: 頼みごとに出す
- **WHEN** `asagao` を付けた変更に人が `@v` を頼み、エージェントが `wait_for_request` を呼ぶ
- **THEN** その頼みごとの行に、変更の `asagao` が出る

#### Scenario: 書き換えられた store
- **WHEN** store の `changes.prj` を CHECK を外した写しで `PRJ\x1b[2J` に書き換えてから `yugao status --json` を動かす
- **THEN** その行に `prj` が無く、エスケープも出ない
