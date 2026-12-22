## ADDED Requirements

### Requirement: 題と本文のスレッドを読む
`list_threads` と `yugao thread list`・`thread show` は、題か本文を指すスレッドに `about` (`part`・`start_line`・`line`・`changed`・`quote`) を付けて返す (MUST)。スレッドを 1 件だけ読むときは、同じ読みで取った今の `title`・`body` とその指紋 `base`、書き換え案の `new_title`・`new_body` も付ける。一覧では題と本文と案の文を省き、`plan.rewrite` に、変える欄と、もとの本文が変わったか (`stale`) だけを付ける。
根拠: body-threads の design.md 5 章 (#253)

#### Scenario: 1 件だけ読む
- **WHEN** 本文の 3 行目を指すスレッドを `thread` に渡して `list_threads` を呼ぶ
- **THEN** `about.part` が `body`、`about.line` が 3 で、今の題・本文と `base` が付いている

#### Scenario: 一覧では文を省く
- **WHEN** 60,000 バイトの本文に 20 のスレッドがある変更で、`thread` を付けずに `list_threads` を呼ぶ
- **THEN** 20 件が返り、どれにも本文の全文は無い

### Requirement: 書き換え案を置く
`draft_reply` (CLI の `yugao thread draft-reply`) は、題・本文のスレッドに、`new_title`・`new_body` の片方か両方 (全文) と、説明 `plan`・もとの指紋 `base` で書き換え案を置き、題も本文も変えない (MUST)。`base` が今の題と本文と違う・今と同じ文・制御文字か向きを変える文字がある・上限 (題 256 字、本文 65,000 バイト) を超える・PR のあとで書き換えの案が GitHub の変更で古い・書き換えを送っているときは断る。題・本文のスレッドに説明だけの案は置けず、ほかのスレッドに題・本文は置けない。解決したスレッドには置けず、人が開き直せば、受け入れたあとでも次の版を置ける。
根拠: body-threads の design.md 4 章 (#253)

#### Scenario: 案を置く
- **WHEN** 本文のスレッドに、読んだ `base` と `new_body`・`plan` を付けて `draft_reply` を呼ぶ
- **THEN** 書き換え案 v1 が受け入れ待ちになり、変更の本文は変わらない

#### Scenario: 古い本文をもとにした案
- **WHEN** agent がスレッドを読んだあとに人が本文を直し、agent が前の `base` で案を置く
- **THEN** 本文が変わったと断られ、案は置かれない

#### Scenario: 受け入れたあとの次の版
- **WHEN** 書き換え案 v1 を受け入れた人が続きを書いてスレッドを開き直し、agent が新しい `base` で案を置く
- **THEN** 書き換え案 v2 が受け入れ待ちになり、v1 の文は前の版として残る

### Requirement: 話している間は題と本文を直に書き換えない
`update_description` と `yugao review describe` (`discard` も) は、変更の題か本文に未解決のスレッドがある間、エージェントからの呼び出しを、`draft_reply` で書き換え案を置く案内を付けて断る (MUST)。スレッドがすべて解決すれば、前と同じに動く。人の書き換えは断らない。
根拠: body-threads の design.md 1 章の Q4 (#253)

#### Scenario: 未解決の間は断る
- **WHEN** 本文に未解決のスレッドがある変更で、エージェントが `update_description` に本文を渡す
- **THEN** 断られて本文は変わらず、エラーが `draft_reply` を案内する

#### Scenario: 解決したあと
- **WHEN** 人がそのスレッドを解決したあと、エージェントが `update_description` に本文を渡す
- **THEN** PR の前の変更なら本文が書き換わる

## MODIFIED Requirements

### Requirement: PR を出した後の題と本文は案として置く
MCP の `update_description` と CLI の `review describe` は、PR を出した後の自分の変更では、GitHub に何も送らずに題と本文の書き換えの案を置く (MUST)。渡した欄だけを案に入れ、渡さない欄は GitHub のままにする。`discard: true` (CLI は `--discard`) で案を消す。案には書き手 (`agent:mcp:<名前>`・`agent:cli`・`user:tui`) を store の列で持ち、本文の中の文からは決めない。ユーザーが書いた案はエージェントが置き換えも消しもできない。ほかの人の PR・閉じた変更・まだ題と本文を取り込んでいない PR・書き換えを送っている間は断る。題か本文に未解決のスレッドがある間も、エージェントには断る。題と本文に端末の制御文字や向きを変える文字があれば断る。どちらの入り口にも、案を承認する口はない。
根拠: 実装で書く (pr-edit の design.md 3 章、design-ui.md 5・6 章)、#253

#### Scenario: CLI で末尾に 1 行足す
- **WHEN** PR を出した後の自分の変更で、`yugao review show --json` の `pr.body` の末尾に 1 行足したものを `yugao review describe --body-file -` に渡す
- **THEN** 終了コード 0 で、偽の GitHub には何も届かず、`yugao approval show --json` の `edit_pr` の画面の `sends[0].author` が `agent:cli`、`author_kind` が `agent` になる

#### Scenario: ほかの人の PR では断る
- **WHEN** ほかの人の PR の変更で `yugao review describe --body x` を動かす
- **THEN** 終了コードが 0 でなく、案は置かれない

#### Scenario: ユーザーの案は置き換えられない
- **WHEN** ユーザーが TUI の書き換えの画面で `e` で案を直したあと、エージェントが `update_description` に別の本文を渡す
- **THEN** 断られ、案はユーザーのままになる

### Requirement: 対応案を置く
`draft_reply` (CLI の `yugao thread draft-reply <thread> --plan-file P`) は `plan` (1 バイト〜16 KiB) を受け、スレッドの対応案 (直し方の方針、GitHub に送らない) を置くか、受け入れ待ちの自分の対応案を書き直す (MUST)。`body` と `plan` のどちらかが要り、両方なら 1 つのトランザクションで置く。見えない文字 (空白・制御文字・幅 0 や向きを変える文字など) だけの返信案と対応案は、空として断る。返信の下書きを置けないスレッドでも対応案は置ける (題・本文のスレッドだけは「書き換え案を置く」に従う)。人が受け入れた対応案は書き換えられない。`list_drafts`・`list_threads` は対応案を種類 `plan` で、版の番号と一緒に返す。
根拠: review-layout の design-thread.md 4 章 (#248)、#253

#### Scenario: 返信案と対応案を一度に
- **WHEN** agent が GitHub のスレッドに `body` と `plan` を付けて `draft_reply` を呼び、`list_drafts` を呼ぶ
- **THEN** そのスレッドの `thread_reply` と `plan` の 2 つの受け入れ待ちの案が返る

#### Scenario: 受け入れた対応案
- **WHEN** 人が受け入れた対応案のスレッドに、agent が `plan` を付けて `draft_reply` を呼ぶ
- **THEN** 「受け入れた案は書き換えられません」で断り、文は変わらない

#### Scenario: どちらも無い
- **WHEN** agent が `body` も `plan` も付けずに `draft_reply` を呼ぶ
- **THEN** 引数のエラーで断り、何も書かない

#### Scenario: 題・本文のスレッドに説明だけ
- **WHEN** agent が本文のスレッドに `plan` だけを付けて `draft_reply` を呼ぶ
- **THEN** 引数のエラーで断り、何も書かない
