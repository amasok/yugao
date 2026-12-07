# 設計: 手元のブラウザから本人確認つきで承認する (`yugao web`)

Issue #57 の案 B。画面のモック・API・鍵の登録の画面・手元の Web サーバーの守りの表・テストは design-web.md。ADR の案は `docs/design/adr/0112-web-approval-with-user-verification.md`。

## 1. 入口と起動

```
$ yugao web            # 起動したリポジトリの承認待ちを出す
yugao web: ブラウザで開きました (15 分なにもしなければ止まります。ctrl+c で止める)
```

- `cmd/yugao` のサブコマンド `web` (`internal/cli` には置かない。`internal/cli` の書き手は常に `agent:cli`)。起動したリポジトリ 1 つが対象 (8 章の 2)。リポジトリでないフォルダでは断る。
- 起動の条件 (どれかが欠ければ、何も待ち受けずに文を出して終了コード 2):
  1. `config.toml` に `[web_approval] enabled = true` がある (既定は無効)。`config.toml` は `$XDG_CONFIG_HOME/yugao/` にあり、sbx の sandbox からは書けない。
  2. 本人確認の鍵が 1 つ以上登録されている (3.1)。無ければ「TUI の `W` で登録してください」。
  3. 承認の鍵 (`approval.key`) が今の確かめ (シンボリックリンク・持ち主・0600・リポジトリの外) を通る。
- 起動したら `http://localhost:<port>/?t=<トークン>` を既定のブラウザで開く (`internal/browser` に、ループバックの http だけを開く `OpenLoopback` を足す。`Open` は https だけのまま)。端末にはトークンを出さない (`--print-url` のときだけ出す。8 章の 4)。
- 止まるとき: `ctrl+c`、状態を変える要求 (`POST`) が 15 分ないとき、store の版が合わなくなったとき。止まると、メモリの中の画面・challenge・トークンはすべて捨てる。
- 同時に動かせる `yugao web` は 1 リポジトリに 1 つ (`<共通ディレクトリ>/yugao/web.lock`)。TUI とは同時に動いてよい (送り出しは `send.lock` で 1 つずつ)。

エージェントが `yugao web` を動かすことはできる。それでも本人確認 (3 章) がなければ何も承認できないので、起動そのものは守りにしない。

## 2. 書き手 `user:web`

ADR 0101 の「結果」の「承認できるのは書き手の種類が user のもの」と「どの入口が user を名乗れるか」を分けて決め直す (ADR 0112 の案)。

- `actor.UserWeb = "user:web"` を足す。`Kind()` は `user`。
- **`user:web` にできるのは、承認の 4 つと、その用意だけ**: `OpApprove`・`OpApproveRespond`・`OpApproveMerge`・`OpApproveReview` と、確認の画面を作るときに `Prepare*` の中で行う読み直し (`OpRefresh`) と送る前の取り込み (`ReadForSend`・`keepMine`。`OpSync` のうち承認の用意の分)。用意で書く記録の書き手は `user:web`。ほかの `KindUser` の操作 (渡す・取り戻す・解決・開き直し・閉じる・下書きの編集・送るものの選び・`sync_reviews` 相当の取り込み・早送り・登録・送り直し・捨てる) は `user:tui` だけ。`Can` は `user:web` のとき許す操作の集合 (`webOps`) で絞る。

| 操作 | user:tui | user:web | agent:* |
|---|---|---|---|
| 承認 (PR を出す・返信を送る・merge・ほかの人の PR のレビュー) | ○ | ○ (本人確認つき) | × |
| 確認の画面を作るときの読み直し・送る前の取り込み | ○ | ○ (承認の用意だけ) | 今のまま |
| 送り出しの再試行・捨てる | ○ | × | × |
| 解決・開き直し・閉じる・渡す・取り戻す・送るものの選び・早送り | ○ | × | × |
| ほかの行 (コメント・頼む・対応済み) | 今のまま | × | 今のまま |

- **`IsUser()` で決めている箇所を洗い出す**: `Can` を通らずに `IsUser()` で決めている箇所 (`internal/app` の `reply.go`・`cross.go`・`theirs.go`・`sync.go` の force、`internal/domain/review` の `thread.go`・`reply.go`) は、`user:web` を TUI と同じに扱ってしまう。段 1 で 1 つずつ、`== actor.UserTUI` に替えるか `user:web` を許すかを決める。決めの原則: 承認の用意で通る道 (画面を作る読み) だけ許し、書く操作は `UserTUI` に限る。下書きの書き手の判定 (`cm.Author.IsUser()`・`WrittenBy.IsUser()`) は記録の読みなので kind のままでよい (`user:web` は下書きを書かない)。
- **名乗れる入口**: `user:web` は `internal/webui` だけ、`user:tui` は `internal/tui` だけ。archtest で `actor.UserWeb`・`actor.UserTUI` を参照してよいパッケージを、その入口と、書き手を確かめる `internal/app`・`internal/domain/actor` に固定する。
- **承認の口**: `user:web` の承認は `internal/app` の `ApproveVerified(ctx, by, preview, proof)` からだけ。`proof` (`app.WebProof`) は 4.3 の確かめを通ったときだけ作れる (欄は外に出さない)。`ApproveVerified` は `by == user:web` でなければ、今の `Approve*` は `by == user:web` なら断る。
- store: `outbox.approved_by` の CHECK を `IN ('user:tui','user:web')` に替えるマイグレーション (表の作り直し)。

## 3. 本人確認 (WebAuthn)

### 3.1 鍵の登録は TUI から

本人確認の鍵 (passkey) の登録は、人の入口である TUI からだけ始められる。

1. TUI の一覧で `W` を押すと、鍵の画面 (design-web.md 4 章) が開く。`a` で、TUI が登録専用の手元の Web サーバー (守りは `yugao web` と同じ、登録の API だけ) を立てて、ブラウザで登録のページを開く。
2. ブラウザで `navigator.credentials.create` (`userVerification: "required"`、`attestation: "none"`、`pubKeyCredParams` は ES256 (-7) と RS256 (-257)、`excludeCredentials` は登録済みの鍵) を呼ぶ。ページは `navigator.webdriver` が真なら呼ばずに断る (自動操作の印。完全な守りではない)。
3. サーバーは clientDataJSON の type・challenge・origin、authenticatorData の rpIdHash・UP と UV の旗、公開鍵 (ブラウザの `getPublicKey()` の SPKI。P-256 か 2048 ビット以上の RSA だけ) を確かめる。attestation が `none` なのでこれらは認証器の自己申告で、続けて**新しい鍵で `get` (UV つき) をもう 1 回求め**、その署名が SPKI の公開鍵で合うことを確かめる。
4. 1 回の登録の画面で受け付けるのは 1 つだけ。次のどれかが来たら、その登録を取り消す (保存しない): 2 つ目の登録、トークンの 2 回目の使用、cookie のない要求、CSRF・Origin の合わない要求。
5. TUI は鍵の id の先頭 8 桁・受け付けた時刻と、「**OS の Touch ID (指紋) の画面が出て、指を置きましたか。出なかった・置いていないなら n**」を出し、`y` のときだけ保存する。AAGUID から引いた認証器の名前は自己申告なので「(申告)」と付けて出す。

- **残る穴 (8 章の 7、9 章)**: ブラウザを自動で操作できるエージェント (CDP・拡張の `chrome.debugger`) は、登録のページに仮想の認証器を差し込める。そのとき OS の Touch ID の画面は出ないので、5 の問いで利用者が気づくことに頼る。docs に「登録の間は、自動操作の拡張と remote debugging を止める」と書く。
- 置き場所: `$XDG_CONFIG_HOME/yugao/web-credentials.json` (0600、承認の鍵と同じ確かめ)。鍵ごとに `id`・`public_key` (SPKI)・`alg`・`sign_count`・`aaguid`・`created_at`。秘密は入らない。ファイルには承認の鍵で、用途の印 `yugao-web-credentials/v1` を前に付けた HMAC を付ける (送り出しの署名と分ける)。合わなければ Web の承認は起動せず、動いていれば断る。
- 読み書きはロック (`web-credentials.lock`) の中で、読み直してから行う。`UpdateSignCount` はある id の count だけを大きい方に上げ、ない id は足さない (TUI で消した鍵を書き戻さない)。
- 消す: TUI の鍵の画面で `x`。CLI・MCP には登録・消す口を作らない。
- RP ID は `localhost`、origin は `http://localhost:<port>` (port は起動ごとに変わる)。`localhost` の passkey はほかの手元のアプリとも RP ID を分け合うので、origin を必ず確かめる。

### 3.2 承認のときの確かめ

`navigator.credentials.get` (`userVerification: "required"`、`allowCredentials` は登録した鍵、`timeout` 60 秒) の結果を、次の順に確かめる。どれかが合わなければ何も承認しない。

1. challenge が、このサーバーがこの承認のために作った一度きりの値で、2 分以内で、未使用 (使ったらすぐ消す。成否によらない)。
2. clientDataJSON の `type` が `webauthn.get`、`origin` がこのサーバーの origin とちょうど同じ、`crossOrigin` が真でない。
3. authenticatorData の rpIdHash が `SHA-256("localhost")`、UP と UV の旗が立つ。
4. 鍵の id が、**この確かめのときにファイルから読み直した**登録の鍵のどれかで、その公開鍵で `authenticatorData || SHA-256(clientDataJSON)` の署名が合う (起動のときの一覧は使わない。TUI で消した鍵はすぐ使えなくなる)。
5. sign count: 保存した値より大きいか、両方 0 (Apple の passkey は 0 のまま)。それ以外 (同じで 0 でない・小さい) は断り、「鍵が写された疑い」を出す。大きければ保存し直す (3.1 のロック)。

確かめは自分で書く (`internal/webauthn`、標準ライブラリだけ。CBOR は読まない)。8 章の 3。`webauthn.Result` の欄は外に出さず、作れるのは `VerifyAssertion` だけ。

## 4. 承認の流れ

### 4.1 画面を作る

- 一覧を開くと、サーバーは起動したリポジトリの変更ごとに、TUI が今開ける確認の画面 (approval-show の design.md 3.3) を、TUI と同じ 2 つの段 (`Prepare*`) で作る (書き手 `user:web`、2 章)。
- 作った画面のデータ (`PublishPreview` など) はサーバーのメモリに置き、画面ごとに乱数の id を付ける。id には、(1) 承認の指紋の全体 (`app.ApprovalDigests(preview)`、承認と同じ計算) と (2) ブラウザに出した画面の JSON 全体の SHA-256 と (3) その変更の記録された最後の承認の id を結ぶ。ブラウザに渡すのは id と中身 (6 章) と指紋の先頭 12 桁だけ。
- **利用者の選びは TUI の初めの選びのまま** (spec pr-publish「確認の画面の初めの選択と見せ方」と同じ値): merge の方法・レビューの判定と送り方・送る返信・draft・タスクのリンク・レビュアー。Web の画面はこれらの値を出し、変えたいときは「TUI で承認してください」と案内する (8 章の 8)。
- GitHub に届かないときは、その画面を「GitHub に届かないので作れません」として出し、選べない。

### 4.2 選んでまとめて承認する

```
ブラウザ                               yugao web                              認証器
  選んだ画面の id を送る ─────────────▶ 1. 画面を作り直し、id に結んだ 3 つと比べる
                                        2. 承認できる画面か確かめる (6.2)
                                        3. challenge を作る
  ◀──────── challenge と、承認する画面の一覧 (題・種類・指紋 12 桁)
  サーバーの一覧を <dialog> に出し「Touch ID で承認」
  navigator.credentials.get ─────────────────────────────────────────────▶ 指で確かめる
  assertion を送る ───────────────────▶ 4. 3.2 の確かめ
                                        5. 画面ごとに承認 (ApproveVerified)
                                        6. 送り出しを動かす
  ◀──────── 画面ごとの結果
```

- **challenge の元** (`ChallengeInput`) は JSON の配列 `["yugao-web-approval/v1", <乱数 32 バイトの base64url>, <リポジトリの owner/name>, [[<変更の id>, <種類>, <承認の指紋の全体>], …]]` (変更の id の順)。challenge はその SHA-256。承認の指紋の全体は、その画面で積む操作の指紋を seq の順に並べた SHA-256 (approval-show の design.md 5 章と同じ計算)。
- 1 では、作り直した画面の指紋・出した JSON の SHA-256・最後の承認の id のどれかが id に結んだ値と違えば、その画面を外して「中身が変わりました。見直してください」と返す (指紋に入らない CI・mergeable・注意の変化も、見ていないものとして外す。TUI が先に承認したときも外れる)。
- ブラウザから受け取るのは画面の id の集合と assertion だけ。指紋・中身・書き手・選びを受け取る欄はない (spec approval-report の「外から渡された指紋で承認しない」)。
- 1 回で選べるのは 20 画面まで、**1 つの変更から 1 画面だけ** (同じ変更の返信と merge は続けて承認できない。2 つ目は送り出しの途中で開けない)。merge の画面を含むときは、確認の一覧の先頭に「merge を含みます」と出す。

### 4.3 承認と記録

- 5 では、画面ごとに `ApproveVerified(ctx, user:web, preview, proof)` を呼ぶ。`proof` は、確かめた `webauthn.Result` (clientDataJSON の challenge を含む) と `ChallengeInput` から `app.NewWebProof` が作る。`ApproveVerified` は (1) `ChallengeInput` の SHA-256 が確かめた challenge と同じ (2) この画面の (変更, 種類) が items にある (3) トランザクションの中で今の store と git から作り直した指紋の全体が、items のその値と同じ、をすべて確かめてから承認する。違えば承認しない (「承認のあとに変わりました」)。
- 画面ごとに別のトランザクションで承認する。1 つが断られても、ほかは承認する (8 章の 5)。結果は画面ごとに出す。
- 記録: 操作の行の `approved_by = 'user:web'`。承認の鍵の HMAC は今までどおり付ける (送る前の確かめは今のまま。ADR 0100 の 7)。WebAuthn の結果は表 `web_approvals` (承認の id・鍵の id・`ChallengeInput` の JSON・clientDataJSON・authenticatorData・署名・時刻) に残す。記録から何を承認したかを確かめ直せる。送る前の確かめには使わない (同じ OS ユーザーなら承認の鍵も読めるので、守りが増えない)。
- 承認と送り出しは要求の ctx ではなくサーバーの ctx で動かす (ブラウザを閉じても途中で止めない)。結果はサーバーが持ち、`GET /api/results/<session>` で取り直せる。オフラインなら積んだまま (TUI を開いたときか `r` で送る)。

## 5. 手元の Web サーバーの守り (要点)

表と理由は design-web.md 5 章。

- `127.0.0.1` と `::1` だけで待つ。`Host` はちょうど `localhost:<port>`。
- 起動ごとの乱数のトークンを、最初の `GET /?t=` で `HttpOnly`・`SameSite=Strict` の cookie `yugao_<port>` に移す (名前に port を入れて、同時に動く 2 つのサーバーで上書きしない)。トークンは 1 回だけ。比べは `subtle.ConstantTimeCompare`。
- `POST` は Origin・CSRF のトークンのヘッダー・`Content-Type: application/json`・`Sec-Fetch-Site` を求める。CORS のヘッダーを出さない。
- 中身は `textContent` だけで描き、CSP で同梱の資源だけを許す。

## 6. 見せる中身と、Web で承認できないもの

### 6.1 中身

- 画面の中身は `readmodel.Approval` の `screens[]` の要素 (`ApprovalOf` で写す) に、**Web だけ出す GitHub の段の欄** (`github`) を足したもの (`readmodel.WebScreen`)。足すのは、今の欄の表 (`internal/readmodel/approval_test.go`) で `fieldGitHub`・`fieldScreen` (出さない) の欄のうち承認の判断に要るもの: head と base と head の oid、merge の判定・CI の状態と落ちたもの・mergeable・承認した人、返信の画面の `Unshown`・pending review、注意 (`Warnings`)。欄の表に区分 `fieldWeb` を足し、テストで固定する。
- 見せる範囲は approval show と同じ (エージェントに見える範囲。`hidden_items`)。`yugao web` はエージェントも起動できるので、渡していない文を Web に出すと、その経路でエージェントに漏れる。

### 6.2 Web で承認できない画面

一覧に出すが選べず、「TUI で承認してください」とわけを出す。見ていない中身に署名させないため。

- `hidden_items` が 1 以上
- 切った本文 (`truncated`)・外した本文 (`body_omitted`)・`more_items`・`more_commits`・`more_push_runs` がある
- push のときに動くもののうち、リポジトリの中で決まったもの (印つき) がある (値を出さないので見て確かめられない)
- 署名が合わずに保留になった操作の「承認し直す」
- GitHub に届かず GitHub の段を作れない

「中身を開いた画面だけ選べる」はページの振る舞い (サーバーでは確かめない)。

## 7. TUI・CLI・MCP の揃えと層

| できること | TUI | Web | CLI | MCP |
|---|---|---|---|---|
| 承認待ちの一覧 | 一覧・概要 | 一覧 | `status --json` | `get_status` |
| 承認の中身 | 確認の画面 | 承認の画面 | `approval show --json` | `get_approval` |
| どの入口で承認したか | 概要 (`Web で承認`) | 結果 | `recorded.approved_by` (足す) | 同じ欄 |
| 承認 | ○ | ○ (本人確認) | × | × |
| 本人確認の鍵の登録・消す | ○ (`W`) | × | × | × |

- MCP の道具の一覧は変えない。足すのは `recorded.approved_by` だけ (store の列から読む。`signature_checked: false` のまま)。
- **層**: `internal/webauthn` は common の層 (標準ライブラリだけ、ファイル・ネットワークに触れない)。`internal/webui` は入口の層 (`app`・`readmodel`・`webauthn` と `internal/browser` を使う。`github`・`gitrepo`・`store`・`approvalkey` を import しない)。鍵のファイルは `app` のポート `WebCredentials` (読み直し・保存・消す・sign count) を `approvalkey` が満たし、`wire` でつなぐ。TUI の登録のサーバーは、入口どうしの import を避けるため、`wire` が作る `app.WebRegistrar` (登録のサーバーを立てて結果を返すポート、`webui` が満たす) を `cmd/yugao` が TUI に渡す (`Asker` と同じ渡し方)。
- **archtest**: `Prepare*`・`ReadForSend` を tui と app のほかに webui にも許す。`ApproveVerified`・`NewWebProof` は webui だけ、`Approve*` は tui のまま、`VerifyAssertion`・`VerifyRegistration` は app (webui を通して) だけ、`WebCredentials` の保存と消すは tui の登録の流れだけ。

## 8. 決めること

| # | 決めること | おすすめ | ほかの案 |
|---|---|---|---|
| 1 | 起動の形 | **`yugao web`** (`approve` の名前は CLI・MCP に作らない決まりと紛れる) | `yugao approve --web` |
| 2 | 対象のリポジトリ | **起動したリポジトリ 1 つ** (まとめての承認は 1 リポジトリの中の複数の変更) | 登録したリポジトリ全部。作る量と確かめが増える (あとで足せる) |
| 3 | WebAuthn の確かめ | **自分で書く** (ES256・RS256、attestation `none`、CBOR を読まない。標準ライブラリだけ) | `go-webauthn/webauthn`。CBOR・MDS の依存が増える |
| 4 | 起動の URL のトークン | **ブラウザに渡すだけ** (`--print-url` のときだけ端末に出す) | 端末にも出す |
| 5 | まとめての承認で 1 つが断られたとき | **ほかは承認する** (どれも見て署名した中身) | 全部やめる。先に承認したものを戻す仕組みが要る |
| 6 | Web で承認できない画面 (6.2) | **選べなくして TUI へ案内** | 隠した文や設定の値も Web に出す。エージェントにも見える経路になる |
| 7 | 登録のときの、ブラウザの自動操作の穴 (3.1) | **受け入れて、TUI の問い・`navigator.webdriver`・取り消しの合図・docs で狭める** (Mac の passkey は attestation を出さないので、技術では塞げない) | attestation を求め、ハードウェアのセキュリティキーだけにする。Touch ID が使えなくなる |
| 8 | Web での利用者の選び (merge の方法・レビューの判定など) | **TUI の初めの選びのままだけ承認でき、変えるなら TUI** (受け取る欄がなく、守りが簡単) | begin で選びを受け取り、許す値の中か確かめて当て、指紋を作り直す。作る量と確かめが増える (あとで足せる) |

## 9. 残るもの

- **同じ OS ユーザーの sandbox の外のプロセス**は、`config.toml`・`web-credentials.json`・`approval.key` を書けるので、自分の鍵を登録したことにできる (ADR 0100 の結果のまま)。sbx の sandbox の中のエージェントは `$XDG_CONFIG_HOME` を書けず、ホストのループバックにも届かない前提 (docs に書き、実装で確かめる)。
- **ブラウザを自動で操作できるエージェント**は、登録のときに仮想の認証器を差し込める (3.1、8 章の 7)。登録が済んだあとの承認では、仮想の認証器は登録した鍵の秘密鍵を持たないので通らない。承認の画面を開いて押すことはできるが、利用者が自分で始めていない Touch ID のダイアログに指を置かなければ通らない。docs に「自分で押していない Touch ID のダイアログには触れない」「PIN・パスワードで確かめる認証器より指紋を使う (画面を操作するエージェントに打たれうる)」と書く。
- ページの見た目を書き換えて別の中身を見せることもできる。承認はサーバーのメモリの画面で行い、Touch ID の前の `<dialog>` はサーバーが返した一覧から描く。
- `OpenLoopback` の `open <URL>` の引数のトークンは、同じ OS ユーザーなら `ps` で見える (守る範囲の外。トークンは守りの根ではない)。
- `web_approvals` は送る前の確かめに使わない。DB を書けるプロセスが `approved_by` を書き換えても、送られるかは承認の鍵の HMAC だけで決まる (今と同じ)。
- Safari の `http://localhost` での WebAuthn は実装のときに確かめ、docs に書く。
