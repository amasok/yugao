## ADDED Requirements

### Requirement: 出来事の行に変更の参照を出す
yugao は、store の出来事の行 (`yugao events --jsonl`・`list_events`) に、その変更の参照 (spec `change-refs`) を `refs: {キー: 値}` として、読んだ時点の値で出す (MUST)。値のある行が無ければ欄を出さず、書き手は出さない。表 `events` は変えず、付け直すと前の行も新しい値で出る。参照はエージェントも書けるが、空白・改行・制御文字の無い短い識別子と ASCII の値で、受け手は照合の鍵としてだけ使うので、「出来事の行に出すもの」の出さないもの (agent の申告など) には当たらない。GitHub の行には出さない。`v` は 1 のまま。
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
