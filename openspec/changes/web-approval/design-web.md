# 設計: Web の承認の画面・API・鍵の登録 (`yugao web`)

design.md の続き。書き手・本人確認・守りは design.md。

## 1. 一覧の画面 (`GET /`)

```
┌ yugao · 承認 ─ github.com/acme/api ─────────────────── 読んだ時刻 14:02:31 [作り直す] ┐
│                                                                                       │
│ 承認できるもの 3 件                                                                    │
│ ☑ feat/login         PR を出す       push 3 コミット → main、PR「ログインの画面」  fp 3f9a1c0d22be │
│ ☑ fix/timeout        返信を送る      返信 2・解決 1・再依頼 @octo                   fp 7c01e95b4a10 │
│ ☐ pr:34 (octocat)    レビューを送る  行のコメント 4・本文あり・判定 COMMENT          fp b2d8e04f9931 │
│                                                                                       │
│ TUI で承認してください 1 件                                                            │
│ ⊘ feat/search        PR を出す       見せていない下書きが 2 つあります (hidden_items)  │
│                                                                                       │
│ 承認しないもの (あなたの番ではない) 2 件 — feat/cache (エージェントの番)・…            │
│                                                                                       │
│                                   [選んだ 2 件を Touch ID で承認]                      │
└───────────────────────────────────────────────────────────────────────────────────────┘
```

- 行を押すと、その画面の中身 (下の 1.1) が開く。チェックは中身を一度開いた画面だけに付けられる (ページの振る舞い。サーバーでは確かめない)。1 つの変更から選べるのは 1 画面だけ。
- `fp` は承認の指紋の全体の先頭 12 桁 (design.md 4.1)。承認すると TUI の概要・`approval show` の `recorded.fingerprint` と同じ値になる。
- 承認できない画面は灰色で、選べず、わけ (design.md 6.2 と approval-show の `why_not`) を出す。
- 「作り直す」は GitHub の段から作り直す (5 秒に 1 回まで)。

### 1.1 中身

```
┌ feat/login · PR を出す ───────────────────────────────────────────── fp 3f9a1c0d22be ┐
│ 宛先   acme/api  main ← feat/login (head 9c1e2f7)                                     │
│ push   origin  refs/heads/feat/login  3 コミット                                       │
│        ・a1b2c3d ログインの画面を足す              [agent]                              │
│        ・…                                                                             │
│ push のときに動くもの   pre-push (~/.config/git/hooks、412 B、sha256 5e…)  ふつうの設定 2 │
│ 題     ログインの画面                               [書き手: agent:mcp:claude-code]      │
│ 本文   (文字のまま。Markdown は描かない)                                               │
│        ## 何を変えたか …                                                               │
│ レビュアー  @octo (設定)                                                               │
│ 注意   CI がまだ終わっていません                                                       │
│                                                       [閉じる]  [☑ この画面を選ぶ]      │
└───────────────────────────────────────────────────────────────────────────────────────┘
```

- 欄は `readmodel.WebScreen` (`approval show` の `screens[]` の要素に、Web だけ出す GitHub の段の欄 `github` を足したもの。design.md 6.1) を描く。merge の画面では判定・CI・mergeable・head を、返信の画面では見せていない返信 (`Unshown`) を出す。利用者の選び (merge の方法・判定・送る返信・draft・レビュアー) は TUI の初めの選びのまま出し、「変えるなら TUI で」と添える。書き手の印は `author`・`author_kind`・`external` から描き、本文からは描かない (ADR 0101 の 4)。`external: true` の文には「GitHub から来た文」の印。

## 2. 承認の確かめと結果

「Touch ID で承認」を押すと、サーバーが画面を作り直して challenge を作り (design.md 4.2)、サーバーが返した一覧を `<dialog>` に出す。ページのほかの部分の値は使わない。

```
┌ 2 件を承認します ──────────────────────────────────────┐
│ feat/login   PR を出す     fp 3f9a1c0d22be             │
│ fix/timeout  返信を送る    fp 7c01e95b4a10             │
│                                                         │
│ 承認すると、すぐに GitHub に送ります。                  │
│ 自分で押していない Touch ID の確かめには触れないでください。 │
│                       [やめる]  [Touch ID で承認する]   │
└─────────────────────────────────────────────────────────┘
```

結果は画面ごとに出す。

```
✓ feat/login   承認しました → 送りました (PR #128)
✗ fix/timeout  承認していません: 中身が変わりました (エージェントが返信を直しました)。見直してください
```

断る文 (どれも何も承認しない):

| 場合 | 文 |
|---|---|
| Touch ID をやめた・時間切れ | 「本人確認ができませんでした。もう一度押してください」 |
| 3.2 の確かめが合わない | 「本人確認の結果が正しくありません」(わけはサーバーの端末にだけ詳しく出す) |
| sign count が戻った | 「鍵が写された疑いがあります。TUI の `W` で鍵を確かめてください」 |
| 作り直した中身が変わった | 「中身が変わりました。見直してください」(その画面だけ外す) |

## 3. API

すべて `Host`・cookie を確かめる。`POST` はさらに `Origin`・`X-Yugao-CSRF`・`Content-Type` (design.md 5 章)。

| 要求 | 中身 |
|---|---|
| `GET /?t=<token>` | トークンを cookie に移して `/` へ 303 |
| `GET /` ・ `/app.js` ・ `/app.css` | 同梱のページ。HTML に CSRF のトークンを `<meta>` で埋める |
| `GET /api/screens` | `{read_at, repo, screens: [{id, approval_fp, web_approvable, why_not_web[], screen: <readmodel.WebScreen>}]}` |
| `POST /api/screens/refresh` | 作り直す (5 秒に 1 回) |
| `POST /api/approve/begin` | 受け取る: `{screen_ids: [...]}`。返す: `{session, challenge, allow_credentials, items: [{id, change, kind, approval_fp}]}` か、外した画面とわけ |
| `POST /api/approve/finish` | 受け取る: `{session, credential_id, client_data_json, authenticator_data, signature}` (base64url)。返す: `{results: [{id, approved, sent_state, message}]}` |
| `GET /api/results/<session>` | finish の結果を取り直す (承認と送り出しはサーバーの ctx で動くので、ブラウザを閉じても続く) |

- `begin` の `session` は乱数で、challenge と承認する画面の集合に結ぶ。`finish` は `session` 1 つにつき 1 回だけ。
- 本文の上限 64 KiB、`screen_ids` は 20 まで。知らない欄は断る (`DisallowUnknownFields`)。

## 4. TUI の鍵の登録の画面 (`W`)

一覧 (リポジトリの画面と横断の画面) で `W` を押す。`[web_approval] enabled` が偽なら「設定で無効です (`config.toml` の `[web_approval] enabled = true`)」とだけ出す。

```
┌ Web の承認の鍵 ─────────────────────────────────────────┐
│ 登録した鍵                                               │
│ ▸ 1f3c9a02  iCloud キーチェーン (申告)  2026-12-08 10:12 │
│                                                          │
│ a 鍵を足す   x 選んだ鍵を消す   esc 戻る                  │
└──────────────────────────────────────────────────────────┘
```

`a` を押すと、登録専用のサーバーを立ててブラウザで開く (design.md 3.1)。

```
┌ 鍵を足す ────────────────────────────────────────────────┐
│ ブラウザで Touch ID を操作してください (2 分で終わります) │
│                                                          │
│ 受け付けました:                                           │
│   鍵の id 7be04d11…   認証器 iCloud キーチェーン (申告)   │
│   受け付けた時刻 10:14:03                                 │
│                                                          │
│ OS の Touch ID (指紋) の画面が出て、指を置きましたか。     │
│ 出なかった・置いていないなら n を押してください。         │
│ (出ないときは、ブラウザが自動で操作されている疑いです)     │
│                                       y 登録する  n やめる │
└──────────────────────────────────────────────────────────┘
```

- 2 分以内に何も来なければ、サーバーを止めて「登録しませんでした」。
- 受け付けたあとに同じ登録の画面へ 2 つ目の登録・トークンの 2 回目・cookie や CSRF の合わない要求が来たら、取り消して「登録の画面に割り込みがありました。登録しませんでした」。
- ブラウザのページは `navigator.webdriver` が真なら登録を始めずに「自動で操作されているブラウザでは登録できません」。
- 登録の前に「登録の間は、ブラウザの自動操作の拡張と remote debugging を止めてください」と出す。
- `x` は「鍵 1f3c9a02 を消します。y で消す」。最後の 1 つを消すと、`yugao web` は起動しなくなる。

## 5. 手元の Web サーバーの守り

`yugao web` と、TUI の登録のサーバーの両方に同じものを入れる。

| 脅威 | 守り |
|---|---|
| ほかのマシン・コンテナから届く | `127.0.0.1` と `::1` だけで待つ (port は 0 で OS に選ばせる)。`0.0.0.0`・`host.docker.internal` からは届かない。待つ先を変える設定は作らない |
| ほかのサイトのページから呼ぶ (CSRF) | 状態を変える要求は `POST` だけで、(1) cookie のセッション (2) ページに埋めた CSRF のトークンを `X-Yugao-CSRF` で (3) `Origin` がちょうど `http://localhost:<port>` (4) `Content-Type: application/json` (5) `Sec-Fetch-Site` があれば `same-origin`、のすべてを求める。CORS のヘッダーは出さない |
| DNS rebinding | `Host` がちょうど `localhost:<port>` でなければ 421 (`127.0.0.1:<port>` も断る。RP ID が `localhost` のため入口を 1 つにする) |
| ほかのプロセス・ユーザーが中身を読む | 起動ごとの乱数のトークン (32 バイト)。最初の `GET /?t=` で確かめて、`HttpOnly`・`SameSite=Strict`・`Path=/` の cookie `yugao_<port>` に移し、`/` へ 303 (履歴・Referer に残さない)。トークンは 1 回だけ。cookie のない要求は 403。比べは `subtle.ConstantTimeCompare` |
| 同時に動く 2 つのサーバー | cookie の名前に port を入れ、上書きしない (cookie は port で分かれないため) |
| 中身に入れた文字でページを乗っ取る (XSS) | 中身は JSON で受け取り `textContent` だけで描く (`innerHTML` を使わない。Markdown は描かない)。`Content-Security-Policy: default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'`。`X-Content-Type-Options: nosniff`・`Referrer-Policy: no-referrer`・`Cache-Control: no-store`・`Cross-Origin-Opener-Policy: same-origin` |
| 外の資源を読み込ませる | HTML・JS・CSS は `go:embed` で同梱し、外の URL を読まない。リンクは出さない (PR の URL も文字だけ)。`eval`・`Function` を使わない |
| 別の port の手元のアプリが passkey を使わせる | clientDataJSON の origin をこのサーバーのものとちょうど比べる。challenge はこのサーバーが作ったものだけ |
| 要求を大きくして止める | 本文は 64 KiB まで、同時の承認は 1 つ、画面の作り直しは 5 秒に 1 回まで |
| 放っておいたサーバー | `POST` が 15 分ないと止まる。止まるとすべて捨てる |
| 登録のサーバーへの割り込み | トークンの 2 回目・cookie のない要求・CSRF や Origin の合わない要求・2 つ目の登録のどれかが来たら、その登録を取り消す (design.md 3.1 の 4) |

出す文字列はすべて termsafe を通した `readmodel` の値。

## 6. 設定

```toml
[web_approval]
enabled = false   # true のときだけ `yugao web` と TUI の `W` の登録が動く
```

- 待ち受けの port・アドレス・止まるまでの時間は設定にしない (広げる口を作らない)。
- `enabled` は起動のときに読むだけ。動いている `yugao web` は、設定を偽にしても止まらない (次の起動から断る)。

## 7. 文書

- `docs/web.md` (新しい。英語版 `docs/en/web.md`): 有効にする手順、`W` での登録 (その間は自動操作の拡張と remote debugging を止める)、`yugao web` の使い方、守り (ループバックだけ・トークン・本人確認)、「自分で押していない Touch ID のダイアログに触れない」、PIN より指紋を勧めること、1Password などのパスワード管理の passkey も登録できるが、開いている間は指紋なしで通ることがあり、確かめの画面がブラウザの中に出るので、承認には OS の Touch ID を勧めること、Safari で動くか、sandbox の外の同じ OS ユーザーのプロセスは防げないこと、Linux では認証器 (セキュリティキーなど) が要ること。
- `docs/cli.md`: `yugao web` の行と、`approval show` の `recorded.approved_by`。`docs/mcp.md`: `get_approval` の `recorded.approved_by`。
- CLAUDE.md のパッケージの表に `internal/webauthn`・`internal/webui` を足し、`internal/tui` の行の「書き手は常に `user:tui`」は変えない。

## 8. テスト

- `internal/webauthn`: ソフトウェアの鍵 (ES256・RS256) で作った assertion が通る。RSA 2048 ビット未満・P-256 以外の EC は登録で断る。登録の直後の `get` の署名が SPKI の鍵で合わなければ登録しない。sign count が同じで 0 でないなら断る。challenge・origin (`http://localhost:<別の port>`・`http://127.0.0.1:<port>`)・type・rpIdHash・UP/UV の旗・署名・sign count を 1 つずつ壊すと断る。
- `internal/webui`: 2 つのサーバーを順に開いても両方のタブが使える (cookie `yugao_<port>`)。`Host` の違い (`127.0.0.1:<port>`・`evil.example`)・cookie なし・`Origin` なし/違い・CSRF のトークンなし・`Content-Type` 違い・`GET` での承認・トークンの 2 回目・本文 64 KiB 超・知らない欄で、どれも承認されず store が変わらない。CSP などのヘッダーが付く。`127.0.0.1`・`::1` 以外で待たない。
- 承認: 2 画面を選んでソフトウェアの鍵で署名すると、2 つの承認の行が `user:web` で記録され、承認の鍵の HMAC が合い、偽の GitHub に送られる。`begin` と `finish` の間にエージェントが返信を直すと、その画面は承認されない。一覧を見たあとに CI の状態だけが変わると、begin でその画面が外れる。TUI が先に承認すると、Web の「承認し直す」は外れる。`ApproveVerified` に、challenge に入っていない画面・`ChallengeInput` と challenge の合わない proof を渡すと断る。同じ変更の 2 画面を選ぶと begin で断る。`finish` を 2 回送ると 2 回目は断る。ブラウザが指紋や中身を送っても無視される (欄がない)。
- 書き手: `internal/app` の `by` を取る公開のメソッドをすべて `user:web` で呼ぶ表のテスト (`Prepare*` と `ApproveVerified` のほかは断り、store が変わらない)。`IsUser()` を `== UserTUI` に替えた箇所ごとに、`user:web` で呼んで断られる。`Approve*` を `user:web` で呼ぶと断り、`ApproveVerified` を `user:tui` や `agent:*` で呼ぶと断る。archtest: `actor.UserWeb` を参照するのは `internal/webui`・`internal/app`・`internal/domain/actor` だけ、`actor.UserTUI` は `internal/tui`・`internal/app`・`internal/domain/actor` だけ (テストを除く)。design.md 7 章の archtest の決まり。`cmd/yugao` の `web` が `wire.OpenWeb` で組むこと。
- 無効の設定: `enabled = false` で `yugao web` は待ち受けず、TUI の `W` はサーバーを立てない。
- 登録: TUI で `n` を押す・2 つ目の登録が来る・トークンの 2 回目・CSRF の合わない要求・時間切れのどれでも `web-credentials.json` は変わらない。`yugao web` を動かしたまま TUI で鍵を消すと、次の finish は断られ、sign count の保存で鍵がファイルに戻らない。ファイルの HMAC が合わない・シンボリックリンク・0644 なら `yugao web` は起動しない。
- 読むだけの揃え: `approval show --json` と `get_approval` の `recorded.approved_by` が `user:web`。TUI の概要に「Web で承認」。
- マイグレーション: 古い store を移すと、`approved_by = 'user:tui'` の行が残り、`'user:web'` を書けて、`'agent:cli'` は CHECK で断られる。
