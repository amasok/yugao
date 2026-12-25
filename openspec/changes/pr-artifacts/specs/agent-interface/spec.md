## ADDED Requirements

### Requirement: エージェントに見せる artifact はユーザーが渡したものだけ
`list_artifacts`・`get_artifact` (CLI の `yugao artifact list`・`show`) は、ほかの人が書いたか最後に直した artifact のうち、ユーザーが TUI で渡し、渡したときから本文が変わっていないものだけを出す (MUST)。渡していないものは名前も本文も出さずに数だけを出し、渡した後に変わったものは番号とそのことだけを出す。viewer が作って、ほかの人が直していない artifact は、渡さなくても出す。渡す口を CLI・MCP に作らない (MUST NOT)。
根拠: Issue #387 (pr-artifacts の design.md 5 章)

#### Scenario: 渡していない artifact
- **WHEN** ほかの人の artifact が 1 つある PR を取り込み、渡さないまま agent が `list_artifacts` を呼ぶ
- **THEN** その名前も本文も出ず、`not_handed` が 1 になる

#### Scenario: 渡した後に書き換えられた
- **WHEN** ユーザーが渡したあと、GitHub でその artifact の本文が変わり、取り込んでから agent が `get_artifact` を呼ぶ
- **THEN** 新しい本文は出ず、渡した後に変わったことだけが出る

#### Scenario: 自分の artifact をほかの人が直した
- **WHEN** viewer が作り、ほかの人が最後に直した artifact を取り込み、agent が `list_artifacts` を呼ぶ
- **THEN** 渡すまで出ない

### Requirement: artifact を読む道具の出し方
artifact を読む道具は、出す artifact にどれも `external: true` を付け、HTML もソースの文字として出し、切った本文には `body_truncated: true` を付ける (MUST)。道具は MCP の組 `artifact` に入れ、既定の組に入れない。`get_review` の `pr` には、1 件以上あるときだけ数 (`count`・`not_handed`) を出す。
根拠: Issue #387 (pr-artifacts の design.md 5 章)

#### Scenario: 既定の道具の一覧
- **WHEN** `--tools` も `[mcp] tools` も無しで `yugao mcp` の道具の一覧を読む
- **THEN** `list_artifacts`・`get_artifact`・`propose_artifact` は無い

#### Scenario: artifacts の無い PR の get_review
- **WHEN** artifacts の無い PR の変更で `get_review` を呼ぶ
- **THEN** `pr` に `artifacts` の欄は無い

### Requirement: エージェントは artifact を付ける案を置く
`propose_artifact` (CLI の `yugao artifact propose`) は、PR を出した後の自分の変更に、名前と Markdown の本文の案を置くか置き換え、`withdraw` で取り下げる (MUST)。GitHub には書かない。名前は文字・数字・空白・`.`・`-`・`_` で、初めと終わりが文字か数字、数字だけでなく、200 バイトまで。本文は空でない UTF-8 で 65,536 バイトまで、端末に出せない文字を含まない。1 つの変更に 10 まで。ユーザーが書いたか直した案は、置き換えも取り下げもできない。承認する道具・送る道具は持たない (MUST NOT)。
根拠: Issue #387 (pr-artifacts の design-write.md 2・3 章)

#### Scenario: 案を置く
- **WHEN** agent が PR を出した後の自分の変更に `propose_artifact` を呼ぶ
- **THEN** 案が置かれ、偽の GitHub には何も届かず、返る `next_action` はユーザーの承認待ち

#### Scenario: ユーザーの案は置き換えられない
- **WHEN** ユーザーが TUI で直した案と同じ名前で、agent が `propose_artifact` を呼ぶ
- **THEN** 断られ、案はユーザーのままになる

#### Scenario: ほかの人の PR
- **WHEN** ほかの人の PR の変更に `propose_artifact` を呼ぶ
- **THEN** 断られ、案は置かれない
