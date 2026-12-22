## MODIFIED Requirements

### Requirement: store に出来事を残す
yugao は、スレッドを agent に渡した (`thread_handed`)・確認の画面が承認待ちになった (`approval_queued`)・承認した操作が全部送れた (`approval_sent`)・承認待ちを捨てた (`approval_rejected`)・送れないか保留になった (`approval_failed`)・agent に頼んだ (`agent_request`)・会話に書いた (`user_message`)・対応案を受け入れた (`plan_accepted`) とき、同じ Tx で store の表 `events` に 1 行書く (MUST)。行は種類・時刻・変更・承認と失敗の種類・頼みごとの id と種類・発言の id・数・書き手の種類 (`user`・`agent`) だけを持ち、本文・一言・題・パス・エラーの文を持たない。行は 10,000 までで、超えたら古い方から消す。番号 (`seq`) は使い回さない。
根拠: Issue #197 (external-tools の design.md 2 章)・#263

#### Scenario: 渡したスレッド
- **WHEN** 人が TUI で 3 つのスレッドを agent に渡す
- **THEN** `events` に `kind = 'thread_handed'`・`count = 3`・`by = 'user'` の 1 行が増え、スレッドの本文はどの欄にも無い

#### Scenario: Tx が戻る
- **WHEN** 頼みごとを積む Tx が、開いた頼みごとの上限で断られる
- **THEN** `agent_request` の行は残らない

#### Scenario: 送れなかった
- **WHEN** 承認した返事の送り出しが GitHub に断られて `failed` になる
- **THEN** `kind = 'approval_failed'`・`approval = 'respond_pr'`・`reason = 'failed'` の 1 行が増え、GitHub のエラーの文は残らない

#### Scenario: 表を作り直したあとのカーソル
- **WHEN** 出来事が 5 行ある前の版の store を、`user_message` を受ける版に上げる
- **THEN** 5 行の `seq` と中身が変わらず、上げる前のカーソルで続きが読める

## ADDED Requirements

### Requirement: ユーザーの発言の出来事
ユーザー (`user:*`) が変更の会話・差分の行・スレッドに種類 `say` の発言を書いたとき (新しい会話のスレッドの初めの発言を含む)、yugao は `kind: "user_message"` の行を 1 つ出さなければならない (MUST)。行は発言の id を `message` に持ち、`by` は `user` とし、本文・パス・スレッドの id を持たない。`yugao events --jsonl` と `list_events` は同じ形で出す。エージェントの発言・`@` の頼みごとが会話に残す発言・提案を受け入れた、直した、捨てた記録では、`user_message` を出さない。`v` は 1 のまま。
根拠: Issue #263 (user-message-event の design.md 1・2 章)

#### Scenario: agent タブから話す
- **WHEN** レーン `prj-a` の変更で、人が agent タブの `i` から「token は xxx」と書き、リポジトリの外で `yugao events --jsonl` を前のカーソルから読む
- **THEN** `kind: "user_message"`・`message: "msg_…"`・`by: "user"`・`lane: "prj-a"` の 1 行が出て、どの欄にも「token は xxx」が無い

#### Scenario: 差分の行に新しいスレッドを立てる
- **WHEN** 人が自分の変更の差分の行で `c` から書く
- **THEN** `user_message` の行が 1 つ出て、`thread` とパスの欄は無い

#### Scenario: 頼みごとと二重にしない
- **WHEN** 人が `@` で一言を添えて頼む
- **THEN** `agent_request` の行が 1 つ出て、`user_message` の行は出ない

#### Scenario: エージェントの発言
- **WHEN** エージェントが `post_message` で発言する
- **THEN** 出来事の行は増えない

#### Scenario: 対応案を受け入れる
- **WHEN** 人がスレッドの対応案を受け入れる
- **THEN** `plan_accepted` の行が 1 つ出て、`user_message` の行は出ない

#### Scenario: 渡していないスレッド
- **WHEN** 人が agent に渡していない GitHub のスレッドに書こうとして、見せる確かめで断る
- **THEN** 発言も `user_message` の行も残らない

#### Scenario: 行から本文を読む
- **WHEN** 同じ変更で人が 2 回発言し、1 つ目の行の `message` を `list_messages` の `after` に渡す
- **THEN** 2 つ目の行の `message` と同じ id の発言が本文付きで返る

#### Scenario: 起こされたエージェントが初めて読む
- **WHEN** `user_message` の行が出たあと、その変更を読んだことのないエージェントが `list_messages` を `after: "start"`・`wait_sec: 60` で呼ぶ
- **THEN** 待たずに、行の `message` と同じ id の発言が本文付きで返る

### Requirement: 対応案の受け入れの出来事
ユーザーがスレッドの対応案を受け入れたとき (直して受け入れたときを含む)、yugao は `kind: "plan_accepted"` の行を 1 つ出さなければならない (MUST)。行は受け入れの記録の id を `message` に持ち、`by` は `user` とし、案の本文・パス・スレッドの id を持たない。返信案の受け入れ・案を捨てたこと・断られた受け入れでは出さない。
根拠: Issue #263 (user-message-event の design.md 1・2・3.1 章)

#### Scenario: そのまま受け入れる
- **WHEN** レーン `prj-a` の変更で、人が待っている対応案を受け入れる
- **THEN** `kind: "plan_accepted"`・`message: "msg_…"`・`by: "user"`・`lane: "prj-a"` の 1 行が出て、`list_messages` の同じ id の発言は `kind: "accepted"`・`proposal_kind: "plan"`

#### Scenario: 直して受け入れる
- **WHEN** 人が対応案を書き直して受け入れる
- **THEN** `plan_accepted` の行が 1 つ出て、記録の `thread` を `get_thread` に渡すと `plan` は人の書いた文

#### Scenario: 書き直された案
- **WHEN** 人が読んだあとにエージェントが案を書き直し、人が前の版を受け入れようとして断られる
- **THEN** `plan_accepted` の行は残らない

#### Scenario: 返信案を受け入れる
- **WHEN** 人が GitHub への返信案を受け入れる
- **THEN** 出来事の行は増えない

### Requirement: 発言した TUI のレーン
レーンの付いた TUI (`yugao tui --lane`) からユーザーが発言するか対応案を受け入れ、変更にレーンが無いとき、yugao は同じ Tx で変更にそのレーンを付けなければならない (MUST)。既にあるレーンは変えない。発言や受け入れが断られたときは付けない。
根拠: Issue #263 (user-message-event の design.md 2.3)、Issue #242 (頼みごとの同じ決まり)

#### Scenario: レーンの無い変更に話す
- **WHEN** レーンの無い変更に、`yugao tui --lane prj-b` の TUI で人が発言する
- **THEN** 変更のレーンが `prj-b` になり、その `user_message` の行に `"lane":"prj-b"` がある

#### Scenario: ほかのレーンの変更に話す
- **WHEN** レーン `prj-a` の変更に、`yugao tui --lane prj-b` の TUI で人が発言する
- **THEN** 変更のレーンは `prj-a` のまま、行にも `"lane":"prj-a"` がある
