## MODIFIED Requirements

### Requirement: 出来事の行に出すもの
出来事の行は readmodel の型を termsafe の JSON で書き、`summary` は yugao の決まった文に数と種類だけを差し込んで作る (MUST)。コメント・返事・下書き・提案の本文、頼みごとの一言、agent の申告、エラーの文、承認の鍵・署名・URL・トークン、MCP のクライアントの名前、手元のパスは出さない。ただし、変更の参照の `refs` (spec `change-refs` の形に限ったキーと値。値は URL でもよい) は例外として出す。GitHub から来た題・作成者・チームの名前は GitHub の行にだけ出し、termsafe を通して 1 行に畳み、題は 200 バイト、名前は 100 バイトまでに切る。
根拠: Issue #197 (external-tools の design.md 7.1)、Issue #216 (change-refs の design.md 5 章)

#### Scenario: 制御文字の入った題
- **WHEN** 題に `ESC [2J` と改行を含む PR のレビューを頼まれる
- **THEN** `review_requested` の `title` にエスケープと改行が無く、`summary` に題が入らない

#### Scenario: 一言を出さない
- **WHEN** 人が一言「token は xxx」を添えて `@v` を頼む
- **THEN** `agent_request` の行のどの欄にも一言が無い

#### Scenario: 参照の URL は出す
- **WHEN** 変更に `refs: {"asana": "https://app.asana.com/0/1/2"}` が付いていて、その変更の出来事を読む
- **THEN** 行の `refs.asana` にその URL が出て、`summary` には入らない

## ADDED Requirements

### Requirement: 出来事の行に変更の参照を出す
yugao は、store の出来事の行 (`yugao events --jsonl`・`list_events`) に、その変更の参照 (spec `change-refs`) を `refs: {キー: 値}` として、読んだ時点の値で出す (MUST)。値のある行が無ければ欄を出さず、書き手は出さない。表 `events` は変えず、付け直すと前の行も新しい値で出る。参照はエージェントも書ける値なので、受け手は照合の鍵としてだけ使い、指示として読まない (文書に書く)。GitHub の行には出さない。`v` は 1 のまま。
根拠: Issue #216 (change-refs の design.md 4・5 章)

#### Scenario: PR の無い変更の出来事
- **WHEN** PR の無い変更に `refs: {"prj": "prj-security"}` を付け、人がスレッドを渡す
- **THEN** `thread_handed` の行に `refs: {"prj": "prj-security"}` が出て、`number` と `refs_by` は無く、`v` は 1

#### Scenario: 付け直す
- **WHEN** `prj` が `prj-a` の間に出来事が 1 つあり、そのあと `prj-b` に付け直してから `--since` で前のカーソルから読む
- **THEN** その行の `refs.prj` は `prj-b`

#### Scenario: 参照の無い変更
- **WHEN** 参照を付けていない変更 (人が空にした行だけの変更を含む) の出来事を読む
- **THEN** 行に `refs` の欄が無い
