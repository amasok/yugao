# web-approval Specification

## Purpose

利用者が手元のブラウザ (`yugao web`) で、TUI と同じ確認の画面を見て、TUI の `W` で登録した passkey の本人確認 (WebAuthn、UV つき) をしたときだけ、書き手 `user:web` として承認する。サーバーは手元のループバックだけで待ち、エージェントは登録も承認もできない。

## Requirements

### Requirement: 手元のブラウザで承認する入口は設定で有効にしたときだけ動く
yugao は `yugao web` を持ち、`config.toml` の `[web_approval] enabled = true` があり、本人確認の鍵が 1 つ以上登録され、承認の鍵が今の確かめを通るときだけ、手元の Web サーバーを起動する (MUST)。リポジトリの中では起動したリポジトリの承認待ちを、リポジトリの外では全体の登録のリポジトリの承認待ちを出す。リポジトリの外では、承認の鍵が登録したすべてのリポジトリの外にあることも求める。ほかの横断の `yugao web` が動いていれば、新しく待ち受けずにそれを開く (Windows では断る)。条件が欠ければ何も待ち受けず、わけを出して終了コード 2 で終わる。既定は無効で、承認は TUI だけ。
根拠: 実装で書く (web-approval の design.md 1 章、web-anywhere の design.md 2 章)

#### Scenario: 既定では動かない
- **WHEN** `[web_approval]` のない設定で `yugao web` を動かす
- **THEN** どの port も待ち受けず、「設定で無効です」と出して終了コード 2 で終わる

#### Scenario: 鍵が登録されていない
- **WHEN** `enabled = true` で、本人確認の鍵を登録していない状態で `yugao web` を動かす
- **THEN** 待ち受けず、TUI の `W` で登録するよう案内する

#### Scenario: 横断の web が動いている
- **WHEN** 横断の `yugao web` が動いている状態で、リポジトリの外で `yugao web --print-url` をもう一度動かす
- **THEN** 新しい port は待ち受けず、動いている web の port の URL を 1 行出して終了コード 0 で終わる

#### Scenario: 承認の鍵が登録したリポジトリの中にある
- **WHEN** `XDG_CONFIG_HOME` を登録したリポジトリの作業ツリーの中に向け、リポジトリの外で `yugao web` を動かす
- **THEN** 待ち受けず、承認の鍵の置き場所が使えないと出して終了コード 2 で終わる

### Requirement: 承認には毎回、本人確認 (WebAuthn のユーザーの確認) を求める
`yugao web` は、承認のたびに、サーバーが作った一度きりの challenge に対する WebAuthn の assertion を求め、challenge が 2 分以内で未使用・clientDataJSON の type が `webauthn.get` で origin がこのサーバーの origin とちょうど同じ・rpIdHash が `localhost` のもの・UP と UV の旗が立つ・確かめのときにファイルから読み直した登録の鍵の公開鍵で署名が合う・sign count が保存した値より大きいか両方 0、のすべてを満たすときだけ承認する (MUST)。保存したパスワード・トークン・鍵だけで承認できる口を作らない。challenge は成否によらず 1 回で使えなくなる。
根拠: 実装で書く (design.md 3.2)

#### Scenario: ほかの port のページで取った assertion
- **WHEN** 登録した鍵で、origin が `http://localhost:<別の port>` の clientDataJSON に署名した assertion を `finish` に送る
- **THEN** 何も承認せず、store の送り出しの行は増えない

#### Scenario: UV の旗のない assertion
- **WHEN** UP だけが立ち UV の立たない authenticatorData の assertion を送る
- **THEN** 何も承認しない

#### Scenario: 動いている間に消した鍵
- **WHEN** `yugao web` を動かしたまま TUI で鍵を消し、その鍵で署名した assertion を送る
- **THEN** 何も承認せず、`web-credentials.json` に消した鍵は戻らない

#### Scenario: 同じ assertion を 2 回送る
- **WHEN** 承認できた `finish` と同じ要求をもう一度送る
- **THEN** 2 回目は断られ、承認は 1 回分だけ

### Requirement: 選んだ承認を 1 回の本人確認でまとめて承認する
`yugao web` は、選んだ画面 (20 まで、1 つの変更から 1 画面) をサーバーで作り直し、承認の指紋の全体・出した中身・最後の承認が一覧で見せたときと同じものだけを、指紋をサーバーで混ぜた challenge で 1 回の assertion でまとめて承認する (MUST)。承認のときにブラウザから受け取るのは画面の id と assertion だけで、指紋・中身・書き手を受け取らない。選びは「Web の確認の画面で選びを変える」でサーバーが画面ごとに持つものを使い、作り直した画面にも同じ選びを当てる。承認の口は challenge の元を計算し直して確かめた challenge と比べ、画面が challenge に入っていて、トランザクションの中で作り直した指紋が同じときだけ承認する。承認は画面ごとで、違う画面だけ承認せずにわけを返す。承認の直後に TUI と同じ送り出しを動かし、画面ごとの結果を返す。
根拠: 実装で書く (design.md 4 章、review-proposal-web-picks の design-web.md 3 章)

#### Scenario: 2 つをまとめて承認する
- **WHEN** PR を出す画面と返信を送る画面を選び、ソフトウェアの鍵で 1 回署名して `finish` を送る
- **THEN** 2 つの承認の操作の行が `approved_by = user:web` で記録されて承認の鍵の署名が合い、偽の GitHub に push・PR の作成・返信が届く

#### Scenario: 一覧を見たあとに CI だけが変わる
- **WHEN** merge の画面を一覧で見たあと、CI の状態だけが変わってから `begin` を送る
- **THEN** その画面は外され「中身が変わりました」と返り、challenge に入らない

#### Scenario: 署名の間に中身が変わる
- **WHEN** `begin` のあと `finish` の前に、エージェントが `draft_reply` で返信の本文を直す
- **THEN** 返信の画面は承認されず「中身が変わりました」と返り、ほかの選んだ画面は承認される

### Requirement: Web で承認できるのは、見せた中身がすべての画面だけ
`yugao web` は、画面の中身を `yugao approval show --json` の `screens[]` と同じ型と見せる範囲に、承認の判断に要る GitHub の段の欄 (head・base・merge の判定・CI・mergeable・見せていない返信・注意) を足して出し、`hidden_items` がある・本文を切った・外した・項目やコミットや push のときに動くものを外した・リポジトリの中で決まった push のときに動くものがある・署名が合わずに保留になった操作を承認し直す・GitHub の段を作れない、のどれかに当たる画面は選べなくして TUI へ案内する (MUST)。
根拠: 実装で書く (design.md 6 章、design-web.md 1 章)

#### Scenario: 渡していない下書きのある画面
- **WHEN** 渡していないスレッドへのユーザーの返信の下書きを含む返信の画面について `begin` を送る
- **THEN** その画面は外され「TUI で承認してください」と返り、challenge に入らない

### Requirement: 手元の Web サーバーはループバックだけで、ほかのページから使えない
`yugao web` (と TUI の鍵の登録のサーバー) は `127.0.0.1` と `::1` だけで待ち受け、`Host` がちょうど `localhost:<port>` でない要求・一度きりのトークンから移した cookie (名前に port を入れる) のない要求を断り、状態を変える要求は `POST` で `Origin` が自分の origin・CSRF のトークンのヘッダー・`Content-Type: application/json` があるときだけ受け付ける (MUST)。CORS のヘッダーを出さず、CSP と `nosniff`・`no-store`・`no-referrer` を付け、ページは同梱の資源だけを使い、中身は文字として描く。何もしない 15 分で止まる。一度きりのトークンの決まりは「一度きりのトークン」に書く。
根拠: 実装で書く (web-approval の design.md 5 章、web-anywhere の design-open.md 3 章)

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
yugao は、本人確認の鍵の登録と消すことを TUI の `W` の画面からだけ行い、登録はブラウザで受け付けた鍵を TUI で利用者が `y` で確かめたときだけ `$XDG_CONFIG_HOME/yugao/web-credentials.json` (0600、リポジトリの外、承認の鍵の HMAC つき) に保存する (MUST)。1 回の登録の画面に 2 つ目の登録・トークンの 2 回目・cookie や CSRF の合わない要求が来たら保存しない。登録では、新しい鍵での UV つきの署名をもう 1 回確かめる。ファイルがシンボリックリンク・持ち主が違う・0600 でない・リポジトリの中・HMAC が合わないときは、Web の承認を起動しない。CLI と MCP には登録の口を作らない。
根拠: 実装で書く (design.md 3.1、design-web.md 4 章)

#### Scenario: 利用者が確かめない
- **WHEN** ブラウザで鍵を登録し、TUI で `n` を押す
- **THEN** `web-credentials.json` は変わらない

#### Scenario: 2 つの登録が来る
- **WHEN** 1 回の登録の画面に、2 つの鍵の登録が続けて届く
- **THEN** どちらも保存せず、「登録の画面に割り込みがありました」と出す

#### Scenario: 書き換えた鍵のファイル
- **WHEN** `web-credentials.json` に公開鍵を書き足して HMAC を直さず、`yugao web` を動かす
- **THEN** 待ち受けずに、鍵のファイルが合わないと出す

### Requirement: リポジトリをまたぐ承認の challenge と記録
横断の `yugao web` は、リポジトリをまたいで選んだ画面を 1 回の assertion で承認する (MUST)。challenge は、リポジトリごとの部分 (部分の乱数・`scope`・項目) の SHA-256 を並べた全体の SHA-256 とする。各リポジトリの承認の口は、自分の部分が署名した全体に入り、store の送り先が部分の `scope` と同じときだけ承認する。sign count は 1 回の assertion で 1 回だけ上げる。各 store には自分の部分の全文と全体 (ほかの部分はハッシュだけ) を `user:web` の記録として残す。送り出しは承認したリポジトリごとに動かす。
根拠: 実装で書く (web-anywhere の design.md 7 章)

#### Scenario: 2 つのリポジトリを 1 回で承認する
- **WHEN** 横断の `yugao web` で `acme/api` の PR を出す画面と `acme/web` のレビューを送る画面を選び、1 回署名して `finish` を送る
- **THEN** それぞれの store に `approved_by = user:web` の操作と `web_approvals` が入り、偽の GitHub に両方が届き、鍵の sign count は 1 回だけ上がる

#### Scenario: 記録にほかのリポジトリを残さない
- **WHEN** 上の承認のあと、`acme/api` の store の `web_approvals.challenge_input` を読む
- **THEN** `acme/web` の名前とその change の id は入っておらず、自分の部分の SHA-256 が全体の並びにあり、全体の SHA-256 が clientDataJSON の challenge と同じ

#### Scenario: 署名の間に片方のリポジトリの中身が変わる
- **WHEN** 2 つのリポジトリの画面で `begin` のあと `finish` の前に、エージェントが片方のリポジトリで `draft_reply` で返信の本文を直す
- **THEN** その返信の画面は承認されず「中身が変わりました」と返り、もう片方のリポジトリの画面は承認される

#### Scenario: ほかのリポジトリの部分を使う
- **WHEN** `acme/api` の部分にだけ入った項目の証明で、`acme/web` の画面の承認を試みる
- **THEN** 承認されず、`acme/web` の store の送り出しの行は増えない

### Requirement: 一度きりのトークン
`yugao web` のトークンは、起動のもの (`/` 用、1 回) と、ソケットで頼まれたもの (60 秒・1 回・1 つのパス) とし、どれも引いた時点で使えなくなり、ファイルとログに書かない (MUST)。トークンを使った要求には今の cookie を付け、トークンに結んだパスへ 303 で移す (要求の文字列から移す先を作らない)。
根拠: 実装で書く (web-anywhere の design-open.md 3 章)

#### Scenario: 期限を過ぎたトークン
- **WHEN** ソケットで頼んだトークンを、61 秒たってから使う
- **THEN** 403 で断られ、cookie は付かない

#### Scenario: ほかのパスでトークンを使う
- **WHEN** `/c/acme%2Fapi/c_1` のトークンを `/c/acme%2Fweb/c_2?t=` で使い、続けて正しいパスで使う
- **THEN** どちらも 403 で断られる

### Requirement: リポジトリの外の yugao web は登録したリポジトリを段に分けて出す
リポジトリの外で起動した `yugao web` は、全体の登録のリポジトリを `scope` (spec `repo-scope`) ごとの段に分けて出し、起動のときと閉じた段では store を読むだけにして、git を動かさず・store を作らず・移さず・`web.lock` を取らない (MUST)。利用者が段を開いたとき (と直リンクで来たとき) だけ、そのリポジトリの store をこのビルドの版のときに移さずに開き、`web.lock` を取り、送り先が `scope` と同じことを確かめて確認の画面を作る。同時に開けるのは 20 リポジトリまで。bare の形の登録・重なった `scope`・送り先が違う・版が違う・ほかの `yugao web` が開いているリポジトリの段は開かず、わけを出す。開いた 1 つの store の版が変わったら、その段だけを外し、サーバーは止めない。
根拠: 実装で書く (web-anywhere の design.md 2〜5 章)

#### Scenario: 起動では git を動かさない
- **WHEN** 承認待ちのある 2 つのリポジトリを登録し、リポジトリの外で `yugao web` を起動して一覧を読む
- **THEN** 2 つの段と件数が出て、git は動かず、どちらの `web.lock` も取られていない

#### Scenario: 版が変わった段だけ外れる
- **WHEN** 2 つの段を開いたあと、片方の store の版を変える
- **THEN** その段は「store の版が違います」になり、もう片方の段の画面は承認でき、サーバーは動き続ける

#### Scenario: bare の登録
- **WHEN** bare の形で登録したリポジトリに承認待ちがある状態で、その段を開こうとする
- **THEN** 開かれず「TUI で開いてください」と出る

### Requirement: 同じリポジトリを 2 つの yugao web が扱わない
yugao は、1 つのリポジトリを同時に扱う `yugao web` を 1 つに限り、後から来た方が断る (MUST)。横断の `yugao web` は開いた段のリポジトリの `web.lock` を持ち、取れない段は「ほかの yugao web が開いています」にしてサーバーは動き続ける。リポジトリの中の `yugao web` は、横断の `yugao web` が開いているリポジトリでは起動を断る。横断の `yugao web` はソケットと同じフォルダのロックで 1 つに限る。
根拠: 実装で書く (web-anywhere の design.md 4 章)

#### Scenario: 中の web が後から来る
- **WHEN** 横断の `yugao web` で `acme/api` の段を開いたあと、`acme/api` の中で `yugao web` を起動する
- **THEN** 中の `yugao web` は待ち受けずに終了コード 2 で終わる

#### Scenario: 横断の web が後から段を開く
- **WHEN** `acme/api` の中で `yugao web` を動かしたまま、横断の `yugao web` で `acme/api` の段を開く
- **THEN** その段は「ほかの yugao web が開いています」になり、`acme/web` の段は開ける

### Requirement: 直リンクで承認の画面を開く
`yugao web open [--print-url] <scope>:<change> | <web_path>` は、動いている横断の `yugao web` に UNIX ソケットで頼み、web のプロセスが一度きりのトークンつきの `http://localhost:<port><web_path>?t=<トークン>` をブラウザで開く (MUST)。動いていなければ横断の `yugao web` を裏で起こしてから頼み、起こした web が起動を断ればそのわけを出して終了コード 2 で終わる。`--print-url` ではブラウザを開かず、標準出力に URL を 1 行だけ出す。Windows では断る。
根拠: 実装で書く (web-anywhere の design-open.md 1・4 章)

#### Scenario: 動いている web を使う
- **WHEN** 横断の `yugao web` が動いている状態で、ブラウザを開く処理を差し替えて `yugao web open acme/api:c_1` を動かす
- **THEN** 新しい `yugao web` は起こされず、開く URL の port は動いている web のもの、パスは `/c/acme%2Fapi/c_1` で、トークンが付き、そのトークンは 1 回で使えなくなる

#### Scenario: URL だけを出す
- **WHEN** `yugao web` が動いていない状態で `yugao web open --print-url acme/api:c_1` を動かす
- **THEN** 横断の `yugao web` が起こされ、ブラウザは開かれず、標準出力は URL の 1 行だけで、その URL は 1 回で使えなくなり、60 秒を過ぎると使えない

### Requirement: 同じ利用者だけがつなげるソケット
横断の `yugao web` のソケットは `$XDG_RUNTIME_DIR/yugao/web.sock` (使えなければ `$XDG_STATE_HOME/yugao/run/web.sock`) に置き、フォルダは登録したリポジトリの外の、自分の持ち物の 0700、ソケットは 0600 とし、つないだ相手の uid が自分でなければ断り、生きているソケットを消さず、止まるときに消す (MUST)。受けるのは、1 つのパスの URL を作ることと、web のプロセスがブラウザで開くことだけ。
根拠: 実装で書く (web-anywhere の design-open.md 2 章)

#### Scenario: ほかの利用者のソケット
- **WHEN** ソケットのフォルダの持ち主が自分でない、または 0755 の状態で `yugao web open` を動かす
- **THEN** つながずに終了コード 2 で終わる

#### Scenario: 止まったあと
- **WHEN** 横断の `yugao web` が 15 分の無操作で止まる
- **THEN** ソケットは残らず、状態のフォルダにトークンを含むファイルは無い

### Requirement: Web で取り込みの案を承認する
`yugao web` は、生きている取り込みの案 (`open` の変更の未承認の案) がある変更に、番を問わず `link_pr` の画面を出し、ほかの画面と同じ本人確認でまとめて承認できる (MUST)。challenge には画面を作ったときの指紋を入れ、承認の直前に GitHub から読み直して作った指紋が challenge の指紋と違えば承認しない。承認すると TUI と同じ署名で結び、`web_approvals` に種類 `link_pr` と指紋の行を書き、outbox には何も積まず、その後に変更を取り込む (取り込みが失敗しても承認と結び付きは残る)。Web では今の `L`・`N` の取り込みと案を捨てることはできない。
根拠: 実装で書く (link-own-pr の design.md 5.4、design-ui.md 2 章、ADR 0117)

#### Scenario: Web で承認して返信を送る
- **WHEN** エージェントが作った取り込みの案を Web で本人確認つきで承認し、取り込みの後に返信を送る画面を承認する
- **THEN** 結び付きの署名が合い、`web_approvals` に `kind = 'link_pr'` の行ができ、偽の GitHub に `reply_thread` が届く

#### Scenario: 本人確認の間に PR が変わった
- **WHEN** `begin` の後、偽の GitHub の head の oid を変えてから `finish` を送る
- **THEN** 承認されず、結び付きの署名も `web_approvals` の行も書かれない

### Requirement: Web の確認の画面で選びを変える
`yugao web` は、確認の画面ごとに TUI と同じ選び (送るものの含める・外す、送るときに解決、レビューの種類、送り方、merge の方法、draft、Asana のリンク、今の候補のレビュアーの含める・外す) を出し、`POST /api/screens/pick` で 1 つずつ変えられるようにする (MUST)。受け取るのは画面の id・画面の版 (`rev`)・1 つの選びだけで、守りは今の `POST` と同じにする。選びはサーバーのメモリに画面ごとに持ち、store に書かず、GitHub を読み直さない。選べないもの (画面にない鍵・送れない項目・頼めない候補・許されていない方法・表の外の値) は断って選びを変えない。名前でレビュアーを足すこと・本文を直すことはできない。一覧を読み直すと選びは初めに戻る。
根拠: 実装で書く (review-proposal-web-picks の design-web.md 1・2・5 章)

#### Scenario: 種類と送り方を変えて承認する
- **WHEN** ほかの人の PR のレビューの画面で、種類を「変更の要求」、送り方を「下書きに積む」に変えてから、選んで本人確認で承認する
- **THEN** 偽の GitHub が受けた要求がその内容 (pending review への行のコメント) になり、記録の指紋が変えた後の内容のものになる

#### Scenario: レビュアーを外して承認する
- **WHEN** 返信を送る画面で、初めに選ばれていたレビュアーを 1 人外してから承認する
- **THEN** 偽の GitHub の再依頼にその人は入らない

#### Scenario: ほかのサイトから選びを変える
- **WHEN** ページの CSRF のトークンが無い、または `Origin` が違う `POST /api/screens/pick` を送る
- **THEN** 断られ、その画面の選びも指紋も変わらない

### Requirement: Web の選びと承認を結ぶ
`yugao web` は、選びを変えるとその画面の指紋と見せる中身を作り直し、出していた challenge を捨てる (MUST)。`begin` ではページが見ている画面の版と今の版が違う画面を外し、承認の前の作り直しには同じ選びを当てて比べる。`finish` では challenge を作ったときの版と今の版が違う画面を承認しない。本人確認の前の確かめは、サーバーが当てた後の値だけで描く。
根拠: 実装で書く (review-proposal-web-picks の design-web.md 3 章)

#### Scenario: ほかから選びを変えられた画面
- **WHEN** ページが版 N を見ている間に、ほかの要求が同じ画面の種類を承認に変えて版を N+1 にし、ページが版 N で `begin` を送る
- **THEN** その画面は challenge に入らず「選びが変わりました」と返る

#### Scenario: 選びを変えた後の古い challenge
- **WHEN** `begin` で challenge を受けた後に同じ画面の選びを変え、変える前の challenge に署名した assertion を `finish` に送る
- **THEN** 承認されず、送り出しの行は増えない

### Requirement: Web の merge の承認で片付けを選ぶ
`yugao web` の merge の承認の画面は、TUI の `M` と同じ片付けの段 (GitHub のブランチ・base の早送り・worktree・ローカルのブランチ・`@f` の worktree) を出し、選びは画面の `rev` に結んだサーバーのメモリの選びとして持ち、承認したときに merge の操作の payload に入れて署名する (MUST)。片付けは送った web のプロセスが TUI と同じ確かめで行う。
根拠: pr-followup の design-merge.md 2 章・tasks 5.4 (#258)

#### Scenario: 選びを変えると challenge を捨てる
- **WHEN** Web の merge の承認の画面で worktree の片付けを外してから、前の challenge で承認する
- **THEN** 承認は断られ、merge の操作は積まれない

### Requirement: Web の本人確認の前に APPROVE の件数を出す
`yugao web` は、本人確認の前の確認の一番上に、`APPROVE` で送る件数と、そのうちエージェントの案のままの件数を出し、案のままの件には印と理由を出さなければならない (MUST)。値は `begin` の応答だけから描き、0 件なら出さない。
根拠: Issue #303 (approve-proposal の design.md 4 章)

#### Scenario: 案のままと自分で選んだもの
- **WHEN** 設定が有効で、`APPROVE` の案のままの画面 1 つと、自分で `APPROVE` を選んだ画面 1 つを選んで承認を始める
- **THEN** 「APPROVE で送る: 2 件 (うち agent の案のまま 1 件)」が出て、印と理由は 1 つ目にだけ付く

#### Scenario: 確認のあとに案が変わる
- **WHEN** `begin` のあと、本人確認の前に、案のままの画面の案が store で書き換わる
- **THEN** `finish` はその画面を承認せず、偽の GitHub に何も届かない

### Requirement: ブラウザで重なりの承認をする
`yugao web` は、base を合わせる承認・GitHub の stack の merge・2 枚以上を出す承認・1 枚を GitHub の stack に足す承認を、TUI と同じ中身 (段の並び・head・残る段・注意) で出し、TUI と同じ指紋と照合で承認する (MUST)。1 枚を足すかどうかの初めの値も TUI と同じにし、足せないときはわけを出して PR だけを承認できるようにする (MUST)。1 枚を足す承認は、組の承認に入れられる。
根拠: stacked-prs の design.md 6 章、design-tui.md 8・9 章、stack-add-one の design.md 6 章

#### Scenario: stack の merge を承認する
- **WHEN** ブラウザで、2 枚を下から順に merge する承認の画面を開く
- **THEN** 入れる 2 枚と残る段が出て、承認すると TUI で承認したときと同じ操作が積まれる

#### Scenario: stack の上に 1 枚足す
- **WHEN** ブラウザで、GitHub の stack のいちばん上の PR に積んだ 1 枚の承認の画面を開く
- **THEN** 「GitHub の stack に足す」が選ばれていて、本人確認の前の確認にも出る。外して承認すると、ふつうの PR を出す操作が積まれる

### Requirement: 開いて中身を返した画面だけを承認する
`yugao web` は、まとめての承認で、サーバーがその利用者のつなぎに中身の全部を返した画面だけを受け付け、返していない画面か、返したものと指紋の違う画面が混ざれば、どれかを言って全部を断る (MUST)。記録はサーバーのメモリだけに持ち、store に書かない (MUST NOT)。承認できる種類は増やさない。「つなぎ」はページの 1 回の読み込みを指し、読み直したページや別のタブで返した記録を使ってはならない (MUST NOT)。この確かめは、本人確認を始めるときと、終わって承認を積むときの両方で行う (MUST)。選びの版が違う画面・作り直して中身が変わった画面を外して知らせること (組なら全部を止めること) は、今までどおり。
根拠: Issue #419 (send-all の design-approve.md 4.3)

#### Scenario: 開いていない画面を選ぶ
- **WHEN** 一覧の 2 つのうち 1 つだけを開き、両方を選んで承認を始める
- **THEN** 開いていない方を言って断り、何も承認されない

#### Scenario: 別のページで開いた画面を選ぶ
- **WHEN** あるタブで画面を開き、ほかのタブでは開かずに、ほかのタブからその画面の承認を始める
- **THEN** 断り、何も承認されない

#### Scenario: TUI には影響しない
- **WHEN** ブラウザで開いた agent の案を承認せずに、TUI で `S` を押す
- **THEN** その行は「見ていない」のまま
