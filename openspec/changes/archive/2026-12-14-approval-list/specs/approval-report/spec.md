## ADDED Requirements

### Requirement: 承認待ちの一覧を読むだけのコマンドと道具
yugao は `yugao approval list [--json] [--repo <鍵>]` と MCP の道具 `list_approvals` (引数なし) を持ち、TUI で承認が要る変更 (自分の変更は横断の画面の「あなたの番」「保留」「失敗」の行と同じもの、ほかの人の変更は開いていてユーザーの番か保留・失敗のあるもの) について、確認の画面ごとに 1 件を出す (MUST)。リポジトリの外では全体の登録のすべてを、リポジトリの中と MCP ではそのリポジトリだけを読む。出力は `schema_version` 1・`read_at`・`approvals` を持ち、CLI の `--json` と MCP は同じ型を返す。`approval show` の出力 (`schema_version` 1) は変えない。
根拠: 実装で書く (approval-list の design.md 1・4 章)

#### Scenario: 2 つのリポジトリの承認待ち
- **WHEN** 登録した `acme/api` にユーザーの番の `open` の変更、`acme/web` に取り込み済みのほかの人の PR のユーザーの番の変更がある状態で、リポジトリの外で `yugao approval list --json` を動かす
- **THEN** `approvals` に `acme/api` の `publish_pr` と `acme/web` の `review_pr` が `state: "awaiting_approval"`・`opens: true`・`checked_git: false` で出る

#### Scenario: エージェントの番の変更は出ない
- **WHEN** エージェントの番の変更と送り出し中の変更だけがあるリポジトリで `yugao approval list --json` を動かす
- **THEN** `approvals` は空

#### Scenario: CLI と MCP で同じ
- **WHEN** 同じリポジトリで、同じ表示の言語で、MCP の `list_approvals` とその中の `yugao approval list --json` を呼ぶ
- **THEN** 2 つの出力は `read_at` のほかは同じキーと同じ値を持つ

### Requirement: 承認待ちの 1 件の形は asagao の一覧とそろえる
`approval list` の 1 件は、asagao の承認待ちの一覧と共通の `tool` (`yugao`)・`scope`・`id` (`<change_id>/<kind>`)・`kind`・`summary`・`created_by`・`created_at`・`state` (`awaiting_approval` か `blocked`)・`web_path` と、yugao だけの `change_id`・`opens`・`why_not`・`as_of`・`checked_git` を持ち、`fingerprint` を持たない (MUST)。
根拠: 実装で書く (approval-list の design.md 4.3、design-output.md 1 章、amasok/asagao#246)

#### Scenario: 開かない画面の 1 件
- **WHEN** まだ PR を取り込んでいないユーザーの番の `published` の変更で `yugao approval list --json` を動かす
- **THEN** その変更の `respond_pr` の件は `id` が `<change_id>/respond_pr`、`state` が `blocked`、`opens` が偽で `why_not` を持ち、`fingerprint` のキーを持たない

### Requirement: 承認待ちの一覧は store だけを読む
`approval list` と `list_approvals` は、各リポジトリの store を `status` と同じ読むだけの開き方で開き、store を作らない・移さない・直さない (MUST)。起動したフォルダで場所を決める git (`Locate` と作業ツリーの確かめ) のほかに git を動かさず、リポジトリの外では登録したリポジトリで git を一度も動かさない。GitHub に問い合わせず、`gh` を呼ばず、承認の鍵 (`approval.key`)・`web-credentials.json` を読まない。store の無いもの・版の違うもの・読めないもの (読みのどのエラーも、呼び出しの取り消しのほか) は、そのリポジトリの行に状態と決まった文の理由を出して読み続け、全体は終了コード 0 で返す。MCP の `list_approvals` は書き込みの回数の上限に数えない。
根拠: 実装で書く (approval-list の design.md 3 章、ADR 0111)

#### Scenario: store のないリポジトリと版の古い store
- **WHEN** store のない `acme/new` と版の古い store の `acme/old` を登録して、リポジトリの外で `yugao approval list --json` を動かす
- **THEN** 終了コード 0 で、`repos` に `acme/new` が `nodata`、`acme/old` が `older` で出て、`acme/new` に `.git/yugao` はできず、`acme/old` の store の版は変わらない

#### Scenario: git も GitHub も鍵も使わない
- **WHEN** PATH の先頭に、呼ばれた cwd と引数を記録して本物の git に渡す包みと、呼ばれたら印を残す偽の `gh` を置き、承認の鍵のフォルダを読めない権限にし、偽の GitHub を向けて、リポジトリの外で `yugao approval list --json` を動かす
- **THEN** 一覧は返り、git の記録は起動したフォルダの場所を決めるものだけで、登録したリポジトリでは git が呼ばれず、`gh` の印はなく、偽の GitHub には何も届かない

#### Scenario: 1 つの store が壊れていても止まらない
- **WHEN** 3 つの登録のうち 1 つの store の変更の id の形を崩し、リポジトリの外で `yugao approval list --json` を動かす
- **THEN** 終了コード 0 で、そのリポジトリの行が `unreadable` になり、理由の文にパスが出ず、ほかの 2 つの承認待ちは出る

### Requirement: 一覧の開くかの判定は store から分かる範囲で approval show と食い違わない
`approval list` は、各画面が開くかを `approval show` と同じ判定の関数の store の部分だけで決め、各件に `checked_git: false` を付ける (MUST)。一覧で開かない (`opens: false`) 画面は、同じ store と git で `approval show` を動かしても開かず、`why_not` の 1 つ目が同じ文になる。一覧で開く画面が git の分で開かないことはあり、その判定は画面を開くときに行う。
根拠: 実装で書く (approval-list の design.md 4.2)

#### Scenario: 取り込む前の返信の画面
- **WHEN** ユーザーの番の `published` の変更で、まだ PR を取り込んでいない状態で `yugao approval list --json` を動かす
- **THEN** その変更の `respond_pr` は `state: "blocked"`・`opens: false` で、`why_not[0]` が同じ変更の `yugao approval show --json` の `respond_pr` の `why_not[0]` と同じ

### Requirement: 承認待ちの一覧でも store の中身を信用しない
`approval list` と `list_approvals` は、出力の文字列を termsafe に通し、`summary` を 1 行にして 60 文字まで、`created_by` を 64 文字まで、`why_not` を 1 件 5 文・1 文 256 文字までに切り、知らない値を出さない (MUST)。1 つのリポジトリで変更 200 件、全体で 500 件までにして超えた数を `more` に出し、JSON の全体を 512 KiB 以下にする。理由の文に store や OS のエラーの文を入れない。
根拠: 実装で書く (approval-list の design.md 4.4、design-output.md 3 章)

#### Scenario: 敵意のある題
- **WHEN** 題に端末の制御文字・向きを変える文字・改行と 4 KiB の文を書いた変更が承認待ちの store で `yugao approval list --json` を動かす
- **THEN** その件の `summary` は制御文字と向きを変える文字を含まない 1 行の 60 文字以下になる

#### Scenario: 多すぎる変更
- **WHEN** 承認待ちの変更を 300 件書いた store を登録して `yugao approval list --json` を動かす
- **THEN** そのリポジトリの行の `more` が 100 で、JSON の全体が 512 KiB 以下
