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

- 行を押すと、その画面の中身 (下の 1.1) が開く。チェックは中身を一度開いた画面だけに付けられる (見ないで承認しないため)。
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

- 欄は `readmodel.Approval` の `screens[]` の要素をそのまま描く。書き手の印は `author`・`author_kind`・`external` から描き、本文からは描かない (ADR 0101 の 4)。`external: true` の文には「GitHub から来た文」の印。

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
| `GET /api/screens` | `{read_at, repo, screens: [{id, approval_fp, web_approvable, why_not_web[], screen: <readmodel の screens[] の要素>}]}` |
| `POST /api/screens/refresh` | 作り直す (5 秒に 1 回) |
| `POST /api/approve/begin` | 受け取る: `{screen_ids: [...]}`。返す: `{session, challenge, allow_credentials, items: [{id, change, kind, approval_fp}]}` か、外した画面とわけ |
| `POST /api/approve/finish` | 受け取る: `{session, credential_id, client_data_json, authenticator_data, signature}` (base64url)。返す: `{results: [{id, approved, sent_state, message}]}` |

- `begin` の `session` は乱数で、challenge と承認する画面の集合に結ぶ。`finish` は `session` 1 つにつき 1 回だけ。
- 本文の上限 64 KiB、`screen_ids` は 20 まで。知らない欄は断る (`DisallowUnknownFields`)。

## 4. TUI の鍵の登録の画面 (`W`)

一覧 (リポジトリの画面と横断の画面) で `W` を押す。`[web_approval] enabled` が偽なら「設定で無効です (`config.toml` の `[web_approval] enabled = true`)」とだけ出す。

```
┌ Web の承認の鍵 ─────────────────────────────────────────┐
│ 登録した鍵                                               │
│ ▸ 1f3c9a02  iCloud キーチェーン   2026-12-08 10:12 に登録 │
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
│   鍵の id 7be04d11…   認証器 iCloud キーチェーン          │
│   受け付けた時刻 10:14:03                                 │
│                                                          │
│ ブラウザの Touch ID は、あなたが自分で操作しましたか。     │
│ していなければ n を押してください。                       │
│                                       y 登録する  n やめる │
└──────────────────────────────────────────────────────────┘
```

- 2 分以内に何も来なければ、サーバーを止めて「登録しませんでした」。
- 受け付けたあとに同じ登録の画面へ 2 つ目が来たら、両方捨てて「2 つの登録が来ました。誰かが先に登録した疑いがあるので、登録しませんでした」。
- `x` は「鍵 1f3c9a02 を消します。y で消す」。最後の 1 つを消すと、`yugao web` は起動しなくなる。

## 5. 設定

```toml
[web_approval]
enabled = false   # true のときだけ `yugao web` と TUI の `W` の登録が動く
```

- 待ち受けの port・アドレス・止まるまでの時間は設定にしない (広げる口を作らない)。
- `enabled` は起動のときに読むだけ。動いている `yugao web` は、設定を偽にしても止まらない (次の起動から断る)。

## 6. 文書

- `docs/web.md` (新しい。英語版 `docs/en/web.md`): 有効にする手順、`W` での登録、`yugao web` の使い方、守り (ループバックだけ・トークン・本人確認)、「自分で押していない Touch ID のダイアログに触れない」、sandbox の外の同じ OS ユーザーのプロセスは防げないこと、Linux では認証器 (セキュリティキーなど) が要ること。
- `docs/cli.md`: `yugao web` の行と、`approval show` の `recorded.approved_by`。`docs/mcp.md`: `get_approval` の `recorded.approved_by`。
- CLAUDE.md のパッケージの表に `internal/webauthn`・`internal/webui` を足し、`internal/tui` の行の「書き手は常に `user:tui`」は変えない。

## 7. テスト

- `internal/webauthn`: ソフトウェアの鍵 (ES256・RS256) で作った assertion が通る。challenge・origin (`http://localhost:<別の port>`・`http://127.0.0.1:<port>`)・type・rpIdHash・UP/UV の旗・署名・sign count を 1 つずつ壊すと断る。
- `internal/webui`: `Host` の違い (`127.0.0.1:<port>`・`evil.example`)・cookie なし・`Origin` なし/違い・CSRF のトークンなし・`Content-Type` 違い・`GET` での承認・トークンの 2 回目・本文 64 KiB 超・知らない欄で、どれも承認されず store が変わらない。CSP などのヘッダーが付く。`127.0.0.1`・`::1` 以外で待たない。
- 承認: 2 画面を選んでソフトウェアの鍵で署名すると、2 つの承認の行が `user:web` で記録され、承認の鍵の HMAC が合い、偽の GitHub に送られる。`begin` と `finish` の間にエージェントが返信を直すと、その画面は承認されない。`finish` を 2 回送ると 2 回目は断る。ブラウザが指紋や中身を送っても無視される (欄がない)。
- 書き手: `user:web` で `Resolve`・`HandOff`・`Discard`・`Retry` を呼ぶと「この操作はユーザーだけができます」と同じく断る。`Approve*` を `user:web` で呼ぶと断り、`ApproveVerified` を `user:tui` や `agent:*` で呼ぶと断る。archtest: `actor.UserWeb` を参照するのは `internal/webui` (と `actor`・テスト) だけ、`actor.UserTUI` は `internal/tui` だけ。
- 無効の設定: `enabled = false` で `yugao web` は待ち受けず、TUI の `W` はサーバーを立てない。
- 登録: TUI で `n` を押す・2 つ目の登録が来る・時間切れのどれでも `web-credentials.json` は変わらない。ファイルの HMAC が合わない・シンボリックリンク・0644 なら `yugao web` は起動しない。
- 読むだけの揃え: `approval show --json` と `get_approval` の `recorded.approved_by` が `user:web`。TUI の概要に「Web で承認」。
- マイグレーション: 古い store を移すと、`approved_by = 'user:tui'` の行が残り、`'user:web'` を書けて、`'agent:cli'` は CHECK で断られる。
