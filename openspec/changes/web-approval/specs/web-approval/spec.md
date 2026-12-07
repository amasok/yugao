## ADDED Requirements

### Requirement: 手元のブラウザで承認する入口は設定で有効にしたときだけ動く
yugao は `yugao web` を持ち、`config.toml` の `[web_approval] enabled = true` があり、本人確認の鍵が 1 つ以上登録され、承認の鍵が今の確かめを通るときだけ、起動したリポジトリの承認待ちを出す手元の Web サーバーを起動する (MUST)。どれかが欠ければ何も待ち受けず、わけを出して終了コード 2 で終わる。既定は無効で、承認は TUI だけ。
根拠: 実装で書く (design.md 1 章、design-web.md 5 章)

#### Scenario: 既定では動かない
- **WHEN** `[web_approval]` のない設定で `yugao web` を動かす
- **THEN** どの port も待ち受けず、「設定で無効です」と出して終了コード 2 で終わる

#### Scenario: 鍵が登録されていない
- **WHEN** `enabled = true` で、本人確認の鍵を登録していない状態で `yugao web` を動かす
- **THEN** 待ち受けず、TUI の `W` で登録するよう案内する

### Requirement: 承認には毎回、本人確認 (WebAuthn のユーザーの確認) を求める
`yugao web` は、承認のたびに、サーバーが作った一度きりの challenge に対する WebAuthn の assertion を求め、challenge が 2 分以内で未使用・clientDataJSON の type が `webauthn.get` で origin がこのサーバーの origin とちょうど同じ・rpIdHash が `localhost` のもの・UP と UV の旗が立つ・登録した鍵の公開鍵で署名が合う・sign count が戻っていない、のすべてを満たすときだけ承認する (MUST)。保存したパスワード・トークン・鍵だけで承認できる口を作らない。challenge は成否によらず 1 回で使えなくなる。
根拠: 実装で書く (design.md 3.2)

#### Scenario: ほかの port のページで取った assertion
- **WHEN** 登録した鍵で、origin が `http://localhost:<別の port>` の clientDataJSON に署名した assertion を `finish` に送る
- **THEN** 何も承認せず、store の送り出しの行は増えない

#### Scenario: UV の旗のない assertion
- **WHEN** UP だけが立ち UV の立たない authenticatorData の assertion を送る
- **THEN** 何も承認しない

#### Scenario: 同じ assertion を 2 回送る
- **WHEN** 承認できた `finish` と同じ要求をもう一度送る
- **THEN** 2 回目は断られ、承認は 1 回分だけ

### Requirement: 選んだ承認を 1 回の本人確認でまとめて承認する
`yugao web` は、選んだ画面 (20 まで) をサーバーで作り直し、それぞれの承認の指紋の全体をサーバーで計算して challenge に混ぜ、1 回の assertion でまとめて承認する (MUST)。ブラウザから受け取るのは画面の id と assertion だけで、指紋・中身・書き手を受け取らない。承認は画面ごとのトランザクションで、指紋を作り直して challenge に入れた値と比べ、違えばその画面だけ承認せずにわけを返す。承認の直後に TUI と同じ送り出しを動かし、画面ごとの結果を返す。
根拠: 実装で書く (design.md 4 章)

#### Scenario: 2 つをまとめて承認する
- **WHEN** PR を出す画面と返信を送る画面を選び、ソフトウェアの鍵で 1 回署名して `finish` を送る
- **THEN** 2 つの承認の操作の行が `approved_by = user:web` で記録されて承認の鍵の署名が合い、偽の GitHub に push・PR の作成・返信が届く

#### Scenario: 署名の間に中身が変わる
- **WHEN** `begin` のあと `finish` の前に、エージェントが `draft_reply` で返信の本文を直す
- **THEN** 返信の画面は承認されず「中身が変わりました」と返り、ほかの選んだ画面は承認される

### Requirement: Web で承認できるのは、見せた中身がすべての画面だけ
`yugao web` は、画面の中身を `yugao approval show --json` の `screens[]` と同じ型と見せる範囲で出し、`hidden_items` がある・本文を切った・外した・項目やコミットや push のときに動くものを外した・リポジトリの中で決まった push のときに動くものがある・署名が合わずに保留になった操作を承認し直す、のどれかに当たる画面は選べなくして TUI へ案内する (MUST)。中身を開いていない画面は選べない。
根拠: 実装で書く (design.md 6 章、design-web.md 1 章)

#### Scenario: 渡していない下書きのある画面
- **WHEN** 渡していないスレッドへのユーザーの返信の下書きを含む返信の画面について `begin` を送る
- **THEN** その画面は外され「TUI で承認してください」と返り、challenge に入らない

### Requirement: 手元の Web サーバーはループバックだけで、ほかのページから使えない
`yugao web` (と TUI の鍵の登録のサーバー) は `127.0.0.1` と `::1` だけで待ち受け、`Host` がちょうど `localhost:<port>` でない要求・起動ごとの乱数のトークンから移した cookie のない要求を断り、状態を変える要求は `POST` で `Origin` が自分の origin・CSRF のトークンのヘッダー・`Content-Type: application/json` があるときだけ受け付ける (MUST)。CORS のヘッダーを出さず、CSP (`default-src 'none'; script-src 'self'` など) と `nosniff`・`no-store` を付け、ページは同梱の資源だけを使い、中身は文字として描く。何もしない 15 分で止まる。
根拠: 実装で書く (design.md 5 章、design-web.md 3 章)

#### Scenario: DNS rebinding
- **WHEN** cookie を持って、`Host: evil.example:<port>` の要求を送る
- **THEN** 421 で断られ、中身は返らない

#### Scenario: ほかのサイトからの承認
- **WHEN** `Origin: https://evil.example` で `approve/begin` を送る
- **THEN** 断られ、challenge は作られない

#### Scenario: トークンなし
- **WHEN** cookie もトークンもなしに `GET /api/screens` を送る
- **THEN** 403 で断られる

### Requirement: 本人確認の鍵は TUI で登録する
yugao は、本人確認の鍵の登録と消すことを TUI の `W` の画面からだけ行い、登録はブラウザで受け付けた鍵を TUI で利用者が `y` で確かめたときだけ `$XDG_CONFIG_HOME/yugao/web-credentials.json` (0600、リポジトリの外、承認の鍵の HMAC つき) に保存する (MUST)。1 回の登録の画面に 2 つ目の登録が来たら、どちらも保存しない。ファイルがシンボリックリンク・持ち主が違う・0600 でない・リポジトリの中・HMAC が合わないときは、Web の承認を起動しない。CLI と MCP には登録の口を作らない。
根拠: 実装で書く (design.md 3.1、design-web.md 4 章)

#### Scenario: 利用者が確かめない
- **WHEN** ブラウザで鍵を登録し、TUI で `n` を押す
- **THEN** `web-credentials.json` は変わらない

#### Scenario: 2 つの登録が来る
- **WHEN** 1 回の登録の画面に、2 つの鍵の登録が続けて届く
- **THEN** どちらも保存せず、「誰かが先に登録した疑い」と出す

#### Scenario: 書き換えた鍵のファイル
- **WHEN** `web-credentials.json` に公開鍵を書き足して HMAC を直さず、`yugao web` を動かす
- **THEN** 待ち受けずに、鍵のファイルが合わないと出す
