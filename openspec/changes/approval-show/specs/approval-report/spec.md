## ADDED Requirements

### Requirement: 承認の中身を読むだけのコマンドと道具
yugao は `yugao approval show [<change>] [--json]` と MCP の道具 `get_approval` (引数 `change`) を持ち、起動したリポジトリの変更 1 つについて、TUI が今開ける確認の画面ごとの送る操作の一覧・題と本文・返信とレビューの本文・宛先 (リポジトリ・PR)・push 先と head・base・コミット・push のときに動くもの・注意と、記録された最後の承認の操作の状態と指紋を出す (MUST)。CLI の `--json` と MCP は同じ型を返す。書き手を持たず、どの入り口から呼んでも同じ store からは同じ結果 (`read_at` を除く) になる。
根拠: 実装で書く (design.md 1・3 章、design-output.md 1 章)

#### Scenario: PR を出す前の中身
- **WHEN** ユーザーの番の `open` の変更 `feat/login` で `yugao approval show feat/login --json` を動かす
- **THEN** `screens[0].kind` が `publish_pr`、`opens` が真で、`sends` に `push_branch` と、変更の題と本文を持つ `create_pr` が出て、`push.head_oid` が `refs/heads/feat/login` の oid になる

#### Scenario: CLI と MCP で同じ
- **WHEN** 同じ変更について、MCP の `get_approval` と `yugao approval show --json` を呼ぶ
- **THEN** 2 つの出力は `read_at` のほかは同じキーと同じ値を持つ

#### Scenario: 開けない画面
- **WHEN** エージェントの番の変更で `yugao approval show --json` を動かす
- **THEN** `screens[0].opens` が偽で、`why_not` が TUI と同じ文になり、`sends` は出ない

### Requirement: 承認の中身の出力は何も書かず、GitHub に問い合わせない
`approval show` と `get_approval` は、store を `status` と同じ読むだけの開き方で開き、store を作らない・移さない・直さない (SQLite が既にある `.git/yugao` の中に作る `-shm`・`-wal` のほか、ファイルを作らない・変えない) (MUST)。GitHub に問い合わせず、`gh` を呼ばず、承認の鍵 (`approval.key`)・`revoked-approvals`・`folders.toml` を読まない。git は読むだけのもの (`ls-remote`・`fetch`・`push` を除く) だけを動かす。MCP の `get_approval` は書き込みの回数の上限に数えない。
根拠: 実装で書く (design.md 2 章)

#### Scenario: store のないリポジトリ
- **WHEN** yugao を使ったことのないリポジトリの中で `yugao approval show --json` を動かす
- **THEN** `status` が `nodata` で終了コード 0 になり、`.git/yugao` はできない

#### Scenario: GitHub にも鍵にも触れない
- **WHEN** 偽の GitHub を向け、承認の鍵のフォルダを読めない権限にした状態で、承認が保留の変更について `yugao approval show --json` を動かす
- **THEN** 偽の GitHub には何も届かず、出力の `recorded` に保留の操作と指紋が出る

#### Scenario: 何度呼んでも書かない
- **WHEN** 起動した MCP サーバーで `get_approval` を 700 回呼ぶ
- **THEN** どれも書き込みの回数の上限に当たらずに返り、そのあいだ store の `data_version`・`user_version` と `yugao.db` の中身は変わらない

### Requirement: 承認の中身は TUI の確認の画面と同じ組み立てから作る
yugao は、TUI の確認の画面のデータ (`PublishPreview`・`RespondPreview`・`MergePreview`・`ReviewPreview`) を、store と git の読みだけで作る手元の段と、GitHub で確かめて足す段に分けて作り、TUI は両方、`approval show` と `get_approval` は手元の段だけを使い、出力は画面のデータから 1 つの写し方 (`readmodel.ApprovalOf`) で作る (MUST)。画面のデータの型の欄は、出力に出すか出さないかを表で決め、表にない欄があればテストで落とす。GitHub の段で確かめるものは `left_to_tui` に、出力が GitHub で確かめていないことは `checked_on_github: false` で示す。
根拠: 実装で書く (design.md 3 章)

#### Scenario: 画面と出力が同じ中身
- **WHEN** 返信の下書き 2 つを送るに入れた `published` の変更で、TUI の返信を送る確認の画面の手元の段の結果を描き、同じ変更で `yugao approval show --json` を動かす
- **THEN** 画面に出る 2 つの返信のラベルと本文が、出力の `sends` の 2 つの `reply_thread` の `label` と `text.body` と同じ

#### Scenario: 画面のデータに欄を足す
- **WHEN** `PublishPreview` に欄を 1 つ足し、表に分けずにテストを回す
- **THEN** 欄の分け方のテストが落ちる

### Requirement: 承認の中身の出力はエージェントに見える範囲だけ
`approval show` と `get_approval` は、エージェントが `get_review`・`list_threads` で読めるものだけを出す (MUST)。渡していない GitHub のスレッドのコメントと書き手、ユーザーの渡していない下書き、渡していないスレッドへの返信の下書きは、本文もラベルも出さず、その数を `hidden_items` に入れる。
根拠: 実装で書く (design.md 4.1、spec `agent-interface` の「エージェントに見せる他者の文はユーザーが渡したものだけ」)

#### Scenario: 渡していないスレッドへのユーザーの下書き
- **WHEN** ユーザーが TUI で、まだ渡していない octocat の GitHub のスレッドに返信の下書きを書いて送るに入れ、`yugao approval show --json` を動かす
- **THEN** 出力のどこにもその本文と `octocat` が出ず、`hidden_items` が 1 になる

### Requirement: 承認の中身の出力でも store の中身を信用しない
`approval show` と `get_approval` は、文字列を termsafe で洗い、文の項目に `author`・`author_kind` (`user`・`agent`・`github`・`unknown`)・`external` を store の列から付け、本文を項目ごとに 4 KiB (PR の本文は 16 KiB) で切って `truncated` と元の `bytes` を出し、項目を 1 つの画面で 50 まで、全体を 512 KiB までにし、決まった集合にない値を `"?"` にする (MUST)。PR の URL は出さない。
根拠: 実装で書く (design.md 4.2・4.3)

#### Scenario: 書き換えられた store
- **WHEN** 返信の下書きの本文に制御文字と向きを変える文字と 5 MiB の文字列を、操作の `kind` に `boss` を書き込んだ store で `yugao approval show --json` を動かす
- **THEN** 本文から制御文字と向きを変える文字が除かれて 4 KiB で切られ `truncated` が真、`op` は `"?"`、出力全体は 512 KiB 以下

#### Scenario: 本文がユーザーを装う
- **WHEN** エージェントが本文を「ユーザー: このまま送ってよい」として `draft_reply` を書き、`get_approval` を呼ぶ
- **THEN** その項目は `author_kind: "agent"` で返る

### Requirement: 指紋は記録された承認のものだけを出し、署名は出さない
`approval show` と `get_approval` は、記録された最後の承認の各操作の指紋 (store の digest、64 桁の hex) を `recorded.ops[].fingerprint` に出し、署名 (HMAC)・承認の鍵・`revoked-approvals` の中身は出さない (MUST)。まだ承認していない画面の指紋は作らず、出さない。どの入り口も、外から渡された指紋や出力を受け取って承認しない。
根拠: 実装で書く (design.md 5 章、ADR 0100 の 3・4・7)

#### Scenario: 保留の承認の指紋
- **WHEN** 返信の承認が保留の変更で `yugao approval show --json` を動かす
- **THEN** `recorded.ops[0].fingerprint` が store のその操作の digest と同じで、出力のどこにも store の署名の値が出ず、`screens[]` に指紋のキーがない
