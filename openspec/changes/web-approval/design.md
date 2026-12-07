# 設計: 手元のブラウザから本人確認つきで承認する (`yugao web`)

Issue #57 の案 B。画面のモック・API・鍵の登録の画面は design-web.md。ADR の案は `docs/design/adr/0112-web-approval-with-user-verification.md`。

## 1. 入口と起動

```
$ yugao web            # 起動したリポジトリの承認待ちを出す
yugao web: http://localhost:52814/ をブラウザで開きました (15 分なにもしなければ止まります。ctrl+c で止める)
```

- `cmd/yugao` のサブコマンド `web` (CLI の `internal/cli` には置かない。`internal/cli` の書き手は常に `agent:cli` のため)。起動したリポジトリ 1 つが対象 (8 章の 2)。リポジトリでないフォルダでは断る。
- 起動の条件 (どれかが欠ければ、何も待ち受けずに文を出して終了コード 2):
  1. `config.toml` に `[web_approval] enabled = true` がある (既定は無効)。`config.toml` は `$XDG_CONFIG_HOME/yugao/` にあり、sbx の sandbox からは書けない。
  2. 本人確認の鍵が 1 つ以上登録されている (3.1)。無ければ「TUI の `W` で登録してください」。
  3. 承認の鍵 (`approval.key`) が今の確かめ (`approvalkey`、シンボリックリンク・持ち主・0600・リポジトリの外) を通る。
- 起動したら `http://localhost:<port>/?t=<トークン>` を既定のブラウザで開く (`internal/browser` に、ループバックの http だけを開く `OpenLoopback` を足す。今の `Open` は https だけのまま)。端末にはトークンを付けない URL だけを出す (8 章の 4)。
- 止まるとき: `ctrl+c`、何もしない 15 分、store の版が合わなくなったとき (他の版の yugao が移した)。止まると、メモリの中の画面・challenge・トークンはすべて捨てる。
- 同時に動かせる `yugao web` は 1 リポジトリに 1 つ (`<共通ディレクトリ>/yugao/web.lock`、TUI の `send.lock` と同じ作り)。TUI とは同時に動いてよい (送り出しは `send.lock` で 1 つずつ)。

エージェントが `yugao web` を動かすことはできる。それでも本人確認 (3 章) がなければ何も承認できないので、起動そのものは守りにしない。

## 2. 書き手 `user:web`

ADR 0101 の「結果」にある「承認できるのは書き手の種類が user のもの」と「どの入口が user を名乗れるか」を分けて決め直す (ADR 0112 の案)。

- `actor.UserWeb = "user:web"` を足す。`Kind()` は `user`。
- **`user:web` にできるのは承認の 4 つだけ**: `OpApprove`・`OpApproveRespond`・`OpApproveMerge`・`OpApproveReview`。ほかの `KindUser` の操作 (渡す・取り戻す・解決・開き直し・閉じる・下書きの編集・送るものの選び・取り込み・早送り・登録) は `user:tui` だけのまま。`Can` は「kind が user」だけでなく、`user:web` のときは許す操作の集合 (`webOps`) で絞る。
- 「承認・送り出しの再試行・捨てる」のうち、Web は承認と、その直後の送り出しだけ。保留・失敗の操作の送り直し (`r`) と捨てる (`d`) は TUI だけ (「承認し直す」の画面は承認なので Web でもできる)。

| 操作 | user:tui | user:web | agent:* |
|---|---|---|---|
| 承認 (PR を出す・返信を送る・merge・ほかの人の PR のレビュー) | ○ | ○ (本人確認つき) | × |
| 送り出しの再試行・捨てる | ○ | × | × |
| 解決・開き直し・閉じる・渡す・取り戻す・送るものの選び・取り込み | ○ | × | × (取り込みは mcp だけ ○) |
| ほかの行 (コメント・頼む・対応済み) | 今のまま | × | 今のまま |

- **`user:web` を名乗れる入口は `internal/webui` だけ**、`user:tui` は `internal/tui` だけ (archtest で `actor.UserWeb`・`actor.UserTUI` を参照してよいパッケージを、その入口と、書き手を確かめる `internal/app`・`internal/domain/actor` に固定する。今の「エージェントの入口が `Approve*` を呼ばない」はそのまま)。
- `user:web` の承認は、`internal/app` の承認の口のうち、本人確認の証 (`app.WebProof`) を受け取る `ApproveVerified` からだけ呼べる (4.3)。`WebProof` は `internal/webauthn` の確かめが成功したときだけ作れる型 (外から作れない欄) で、`ApproveVerified` は `by == user:web` でなければ、`Approve*` は `by == user:web` なら断る。
- store: `outbox.approved_by` の CHECK を `IN ('user:tui','user:web')` に替えるマイグレーションを足す (表を作り直す。`theirs` のレビューの行も同じ)。

## 3. 本人確認 (WebAuthn)

### 3.1 鍵の登録は TUI から

本人確認の鍵 (passkey) の登録は、人の入口である TUI からだけ始められる。登録をエージェントが行えると、エージェントがブラウザの仮想の認証器で作った鍵を登録し、その後は人なしで署名できてしまうため。

1. TUI の一覧で `W` (Web の承認) を押すと、登録の画面 (design-web.md 4 章) が開き、TUI が登録専用の手元の Web サーバーを一時に立てて (5 章と同じ守り。登録の API だけ)、ブラウザで登録のページを開く。
2. ブラウザで `navigator.credentials.create` (`userVerification: "required"`、`residentKey: "preferred"`、`attestation: "none"`、`pubKeyCredParams`: ES256 (-7) と RS256 (-257)) を呼び、利用者が Touch ID などで確かめる。
3. サーバーは返ってきたもの (clientDataJSON の type・challenge・origin、authenticatorData の rpIdHash・UP と UV の旗、公開鍵) を確かめ、登録の待ちとして TUI に渡す。1 回の登録の画面で受け付けるのは 1 つだけで、受け付けたらその画面の challenge は使えなくなる。
4. TUI が鍵の概要 (認証器の種類 (AAGUID が分かれば名前)・作った時刻・鍵の id の先頭 8 桁) と、「ブラウザで Touch ID を自分で操作しましたか。していなければ n」を出し、利用者が `y` を押したときだけ保存する。ブラウザでの操作が「既に使われた登録です」と断られたら、誰かが先に登録したことになるので、TUI は「登録を取り消しました」として保存しない (受け付けたあとに同じ画面で 2 つ目の登録が来たら、1 つ目も捨てる)。

- 置き場所: `$XDG_CONFIG_HOME/yugao/web-credentials.json` (0600、承認の鍵と同じ確かめ: シンボリックリンク・持ち主・権限・リポジトリの中を断る。`internal/approvalkey` に読み書きを置く)。中身は鍵ごとに `id` (base64url)・`public_key` (SPKI DER の base64)・`alg`・`sign_count`・`aaguid`・`created_at`・`label`。秘密は入らない (秘密鍵は認証器の中)。
- 書き換えの守り: ファイルに承認の鍵で HMAC を付け (`approvalkey.Key.Sign`)、読むときに確かめる。合わなければ Web の承認は起動しない。sandbox からは `$XDG_CONFIG_HOME` を書けないので主に壊れ・取り違えへの守りで、同じ OS ユーザーのプロセスは防げない (9 章)。
- 消す: TUI の登録の画面で鍵を選んで `x` (確かめつき)。CLI・MCP には登録・消す口を作らない。
- RP ID は `localhost`、origin は `http://localhost:<port>` (port は起動ごとに変わるので、登録のときの port は保存しない。確かめは RP ID と「origin がこのサーバー自身の origin と同じ」)。`localhost` の passkey はほかの手元のアプリとも RP ID を分け合うので、origin を必ず確かめる (5 章)。

### 3.2 承認のときの確かめ

`navigator.credentials.get` (`userVerification: "required"`、`allowCredentials` は登録した鍵の id、`timeout` 60 秒) の結果を、サーバーが次の順に確かめる。どれかが合わなければ何も承認しない。

1. challenge が、このサーバーが今の承認のために作った一度きりの値で、2 分以内で、まだ使っていない (使ったらすぐ消す。成否によらない)。
2. clientDataJSON の `type` が `webauthn.get`、`origin` がこのサーバーの origin とちょうど同じ、`crossOrigin` が真でない。
3. authenticatorData の rpIdHash が `SHA-256("localhost")`、UP と UV の旗が立っている。
4. 鍵の id が登録した鍵のどれかで、その公開鍵で `authenticatorData || SHA-256(clientDataJSON)` の署名が合う。
5. sign count: 保存した値より大きいか、両方 0 (Apple の passkey は 0 のまま)。大きければ保存し直す。小さければ断り、TUI と Web に「鍵が写された疑い」を出す。

確かめは自分で書く (`internal/webauthn`、標準の `crypto/ecdsa`・`crypto/rsa`・`crypto/x509` だけ。CBOR は読まない: 登録ではブラウザの `getPublicKey()`・`getAuthenticatorData()` を使う)。8 章の 3。

## 4. 承認の流れ

### 4.1 画面を作る

- 一覧を開くと、サーバーは起動したリポジトリの変更ごとに、TUI が今開ける確認の画面 (approval-show の design.md 3.3 と同じ選び方) を、TUI と同じ 2 つの段 (手元の段と GitHub の段。`Prepare*`) で作る。GitHub の段は TUI と同じく viewer・レビュアーの id・CI・pending review の id などを GitHub から読む。
- 作った画面のデータ (`PublishPreview` など) はサーバーのメモリに置き、画面ごとに乱数の id (`scr_<16 桁>`) を付ける。ブラウザに渡すのは id と、`readmodel.ApprovalOf` で写した中身だけ (6 章)。
- 各画面について、承認したら記録する指紋を、承認と同じ関数で計算しておく (`app.ApprovalDigests(preview)`、4.3)。これはサーバーの中だけに置き、ブラウザには先頭 12 桁だけを見比べのために出す。
- 画面は 60 秒より古くなったら、選ばれていても承認の前に作り直す (4.2 の 1)。

### 4.2 選んでまとめて承認する

```
ブラウザ                               yugao web                              認証器
  選んだ画面の id を送る ─────────────▶ 1. 画面を作り直して指紋を計算し直す
                                        2. 承認できる画面か確かめる (6.2)
                                        3. challenge を作る ◀── 一度きりの乱数
  ◀──────── challenge と、承認する画面の一覧 (題・種類・指紋 12 桁)
  確認の一覧を見せて「Touch ID で承認」
  navigator.credentials.get ─────────────────────────────────────────────▶ 指で確かめる
  assertion を送る ───────────────────▶ 4. 3.2 の確かめ
                                        5. 画面ごとに承認 (ApproveVerified)
                                        6. 送り出しを動かす
  ◀──────── 画面ごとの結果
```

- **challenge** = `SHA-256("yugao-web-approval/v1" ‖ 乱数 32 バイト ‖ リポジトリの id ‖ 承認する画面の (変更の id, 種類, 承認の指紋の全体) を変更の id の順に並べた JSON)`。承認の指紋の全体は、その画面で積む操作の指紋 (`Fingerprint.Digest` と返信・merge・レビューの digest) を seq の順に並べた SHA-256 (approval-show の design.md 5 章の「承認全体の指紋」と同じ計算)。
- ブラウザから受け取るのは、画面の id の集合と assertion だけ。指紋・中身・書き手を受け取る欄はない (spec approval-report の「外から渡された指紋で承認しない」)。
- 1 回で選べるのは 20 画面まで。merge の画面を含むときは、確認の一覧の先頭に「merge を含みます」と出す。
- 1 で作り直した画面の指紋が、利用者が一覧で見ていたもの (ブラウザが見ていた画面の id に結んだ値) と違えば、その画面を外して「中身が変わりました。見直してください」と返し、challenge を作らない (見ていない中身に署名させない)。

### 4.3 承認と記録

- 5 では、画面ごとに `app` の `ApproveVerified(ctx, user:web, preview, proof)` を呼ぶ。`proof` には challenge に入れたその画面の指紋の全体を持たせ、承認のトランザクションの中で今の store と git から指紋を作り直し (今の `Approve*` と同じ)、`proof` の値と違えば承認しない (TUI の承認と同じ `held` の前の断り。「承認のあとに変わりました」)。
- 画面ごとに別のトランザクションで承認する。1 つが断られても、ほかは承認する (どれも利用者が見て署名した中身だけ)。結果は画面ごとに出す (design-web.md 2 章)。8 章の 5。
- 記録: 操作の行の `approved_by = 'user:web'`。承認の鍵の HMAC は今までどおり付ける (送る前の確かめは今のまま。ADR 0100 の 7)。WebAuthn の結果は新しい表 `web_approvals` (承認の id・鍵の id・challenge・clientDataJSON・authenticatorData・署名・時刻) に残す。送る前の確かめには使わない (振り返りのため。同じ OS ユーザーなら承認の鍵も読めるので、ここで確かめても守りが増えない)。
- 承認の直後に、TUI と同じ送り出し (`Publish.Send` など) を動かす。結果 (送れた・照合中・断られた・止めた) を画面ごとに返す。オフラインなら積んだまま (TUI を開いたときか `r` で送る)。

## 5. 手元の Web サーバーの守り

| 脅威 | 守り |
|---|---|
| ほかのマシン・コンテナから届く | `127.0.0.1` と `::1` だけで待つ (port は 0 で OS に選ばせる)。`0.0.0.0`・`host.docker.internal` からは届かない。設定で待つ先を変える口は作らない |
| ほかのサイトのページから呼ぶ (CSRF) | 状態を変える要求は `POST` だけで、(1) cookie のセッション (2) ページに埋めた CSRF のトークンを `X-Yugao-CSRF` ヘッダーで (3) `Origin` がちょうど `http://localhost:<port>` (4) `Content-Type: application/json` (5) `Sec-Fetch-Site` があれば `same-origin`、のすべてを求める。CORS のヘッダーは出さない |
| DNS rebinding | `Host` がちょうど `localhost:<port>` でなければ 421 で断る (`127.0.0.1:<port>` も断る。WebAuthn の RP ID が `localhost` のため、入口を 1 つにする) |
| ほかのプロセス・ユーザーが中身を読む | 起動ごとの乱数のトークン (32 バイト)。最初の `GET /?t=` で確かめて、`HttpOnly`・`SameSite=Strict`・`Path=/` の cookie に移し、トークンなしの `/` へ 303 で送る (履歴・Referer に残さない)。トークンは 1 回だけ使え、使ったら同じトークンでは入れない。cookie のないすべての要求は 403 |
| 中身に入れた文字でページを乗っ取る (XSS) | 中身は JSON で受け取り、`textContent` だけで描く (`innerHTML` を使わない。Markdown は描かず文字のまま)。`Content-Security-Policy: default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'`。`X-Content-Type-Options: nosniff`・`Referrer-Policy: no-referrer`・`Cache-Control: no-store`・`Cross-Origin-Opener-Policy: same-origin` |
| 外の資源を読み込ませる | HTML・JS・CSS は `go:embed` で同梱し、外の URL を読まない。リンクは出さない (GitHub の PR の URL も文字だけ) |
| 別の port の手元のアプリが passkey を使わせる | 3.2 の 2 で origin をこのサーバーのものとちょうど比べる。challenge はこのサーバーが作ったものだけ |
| 要求を大きくして止める | 本文は 64 KiB まで、同時の承認は 1 つ、画面の作り直しは 5 秒に 1 回まで |
| 放っておいたサーバー | 何もしない 15 分で止まる。止まるとすべて捨てる |

- 静的な JS は、ページのほかの資源から関数を受け取らない (`eval`・`Function` を使わない)。
- 出す文字列はすべて termsafe を通した `readmodel` の値 (store の driver と `ApprovalOf` で既に通る)。

## 6. 見せる中身と、Web で承認できないもの

### 6.1 中身は `approval show` と同じ型

- 画面ごとの中身は `readmodel.Approval` の `screens[]` の要素と同じ (`ApprovalOf` で写す。approval-show の design-output.md 1 章)。外のダッシュボードが `approval show --json` で見ていたものと、Web の承認の画面が同じ形・同じ値になる。違いは、GitHub の段まで作るので `left_to_tui` が空になり (merge の判定・CI が入る)、承認の指紋の先頭 12 桁 (`approval_fp`) を足すこと。
- 見せる範囲も approval show と同じ (エージェントに見える範囲。`hidden_items`)。Web は利用者の入口だが、`yugao web` はエージェントも起動できるので、渡していない文を Web に出すと、その経路でエージェントに漏れる。

### 6.2 Web で承認できない画面

次のどれかに当たる画面は、一覧に出すが選べず、「TUI で承認してください」とわけを出す。見ていない中身に署名させないため。

- `hidden_items` が 1 以上 (渡していないスレッドへの下書きなど)
- 切った本文 (`truncated`)・外した本文 (`body_omitted`)・`more_items`・`more_commits`・`more_push_runs` がある
- push のときに動くもののうち、リポジトリの中で決まったもの (印つき) がある (値を出さないので、見て確かめられない)
- 署名が合わずに保留になった操作の「承認し直す」(誰かが store に書き足した疑いがあるので、TUI で見る)

## 7. TUI・CLI・MCP の揃え

| できること | TUI | Web | CLI | MCP |
|---|---|---|---|---|
| 承認待ちの一覧 | 一覧・概要 | 一覧 | `status --json` (`totals.needs_you`・行の `mark`) | `get_status` |
| 承認の中身 | 確認の画面 | 承認の画面 | `approval show --json` | `get_approval` |
| 誰がどの入口で承認したか | 概要の送り出しの行 (`Web で承認` の印) | 結果 | `approval show` の `recorded.approved_by` (足す) | `get_approval` の同じ欄 |
| 承認 | ○ | ○ (本人確認) | × | × |
| 本人確認の鍵の登録・消す | ○ (`W`) | × | × | × |

- 承認は人の入口だけ (ADR 0100 の 3 のまま)。MCP の道具の一覧は変えない (`approve` を含む名前を作らない)。
- 足すのは `recorded.approved_by` (`user:tui` / `user:web`) だけ。store の列から読み、確かめていない値 (`signature_checked: false` のまま)。
- 層: `internal/domain/actor` (`UserWeb`・`webOps`)、`internal/webauthn` (新しい。確かめだけ、ファイル・ネットワークに触れない)、`internal/approvalkey` (`web-credentials.json` の読み書き)、`internal/app` (`ApprovalDigests`・`ApproveVerified`・`WebProof`)、`internal/webui` (新しい。HTTP サーバーと同梱の画面。`app` と `readmodel` と `webauthn` を使う。`github`・`gitrepo`・`store` を直に import しない)、`internal/wire` (`OpenWeb`)、`cmd/yugao` (`web`)、`internal/tui` (`W` の登録の画面)。

## 8. 決めること

| # | 決めること | おすすめ | ほかの案 |
|---|---|---|---|
| 1 | 起動の形 | **`yugao web`** (人の入口として TUI の `yugao` と並べる。`approve` の名前は CLI・MCP に作らない決まりと紛れる) | `yugao approve --web` |
| 2 | 対象のリポジトリ | **起動したリポジトリ 1 つ** (store も承認の指紋もリポジトリごと。まとめて承認は 1 リポジトリの中の複数の変更) | 横断の画面のように登録したリポジトリ全部。まとめての承認がリポジトリをまたぎ、作る量と確かめが増える (あとで足せる) |
| 3 | WebAuthn の確かめ | **自分で書く** (ES256・RS256 だけ、attestation は `none`、CBOR を読まない。200〜300 行、標準ライブラリだけ) | `go-webauthn/webauthn` を使う。CBOR・MDS の依存が増え、使わない機能が大きい |
| 4 | 起動の URL のトークン | **ブラウザに渡すだけで、端末には出さない** (起動した人のブラウザで開く。開けなければ `--print-url` で出す) | 端末にも出す。端末の出力を読めるエージェントに渡る (ただしトークンは守りの根ではない) |
| 5 | まとめての承認で 1 つが断られたとき | **ほかは承認する** (どれも見て署名した中身。結果を画面ごとに出す) | 1 つでも断られたら全部やめる。複数のトランザクションにまたがるので、先に承認したものを戻す仕組みが要る |
| 6 | Web で承認できない画面 (6.2) | **選べなくして TUI へ案内** | 渡していない文や設定の値も Web に出して承認させる。エージェントにも見える経路になる |
| 7 | 鍵の登録の確かめ | **TUI で `y`** (人の入口が根) | ブラウザだけで登録。エージェントが仮想の認証器を登録できる |

## 9. 残るもの

- **同じ OS ユーザーの、sandbox の外のプロセス**は、`config.toml`・`web-credentials.json`・`approval.key` を書けるので、自分の鍵を登録したことにできる。ADR 0100 の結果のとおり境界ではない。sbx の sandbox の中のエージェントは `$XDG_CONFIG_HOME` を書けず、ループバックにも届かない (sandbox のネットワークからホストの `127.0.0.1` には届かない前提。docs に書き、実装で確かめる)。
- **ブラウザを操作できるエージェント** (拡張・CDP) は、ページを開いて画面を選び「承認」を押せる。それでも Touch ID の確かめは人の指が要るので、利用者が自分で始めていない Touch ID のダイアログに指を置かなければ承認されない。docs に「自分で押していない Touch ID のダイアログには触れない」と書く。ページの見た目を書き換えて別の中身を見せることもできるが、challenge にはサーバーが作った指紋が入り、承認はサーバーのメモリの画面で行うので、ブラウザの見た目と承認の中身がずれるのは、利用者がその見た目を信じた場合だけ。Touch ID のダイアログの前に、サーバーが作った承認の一覧を `<dialog>` で出し直す (design-web.md 2 章)。
- WebAuthn の記録 (`web_approvals`) は送る前の確かめに使わない。DB を書けるプロセスが `approved_by` を `user:web` に書き換えても、送られるかは承認の鍵の HMAC だけで決まる (今と同じ)。
