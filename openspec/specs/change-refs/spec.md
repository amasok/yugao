# change-refs Specification

## Purpose

A change can carry references outside yugao as free key=value pairs (#216). The user and agents set and clear them from the TUI, the CLI and MCP; a key the user cleared is not set again by an agent.

## Requirements

### Requirement: 変更に参照を付ける
yugao は、変更にキーと値の組を 8 つまで持たせる (MUST)。キーごとに値は 1 つ。キーは英小文字で始まり、英小文字・数字・`_`・`-` の 1〜32 字。値は空白を含まない ASCII の印字できる字 (`!`〜`~`) の 1〜200 字で、URL も入る。キーごとの特別な形は持たない。形に合わない値は、空白を削る・小文字にする・切るなどをせずに断り、その呼び出しでは何も書かない。値の指す先があるかは確かめない。PR の本文などほかの人が書ける文からは読まない。変更の状態・役・PR の有無を問わず付けられ、付けても変更の `updated_at` と出来事は変わらない。
根拠: Issue #216 (change-refs の design.md 1・2 章)

#### Scenario: PR の無い変更に付ける
- **WHEN** PR に結ばれていない開いた変更に、エージェントが `set_change_refs` で `refs: {"prj": "prj-security", "asana": "https://app.asana.com/0/1/2"}` を付ける
- **THEN** `get_review` の `change` に `refs: {"asana": "https://app.asana.com/0/1/2", "prj": "prj-security"}` と `refs_by: {"asana": "agent", "prj": "agent"}` が出る

#### Scenario: 形の違う値
- **WHEN** エージェントが `refs: {"prj": "prj security", "asana": "1209876543210987"}` を渡す
- **THEN** `prj` の値の形の誤りで断られ、`asana` も書かれず、エラーの文に渡した値が無い

#### Scenario: 形の違うキーと値
- **WHEN** エージェントが、キー `Prj`・`9prj`・`prj.web`・33 字のキーのどれか、または値に改行・タブ・U+202E・全角の字・201 字のどれかを含むものを渡す
- **THEN** どれも断られ、何も書かれず、キーの形の誤りではエラーの文にキーも値も無い

#### Scenario: 9 つ目のキー
- **WHEN** 値のある行と人が空にした行を合わせて 8 つある変更に、エージェントが新しいキーを付ける
- **THEN** 8 つまでであることを言うエラーで断られ、何も書かれない

#### Scenario: 外す
- **WHEN** エージェントが付けた `prj` を、エージェントが `refs: {"prj": ""}` で外す
- **THEN** `refs` と `refs_by` に `prj` が無くなり、ほかのキーは変わらない

### Requirement: 人が付けた参照をエージェントは変えられない
yugao は、人 (`user:tui`) が付けたキーの値を、エージェント (`agent:cli`・`agent:mcp:*`) が MCP・CLI から別の値にする・外すことを断り、人が空にしたキーにエージェントが値を付けることも断り、その呼び出しでは何も書かない (MUST)。人が外したキーは「人が空にした」状態 (値なし・書き手は `user`) として残る。守るのはキーごとで、人が触っていないキーはエージェントが付けられる。人が付けた・空にしたキーを付け直す・消して守りを解くのは人 (TUI) だけ。エージェントが人の値と同じ値を渡したときは、何も変えずに成功とする。人とエージェントが同時に書いても、人の値をエージェントの値で上書きしない (読んだ値との比較で書く)。store のファイルを直接書き換えることは、この守りの外とする。
根拠: Issue #216 (change-refs の design.md 2.2・2.4)

#### Scenario: 人の値を変えようとする
- **WHEN** 人が TUI で `prj` を `prj-security` にしたあと、エージェントが `refs: {"prj": "prj-web"}` を渡す
- **THEN** 「人が付けた prj は変えられません」の意味のエラーで断られ、`prj` は `prj-security`・書き手は `user` のまま

#### Scenario: 人が外したキー
- **WHEN** 人が TUI で `asana` を空にして保存したあと、エージェントが `refs: {"asana": "1209876543210987"}` を渡す
- **THEN** 人が空にしたことを言うエラーで断られ、`get_review` の `refs` には `asana` が無く、`refs_by` に `asana: "user"` が出る

#### Scenario: 人が空にしたキーを人が消す
- **WHEN** 人が空にした `asana` の行を、人が TUI で消してから、エージェントが `refs: {"asana": "1209876543210987"}` を渡す
- **THEN** `asana` が付き、書き手は `agent`

#### Scenario: 読んだあとに人が書く
- **WHEN** エージェントの呼び出しが参照を読んだあと、書く前に、人が同じキーを付ける
- **THEN** エージェントの書き込みは 0 行で断られ、人の値と `user` の印が残る

#### Scenario: 人が触っていないキー
- **WHEN** 人が `prj` だけを付けた変更に、エージェントが `refs: {"asana": "1209876543210987"}` を渡す
- **THEN** `asana` が付き、書き手は `agent`、`prj` は変わらない

#### Scenario: 同じ値を付け直す
- **WHEN** 人が `prj` を `prj-security` にした変更に、エージェントが `refs: {"prj": "prj-security"}` を渡す
- **THEN** 成功し、`prj` の書き手は `user` のまま

### Requirement: 参照を付ける 3 つの口
yugao は、参照を MCP の道具 `set_change_refs` (`change`・`refs: {キー: 値}`)、CLI の `yugao review refs [<change>] [--set <キー>=<値>]... [--unset <キー>]... [--json]`、TUI の変更の概要の `R` で付けられるようにする (MUST)。MCP では `refs` に無いキーは触らず、値 `""` は外す。CLI の `--set` は最初の `=` で分け、`--unset` は外す。キーが無い・同じキーが 2 回・16 を超える呼び出しは引数のエラー。CLI の `--json` は MCP と同じ `{"change": …}` を出す。MCP の道具は書き込みの回数に数え、GitHub には何も送らない。結果は git を読まずに作る。TUI の画面は Ctrl+s を使わず (`R`・`Enter`・`Esc`)、人が変えた行だけを書く。
根拠: Issue #216 (change-refs の design.md 6・7 章)

#### Scenario: CLI と MCP で同じ形
- **WHEN** 同じ変更に `yugao review refs --set prj=prj-security --json` と `set_change_refs` (`refs: {"prj": "prj-security"}`) を呼ぶ
- **THEN** 2 つの出力の `change` の JSON のキーと値の集合が同じ

#### Scenario: 引数のエラー
- **WHEN** `yugao review refs` を `--set`・`--unset` なしで、または `--set prj=a --unset prj` で呼ぶ
- **THEN** 終了コード 2 の引数のエラーで、何も書かれない

#### Scenario: 値に = と , を含む URL
- **WHEN** `yugao review refs --set 'asana=https://example.com/a?b=1,2'` を呼ぶ
- **THEN** `asana` の値が `https://example.com/a?b=1,2` になる

#### Scenario: TUI で付ける
- **WHEN** 人が概要で `R` を押し、新しい行にキー `prj` と値 `prj-security` を打って `Enter` を押す
- **THEN** `prj` が `prj-security`・書き手が `user` になり、ほかのキーは触られず (書き手も変わらず)、概要の行に `prj=prj-security (あなた)` が出る

#### Scenario: TUI で形の違う値
- **WHEN** 人が値の欄に 201 字を貼り付けて `Enter` を押す
- **THEN** 画面が閉じずに形の誤りが出て、何も書かれない

#### Scenario: Ctrl+s を使わない
- **WHEN** 参照の画面を開いている間に Ctrl+s を押す
- **THEN** 何も保存されず、欄の値も変わらない

### Requirement: 参照を状態・変更・頼みごとの出力に出す
yugao は、変更の参照を、`get_review`・`review show --json` など変更の要約 (値のある行の `refs: {キー: 値}` と、値のある行・人が空にした行の書き手 `refs_by: {キー: "user" | "agent"}`)、`get_status`・`status --json` の変更の行 (`refs`)、頼みごとの行 (`wait_for_request`・`take_request`・`yugao agent list|wait|take`。その変更の今の `refs`) に出し、値のある行が無ければ欄を出さない (MUST)。`status --json` の `schema_version` は 1 のままにする。store から読んだ行は形を確かめ直し、合わないもの (長すぎて切れば合うものを含む) は無いものとして出し、1 つの変更で 8 行を超えて出さない。
根拠: Issue #216 (change-refs の design.md 3・4・5 章)

#### Scenario: 状態に出す
- **WHEN** 参照を付けた変更と付けていない変更がある store で `yugao status --json` を動かす
- **THEN** 付けた変更の行にだけ `refs` があり、もう一方の行には `refs` が無く、`schema_version` は 1

#### Scenario: 頼みごとに出す
- **WHEN** `asana` を付けた変更に人が `@v` を頼み、エージェントが `wait_for_request` を呼ぶ
- **THEN** その頼みごとの行の `refs` に、変更の `asana` が出る

#### Scenario: 書き換えられた store
- **WHEN** store の `change_refs` を CHECK を外した写しで、値 `PRJ\x1b[2J` の行と、1 つの変更に 20 行を書いてから `yugao status --json` を動かす
- **THEN** 前の行は出ず、エスケープも出ず、20 行の変更には 8 つまでしか出ない
