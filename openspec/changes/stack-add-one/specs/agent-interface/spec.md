## ADDED Requirements

### Requirement: エージェントは stack の案を置ける
MCP の `update_description` の `stack` と CLI の `yugao review describe --stack` は、PR を出す前の自分の変更に、GitHub の stack をどうするかの案 (`add` 下の PR の stack に足す・`new` 下の PR と新しい stack を作る・`none` stack にしない) を置き、`clear` で消す (MUST)。渡さなければ前の案を変えない。題・本文と一緒に渡されたら、全部書くか全部断る (MUST)。GitHub に問い合わせず、何も送らない (MUST NOT)。今の案は `get_review` と `review show --json` の `proposed_stack` で読め、無ければ欄を出さない。どの PR の上に積むかは、`set_base` (CLI は `review base --set`) で決める。
根拠: Issue #413 (stack-add-one の design-agent.md 2 章)

#### Scenario: 案を置いても何も届かない
- **WHEN** エージェントが、自分の PR の上に積んだ変更に `update_description` で `stack: "new"` を渡す
- **THEN** 偽の GitHub に何も届かず、`get_review` の `proposed_stack` の `choice` が `new` になる

#### Scenario: CLI と MCP で同じ形
- **WHEN** 同じ変更に CLI の `yugao review describe --stack none --json` と MCP の `update_description` で同じ案を置く
- **THEN** 2 つの `proposed_stack` は、時刻と書き手を除いて同じ値になる

#### Scenario: 積む先を変えると見た記録が外れる
- **WHEN** 人が push と PR の本文を見たあとに、エージェントが `set_base` で base を別のブランチに変える
- **THEN** 「PR を出す」の行 (差分の始まりが変われば push の行も) は「見ていない」に戻り、読み直すまで送れない

### Requirement: stack の案を置けないとき
stack の案は、知らない値・`discard` と一緒・PR を出したあと・ほかの人の PR・閉じた変更と、base が、閉じていない自分の変更 (PR を出したものを含む) のブランチでないときの `add`・`new` は断り、何も書かない (MUST)。base の無い `add`・`new` のエラーは `set_base` を案内する (MUST)。
根拠: Issue #413 (stack-add-one の design-agent.md 2.2)

#### Scenario: 知らない値
- **WHEN** エージェントが、新しい題と一緒に `stack: "#364"` を渡す
- **THEN** 断られ、題も案も前のまま変わらない

#### Scenario: 積む先が無い
- **WHEN** base が `main` の変更に `stack: "add"` を渡す
- **THEN** 断られ、エラーが `set_base` を案内する

## MODIFIED Requirements

### Requirement: 話している間は題と本文を直に書き換えない
`update_description` と `yugao review describe` (`discard` も) は、変更の題か本文に未解決のスレッドがある間、エージェントから題・本文・`discard` を渡した呼び出しを、`draft_reply` で書き換え案を置く案内を付けて断る (MUST)。`stack` の案だけの呼び出しは断らない。スレッドがすべて解決すれば、前と同じに動く。人の書き換えは断らない。
根拠: body-threads の design.md 1 章の Q4 (#253)、stack-add-one の design-agent.md 2.2

#### Scenario: 未解決の間は断る
- **WHEN** 本文に未解決のスレッドがある変更で、エージェントが `update_description` に本文を渡す
- **THEN** 断られて本文は変わらず、エラーが `draft_reply` を案内する

#### Scenario: 解決したあと
- **WHEN** 人がそのスレッドを解決したあと、エージェントが `update_description` に本文を渡す
- **THEN** PR の前の変更なら本文が書き換わる

#### Scenario: stack の案だけを渡す
- **WHEN** 本文に未解決のスレッドがある変更で、エージェントが `update_description` に `stack` だけを渡す
- **THEN** 案が置かれ、題と本文は変わらない

#### Scenario: 題と stack を一緒に渡す
- **WHEN** 同じ変更で、題と `stack` を一緒に渡す
- **THEN** 断られ、題も案も変わらない
