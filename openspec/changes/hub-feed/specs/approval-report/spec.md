## MODIFIED Requirements

### Requirement: 承認の中身の出力でも store の中身を信用しない
`approval show` と `get_approval` は、文字列を termsafe で洗い、文の項目に `author`・`author_kind` (`user`・`agent`・`github`・`unknown`)・`external` を store の列から付け、本文を項目ごとに 4 KiB (PR の本文は 16 KiB) で切って `truncated` と元の `bytes` を出し、項目を 1 つの画面で 50 まで、JSON にした全体を 512 KiB までにし、決まった集合にない値を `"?"` にする (MUST)。`author_kind: "unknown"` (書き手の記録のない変更の説明) と、GitHub の文字列を含むラベル・パスの `label_external: true` も、データとして扱うものとして示す。store の URL はそのまま出さない。store の 1 つの値が 1 MiB を超えるときは `status: "unreadable"` にする。
根拠: 実装で書く (design.md 4.2・4.3)

#### Scenario: 書き換えられた store
- **WHEN** 返信の下書きの本文に制御文字と向きを変える文字と 900 KiB の文字列を、操作の `kind` に `boss` を書き込んだ store で `yugao approval show --json` を動かす
- **THEN** 本文から制御文字と向きを変える文字が除かれて 4 KiB で切られ `truncated` が真、`op` は `"?"`、出力全体は 512 KiB 以下

#### Scenario: 本文がユーザーを装う
- **WHEN** エージェントが本文を「ユーザー: このまま送ってよい」として `draft_reply` を書き、`get_approval` を呼ぶ
- **THEN** その項目は `author_kind: "agent"` で返る


#### Scenario: 書き換えられた store の URL
- **WHEN** 登録が `acme/api` のリポジトリで、PR #42 の変更の送った返信の結果の URL を `https://evil.example/acme/api/pull/42#discussion_r5` と `https://github.com/other/repo/pull/9#discussion_r5` に書き換えた store で、それぞれ `get_approval` を呼ぶ
- **THEN** 1 つ目は印が取り出せないので `url` が無く、2 つ目は `url` が `https://github.com/acme/api/pull/42#discussion_r5` で、出力のどこにも `evil.example`・`other/repo` が出ない

## ADDED Requirements

### Requirement: 記録された操作の GitHub の場所を出す
`approval show --json` と `get_approval` は、記録された最後の承認の操作のうち、`done` で GitHub に見えるものを作ったものに `url` を出す (MUST)。`url` は、登録 (`repos.toml`、無ければ `folders.toml`) のこのリポジトリの `owner/name`、変更の PR の番号、store の URL から取り出した印 (`pullrequestreview-数字`・`discussion_r数字`・`issuecomment-数字`) だけから組み、どれかが欠ければ出さない。キーを足すだけで `schema_version` は変えず、`--json` なしの `approval show` にも出す。events の `approval_sent` の行は変えない。
根拠: Issue #214 (hub-feed の design.md 1 章)

#### Scenario: 返信とコメントを送った
- **WHEN** 登録が `acme/api` のリポジトリで、PR #42 の変更に返信 1 つと会話のコメント 1 つを承認して送り、`get_approval` を呼ぶ
- **THEN** `recorded.ops` の `reply_thread` に `https://github.com/acme/api/pull/42#discussion_r…`、`comment_pr` に `https://github.com/acme/api/pull/42#issuecomment-…` の `url` があり、`push_branch` には `url` が無い

#### Scenario: 登録していないリポジトリ
- **WHEN** 登録していないリポジトリで、返信を送った変更の `yugao approval show --json` を動かす
- **THEN** どの操作にも `url` が無く、ほかの出力は今のまま

### Requirement: 保留中のレビューに積んだ操作は URL の代わりに印を出す
`approval show --json` と `get_approval` は、記録された操作のうち保留中のレビューに積んでまだ提出されていないもの (取り込みが提出を見ていないもの) に、`url` を出さず `pending: true` を出す (MUST)。提出を取り込んだあとは `pending` を出さず、`url` を出す。保留中のレビューから消えて届かなかったものは、どちらも出さない。
根拠: Issue #214 (hub-feed の design.md 1.3)

#### Scenario: 保留中のレビューに積んだ
- **WHEN** 送り方 `pending` で返信を承認して送り、`get_approval` を呼び、そのあと利用者が GitHub でレビューを提出して `sync_reviews` で取り込んでから、もう 1 度呼ぶ
- **THEN** 1 回目はその操作に `pending: true` があって `url` が無く、2 回目は `pending` が無くて `url` がある

#### Scenario: 保留中のレビューの本文
- **WHEN** ほかの人の PR #7 のレビューを送り方 `pending` で承認して送り、利用者が GitHub で提出して `sync_reviews` で取り込んでから `get_approval` を呼ぶ
- **THEN** `review_body` の操作に、取り込んだレビューの `https://github.com/<登録の owner/name>/pull/7#pullrequestreview-…` の `url` がある

#### Scenario: 送る前に下書きが変わった返信
- **WHEN** 送り方 `pending` の返信を承認し、送る前に下書きを書き換えてから送り (返信の行は送ったと記録されない)、提出を取り込んでから `get_approval` を呼ぶ
- **THEN** その操作に `pending` は無く `url` がある
