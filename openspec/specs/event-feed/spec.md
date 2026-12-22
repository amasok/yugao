# event-feed Specification

## Purpose

store に書いた出来事 (と GitHub の新着) を、`yugao events` の JSONL と MCP の `list_events` で、カーソル付きで外のツールに渡す。本文・トークン・手元のパスは出さず、読むだけで store に書かない。

## Requirements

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

### Requirement: 出来事をカーソルで読む
`yugao events --jsonl` は今のカーソルを `kind: "cursor"` の 1 行で出して終わり、`--since <カーソル>` を付けるとそのカーソルより後の出来事を 1 行ずつ出して終わる (MUST)。範囲は `approval list` と同じで、store を読むだけで開き、何も書かない。カーソルは store ごとに `scope` の鍵・epoch・番号を持ち、時刻を使わない。最後に GitHub の部分 (`gh.<16 進 12 字>`) を 1 つ持てて、`--since` はそれを捨てる。行は store ごとに番号の順を崩さずに合わせる。`--jsonl` が無い、またはカーソルの形が違うときは、何も読まずに終了コード 2 で終わる。
根拠: Issue #197 (external-tools の design.md 3.1〜3.3)・#215

#### Scenario: 初めて呼ぶ
- **WHEN** 出来事が 50 行ある store で `yugao events --jsonl` を実行する
- **THEN** `kind: "cursor"` の 1 行だけが出る

#### Scenario: 同じ秒の出来事を取りこぼさない
- **WHEN** 同じ秒に 2 つの承認が送られ、1 つ目のあとに読んだカーソルで `--since` を付けて読む
- **THEN** 2 つ目の `approval_sent` だけが出る

#### Scenario: 2 つのリポジトリ
- **WHEN** リポジトリの外で、acme/api と acme/web の両方に出来事が増えたあと、前のカーソルで読む
- **THEN** 両方の出来事が出て、最後の行の `cursor` で読み直すと何も出ない

#### Scenario: 時計が戻る
- **WHEN** 同じ store で seq 11 の `at` が seq 10 より前になり、MCP で `limit: 1` で読む
- **THEN** seq 10 の行が先に返る

#### Scenario: MCP のカーソルを CLI に渡す
- **WHEN** `list_events` の `reviews: true` が返した `cursor` (`_gh.<id>` で終わる) を `yugao events --since` に渡す
- **THEN** 形の誤りにならず、そのカーソルより後の store の出来事が出て、出るカーソルに `gh` の部分が無い

### Requirement: カーソルの続き方
store を作り直したとき・間の行が消えていたとき・写しから戻したときは、カーソル付きの `kind: "gap"` の行を出してから、読める所から出す (MUST)。カーソルに無い store は今の終わりから読み、一時的に読めない store の位置はそのまま運び、登録から消えた store だけを外す。一度だけの読みの終わりに、カーソルが渡されたものから変わっていれば `kind: "cursor"` の行を出す。
根拠: Issue #197 (external-tools の design.md 3.3)

#### Scenario: store を作り直した
- **WHEN** acme/api の store を消して作り直し、新しい store に出来事が 2 つ増えてから、前のカーソルで読む
- **THEN** acme/api の `gap` の行 (カーソル付き) が出てから、新しい store の 2 つが出る

#### Scenario: あとで登録したリポジトリ
- **WHEN** acme/web を登録したあと、出来事の無いまま前のカーソルで読み、最後に出た行のカーソルを残し、そのあと acme/web にだけ出来事が増えてから、残したカーソルで読む
- **THEN** 1 回目は `kind: "cursor"` の 1 行だけが出て、2 回目に acme/web の出来事が出る

### Requirement: 出し続ける
`yugao events --follow --jsonl` は、各 store の `data_version` を 1 秒ごとに見て (store のファイルが入れ替わったか版が変わったら開き直す)、増えた出来事を出し続け、SIGINT・SIGTERM・出力先が閉じたときに終了コード 0 で終わる (MUST)。行ごとに書き出す。
根拠: Issue #197 (external-tools の design.md 3.4)

#### Scenario: store を作り直したあとも出し続ける
- **WHEN** `--follow` の間に acme/api の store を作り直し、新しい store に出来事が増える
- **THEN** acme/api の `gap` の行のあとに、新しい store の出来事が出る

#### Scenario: 頼みごとを tail する
- **WHEN** `yugao events --follow --jsonl` を動かしたまま、人が TUI で `@r` を頼む
- **THEN** 2 秒以内に `kind: "agent_request"` の行が出て、`request` の id・`request_kind: "reply"`・対象の数があり、一言は含まれない

### Requirement: GitHub の新着を見回る
`--follow --reviews` のときだけ、`status --reviews` と同じ読みと上限で、`--interval` (既定 5 分、2〜60 分) ごとに GitHub を読み、最初の読みを基準にして、それまでに見た一覧と比べて `review_requested`・`pr_opened`・`my_pr_activity` の行を出す (MUST)。`my_pr_activity` はレビューとコメントの増えた数だけで、中身を出さない。GitHub の行は 1 行ごとのカーソルを持たず、store にも残さない。`--follow` なしの `--reviews` は終了コード 2 で断る。
根拠: Issue #197 (external-tools の design-reviews.md)・#215

#### Scenario: 基準のあとに頼まれた
- **WHEN** `--follow --reviews` を始め、2 回目の読みまでに bob の PR acme/web#318 のレビューを自分に頼まれる
- **THEN** 1 回目の読みでは GitHub の行が出ず、2 回目の読みで `review_requested`・`repo: "acme/web"`・`number: 318`・`to: "me"` の 1 行が出る

#### Scenario: 自分の PR に指摘
- **WHEN** 自分の PR acme/api#61 にレビュー 1 つとコメント 2 つが付く
- **THEN** `my_pr_activity`・`reviews: 1`・`comments: 2` の 1 行が出て、指摘の本文はどの欄にも無い

### Requirement: 見回りの上限と一部だけ読めた回
見回りの読みは、同じ範囲は 60 秒に 1 回・エージェントの読みと合わせて 1 時間 30 回の上限に数え、見回りが 1 時間に使う問い合わせが上限の半分を越えるときは、越えない間隔まで延ばし、`kind: "interval"` と `interval_sec`・`requested_sec` の 1 行を出す (MUST。間隔が変わったときだけ出し直す)。上限に当たったときは `kind: "wait"` と `retry_after_sec` の 1 行を出して、その秒数を待つ。一部だけ読めた回 (owner を切った・検索が失敗した・100 件に入りきらなかった) は、読めなかった範囲の前の一覧を持ち越し、戻ってきた PR を出し直さない。
根拠: Issue #197 (external-tools の design-reviews.md)

#### Scenario: 一部だけ読めた回のあと
- **WHEN** 2 回目の読みで acme/web の owner の検索が失敗し、3 回目で読める (その間に acme/web の PR は増えていない)
- **THEN** 3 回目に acme/web の `review_requested`・`pr_opened` は出ない

#### Scenario: 間隔を延ばす
- **WHEN** リポジトリ 1 つ・owner 1 つの登録で、`--interval` を付けずに `--follow --reviews` を始める
- **THEN** `kind: "interval"`・`interval_sec: 720`・`requested_sec: 300` の 1 行が出て、1 時間の問い合わせが 15 回を越えない

#### Scenario: 上限
- **WHEN** 見回りの読みが 1 時間の上限に当たる
- **THEN** `kind: "wait"`・`retry_after_sec` の 1 行が出て、その秒数のあいだ GitHub に問い合わせない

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

### Requirement: MCP で GitHub の新着をカーソルで読む
`list_events` は `reviews: true` のとき、1 回の呼び出しで始めに 1 度だけ、同じ `repo` の `get_status` の `reviews: true` と同じ読みと上限で GitHub を読み、カーソルの GitHub の部分 (`_gh.<16 進 12 字>`) が指す前回の一覧 (基準) と比べて、CLI の `events --follow --reviews` と同じ形の新着の行を store の行より先に返す (MUST)。比べたあとの一覧は新しい `id` で足し、返す `cursor` と store の行の `cursor` にその `id` を付ける。GitHub の行に 1 行ごとのカーソルは付けず、store には何も書かない。
根拠: Issue #215 (hub-feed の design.md 2.1〜2.4)

#### Scenario: 基準のあとに頼まれた
- **WHEN** hub が `list_events` を `reviews: true`・`since` なしで呼び、返った `cursor` を残し、そのあと bob の PR acme/web#318 のレビューを自分に頼まれ、61 秒後に残した `cursor` で呼ぶ
- **THEN** 1 回目は `kind: "gap"`・`github: true` の 1 行だけ、2 回目は `review_requested`・`repo: "acme/web"`・`number: 318`・`to: "me"` の 1 行が返り、返った `cursor` の GitHub の部分は 1 回目と違う

### Requirement: GitHub の基準はサーバーのメモリに持つ
`list_events` の基準は MCP サーバーのメモリにだけ、範囲 (`repo`) ごとに 4 つまで持ち、5 つ目で一番古いものを捨てる (MUST)。使った基準も捨てずに残す。基準が無いとき (GitHub の部分が無い・知らない `id`・別の範囲の `id`・起動し直した) は、読んだものを基準にして、新着を出さずに `kind: "gap"`・`github: true`・`retry_after_sec` (一覧を取り直せるまで) の 1 行を出す。
根拠: Issue #215 (hub-feed の design.md 2.3)

#### Scenario: 同じカーソルで呼び直す
- **WHEN** 新着を受け取れなかった hub が、61 秒後に前の `cursor` でもう 1 度呼ぶ
- **THEN** 同じ `review_requested` の行がもう 1 度返る

#### Scenario: 起動し直したサーバー
- **WHEN** MCP サーバーを起動し直したあと、前のサーバーが返した `cursor` で `reviews: true` を呼ぶ
- **THEN** GitHub の新着の行は無く、`gap`・`github: true` の 1 行と、カーソルより後の store の出来事が返る

#### Scenario: 4 つを越えた基準
- **WHEN** 同じ範囲で、基準の無いカーソルから 5 回続けて (間隔を空けて) 呼び、1 回目に返った `cursor` で 6 回目を呼ぶ
- **THEN** 6 回目は `gap`・`github: true` の行になる

### Requirement: GitHub を読めなかった回と待つ間
`list_events` の `reviews: true` は、上限で読まなかったときは `kind: "wait"` と `retry_after_sec`、ほかの理由で読めなかったときは `kind: "unavailable"` と `reason` (`unavailable`・`failed`) の 1 行を出し、基準とカーソルの GitHub の部分を変えず、store の行はそのまま返す (MUST)。`wait_sec` の間は store の出来事だけを待ち、GitHub を読み直さない。新着か `gap` の行があれば待たない。
根拠: Issue #215 (hub-feed の design.md 2.1・2.4)

#### Scenario: 上限
- **WHEN** 前の読みから 60 秒たたないうちに `reviews: true`・`wait_sec: 0` で呼び、その間に store に `approval_sent` が 1 つ増えていた
- **THEN** `kind: "wait"`・`retry_after_sec` の 1 行と `approval_sent` の行が返り、偽の GitHub には問い合わせが届かず、返った `cursor` の GitHub の部分は渡したものと同じ

#### Scenario: 登録の無いリポジトリ
- **WHEN** 登録していないリポジトリの MCP サーバーで `reviews: true` を呼ぶ
- **THEN** `kind: "unavailable"`・`reason: "unavailable"` の 1 行が返り、わけの文はどの欄にも無く、偽の GitHub に問い合わせが届かない

#### Scenario: 待つ間に GitHub を読み直さない
- **WHEN** `reviews: true`・`wait_sec: 300` で呼び、新着が無く、120 秒後に store に出来事が 1 つ増える
- **THEN** その出来事が返るまでに、偽の GitHub への問い合わせは 1 回の読みの分だけ

### Requirement: GitHub の行は切らない
`list_events` の `limit` と 512 KiB の切り詰めは store の行だけに効き、GitHub の行は切らない (MUST)。`reviews` を省いた `list_events` は、`since` の GitHub の部分を返す `cursor` にそのまま運ぶ。
根拠: Issue #215 (hub-feed の design.md 2.2・2.4)

#### Scenario: limit が 1
- **WHEN** 新着が 3 つあり store に出来事が 2 つある状態で、`reviews: true`・`limit: 1` で呼ぶ
- **THEN** GitHub の 3 行と store の 1 行が返り、`more: true`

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

### Requirement: 出来事の行にレーンを出す
`yugao events --jsonl` と `list_events` の行は、その変更に読んだ時点でレーン (`changes.lane`) があれば `lane` として出さなければならない (MUST)。表 `events` は変えず、読むときに変更の今のレーンを引く (付け直すと前の行も新しい値で出る。`refs` と同じ)。形の違う値は出さず、`summary` には入れない。行のレーンは照合の鍵で、受け手は指示として読まない。
根拠: Issue #250 (agent-watch の design.md 14 章、決めること Q12)

#### Scenario: 頼みごとの行のレーン
- **WHEN** レーン `prj-a` の変更に人が `@` で頼み、`yugao events --jsonl` を読む
- **THEN** `kind: "agent_request"` の行に `"lane":"prj-a"` があり、一言は無い

#### Scenario: レーンの付いた TUI で頼む
- **WHEN** レーンの無い変更に、`yugao tui --lane prj-b` の TUI で人が頼む
- **THEN** 変更のレーンが `prj-b` になり、その `agent_request` の行も `"lane":"prj-b"`

#### Scenario: レーンの無い変更
- **WHEN** レーンの無い変更が承認待ちになる
- **THEN** `approval_queued` の行に `lane` は無い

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
- **THEN** `plan_accepted` の行が 1 つ出て、`list_threads` (`state: "all"`) の、記録の `thread` のスレッドの `plan` は人の書いた文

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

### Requirement: merge で閉じた変更の出来事
変更が merge で閉じたとき (yugao の merge の承認で送れたときと、取り込みで yugao の外の merge を知ったとき)、store に `kind = 'merged'` の出来事を 1 行書く (MUST)。行には変更の id と時刻と、yugao の merge なら `approval = 'merge_pr'` を持ち、片付けの結果・手元のパス・PR の題は持たない。`yugao events` と `list_events` は今の行と同じ形で出す。
根拠: pr-followup の design-merge.md 6 章 (#258)

#### Scenario: yugao の merge
- **WHEN** merge の承認を送り、GitHub で merge できた
- **THEN** `kind: "merged"`・`approval: "merge_pr"` の行が 1 つ出て、パスの欄は無い

#### Scenario: 外の merge
- **WHEN** ブラウザで merge された PR を取り込む
- **THEN** 変更が閉じ、`kind: "merged"` の行が `approval` なしで 1 つ出る

#### Scenario: 作り直しで行とカーソルが残る
- **WHEN** 今の最後の版の store (出来事が 5 行) をこの変更の版に上げる
- **THEN** 5 行の seq と中身が変わらず、上げる前のカーソルで続きが読める
