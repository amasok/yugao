## ADDED Requirements

### Requirement: 出来事の行に変更の参照を出す
yugao は、store の出来事の行 (`yugao events --jsonl`・`list_events`) に、その変更の `prj` と `asagao` (spec `change-refs`) を、読んだ時点の値で出す (MUST)。値が無いキーは出さない。表 `events` には参照を持たせず、行を出すときに `changes` から引く。そのため付け直すと、前の行も新しい値で出る。参照は空白・改行・記号の無い 64 字までの識別子で、受け手は照合の鍵としてだけ使うので、「出来事の行に出すもの」の出さないもの (agent の申告など) には当たらない。GitHub の行 (`review_requested`・`pr_opened`・`my_pr_activity` など) には出さない。行の形の版 `v` は 1 のままにする。
根拠: Issue #216 (change-refs の design.md 4・5 章)

#### Scenario: PR の無い変更の出来事
- **WHEN** PR の無い変更に `prj: "prj-security"` を付け、人がスレッドを渡す
- **THEN** `thread_handed` の行に `prj: "prj-security"` が出て、`number` は無く、`v` は 1

#### Scenario: 付け直す
- **WHEN** `prj` が `prj-a` の間に出来事が 1 つあり、そのあと `prj-b` に付け直してから `--since` で前のカーソルから読む
- **THEN** その行の `prj` は `prj-b`

#### Scenario: 参照の無い変更
- **WHEN** 参照を付けていない変更の出来事を読む
- **THEN** 行に `prj` と `asagao` の欄が無い
