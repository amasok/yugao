## ADDED Requirements

### Requirement: store に出来事を残す
yugao は、人がスレッドを agent に渡した (`thread_handed`)・確認の画面が承認待ちになった (`approval_queued`)・承認した操作が全部送れた (`approval_sent`)・人が承認待ちを捨てた (`approval_rejected`)・送れなかったか保留になった (`approval_failed`)・人が agent に頼んだ (`agent_request`) ときに、その操作と同じ Tx で store の表 `events` に 1 行書く (MUST)。行は種類・時刻・変更・承認の種類・失敗の種類・頼みごとの id と種類・数・書き手の種類 (`user`・`agent`) だけを持ち、本文・一言・題・パス・エラーの文を持たない。行は 10,000 までで、超えたら古い方から消す。番号 (`seq`) は使い回さない。
根拠: Issue #197 (external-tools の design.md 2 章)

#### Scenario: 渡したスレッド
- **WHEN** 人が TUI で 3 つのスレッドを agent に渡す
- **THEN** `events` に `kind = 'thread_handed'`・`count = 3`・`by = 'user'` の 1 行が増え、スレッドの本文はどの欄にも無い

#### Scenario: Tx が戻る
- **WHEN** 頼みごとを積む Tx が、開いた頼みごとの上限で断られる
- **THEN** `agent_request` の行は残らない

#### Scenario: 送れなかった
- **WHEN** 承認した返事の送り出しが GitHub に断られて `failed` になる
- **THEN** `kind = 'approval_failed'`・`approval = 'respond_pr'`・`reason = 'failed'` の 1 行が増え、GitHub のエラーの文は残らない

### Requirement: 出来事をカーソルで読む
`yugao events --jsonl` は今のカーソルを `kind: "cursor"` の 1 行で出して終わり、`--since <カーソル>` を付けるとそのカーソルより後の出来事を 1 行ずつ出して終わる (MUST)。範囲は `approval list` と同じ (リポジトリの外は全体の登録、中はそのリポジトリ) で、store を読むだけで開き、何も書かない。カーソルは store ごとの epoch と番号の組で、時刻を使わない。store を作り直したとき・間の行が消えていたときは `kind: "gap"` の行を出してから、読める所から出す。カーソルに無い store は今の終わりから読む。`--jsonl` が無い、またはカーソルの形が違うときは、何も読まずに終了コード 2 で終わる。
根拠: Issue #197 (external-tools の design.md 3.1〜3.3)

#### Scenario: 初めて呼ぶ
- **WHEN** 出来事が 50 行ある store で `yugao events --jsonl` を実行する
- **THEN** `kind: "cursor"` の 1 行だけが出る

#### Scenario: 同じ秒の出来事を取りこぼさない
- **WHEN** 同じ秒に 2 つの承認が送られ、1 つ目のあとに読んだカーソルで `--since` を付けて読む
- **THEN** 2 つ目の `approval_sent` だけが出る

#### Scenario: 2 つのリポジトリ
- **WHEN** リポジトリの外で、acme/api と acme/web の両方に出来事が増えたあと、前のカーソルで読む
- **THEN** 両方の出来事が出て、最後の行の `cursor` で読み直すと何も出ない

#### Scenario: store を作り直した
- **WHEN** acme/api の store を消して作り直してから、前のカーソルで読む
- **THEN** acme/api の `gap` の行が出てから、新しい store の出来事が初めから出る

### Requirement: 出し続ける
`yugao events --follow --jsonl` は、各 store の `data_version` を 1 秒ごとに見て、増えた出来事を出し続け、SIGINT・SIGTERM・出力先が閉じたときに終了コード 0 で終わる (MUST)。行ごとに書き出す。
根拠: Issue #197 (external-tools の design.md 3.4)

#### Scenario: 頼みごとを tail する
- **WHEN** `yugao events --follow --jsonl` を動かしたまま、人が TUI で `@r` を頼む
- **THEN** 2 秒以内に `kind: "agent_request"` の行が出て、`request` の id・`request_kind: "reply"`・対象の数があり、一言は含まれない

### Requirement: GitHub の新着を見回る
`--follow --reviews` のときだけ、`status --reviews` と同じ読みと上限 (同じ範囲は 60 秒に 1 回、エージェントの読みと合わせて 1 時間 30 回) で、`--interval` (既定 5 分、2〜60 分) ごとに GitHub を読み、最初の読みを基準にして、前回の読みと比べて `review_requested`・`pr_opened`・`my_pr_activity` の行を出す (MUST)。`my_pr_activity` はレビューとコメントの増えた数だけで、中身を出さない。上限に当たったときは `kind: "wait"` と `retry_after_sec` の 1 行を出して、その秒数を待つ。GitHub の行にはカーソルを付けず、store にも残さない。`--follow` なしの `--reviews` は終了コード 2 で断る。
根拠: Issue #197 (external-tools の design.md 3.4)

#### Scenario: 基準のあとに頼まれた
- **WHEN** `--follow --reviews` を始め、2 回目の読みまでに bob の PR acme/web#318 のレビューを自分に頼まれる
- **THEN** 1 回目の読みでは GitHub の行が出ず、2 回目の読みで `review_requested`・`repo: "acme/web"`・`number: 318`・`to: "me"` の 1 行が出る

#### Scenario: 自分の PR に指摘
- **WHEN** 自分の PR acme/api#61 にレビュー 1 つとコメント 2 つが付く
- **THEN** `my_pr_activity`・`reviews: 1`・`comments: 2` の 1 行が出て、指摘の本文はどの欄にも無い

#### Scenario: 上限
- **WHEN** 見回りの読みが 1 時間の上限に当たる
- **THEN** `kind: "wait"`・`retry_after_sec` の 1 行が出て、その秒数のあいだ GitHub に問い合わせない

### Requirement: 出来事の行に出すもの
出来事の行は readmodel の型を termsafe の JSON で書き、`summary` は yugao の決まった文に数と種類だけを差し込んで作る (MUST)。コメント・返事・下書き・提案の本文、頼みごとの一言、agent の申告、エラーの文、承認の鍵・署名・URL・トークン、MCP のクライアントの名前、手元のパスは出さない。GitHub から来た題・作成者・チームの名前は GitHub の行にだけ出し、termsafe を通して 1 行に畳み、題は 200 バイト、名前は 100 バイトまでに切る。
根拠: Issue #197 (external-tools の design.md 7.1)

#### Scenario: 制御文字の入った題
- **WHEN** 題に `ESC [2J` と改行を含む PR のレビューを頼まれる
- **THEN** `review_requested` の `title` にエスケープと改行が無く、`summary` に題が入らない

#### Scenario: 一言を出さない
- **WHEN** 人が一言「token は xxx」を添えて `@v` を頼む
- **THEN** `agent_request` の行のどの欄にも一言が無い
