# 設計: レビュアー (ユーザーとチーム) を指定する

Issue #31。PR を出す確認の画面 (第 1 段階の 3.7) と返信を送る確認の画面 (第 2 段階の 5.4) に「レビューを頼む」の段を足し、`requestReviews` を承認の関門 (指紋と署名) を通して送る。エージェントは案を置くだけ。

## 1. 流れ

```
エージェント ── propose_reviewers / yugao review reviewers ──▶ changes.proposed_reviewers (案。何も送らない)
設定 config.toml [review] reviewers ─────────────────────────┐
画面で打つ (+) ───────────────────────────────────────────────┤
                                                              ▼
確認の画面を開く: 名前を GitHub で node id に直す (読むだけ) ─▶ 段に並べる ─▶ y で承認
  PR を出す:   push_branch → create_pr → request_reviews (新しく足す 3 つ目)
  返信を送る:  push → 返信 → コメント → 解決 → request_reviews (今のもの。チームを足す)
```

GitHub に書くのは今までどおり送り出しの送る部品だけ。エージェントの道具はどれも GitHub に問い合わせない (`sync_reviews` のほかは今のまま)。

## 2. 名前の形と出どころ

### 2.1 形 (domain、`internal/domain/review` に `ReviewerName` を足す)

| 種類 | 形 | 比べ方 |
|---|---|---|
| ユーザー | `review.ValidLogin` (1〜39 文字の ASCII の英数字と、先頭でない `-`)。先頭の `@` は 1 つだけ落とす | 小文字にして比べる |
| チーム | `<org>/<slug>`。org は `ValidLogin`、slug は `^[A-Za-z0-9][A-Za-z0-9_-]{0,99}$` (先頭の `@` は 1 つだけ落とす) | 小文字にして比べる |

- 前後の空白は落とす。それ以外の空白・制御文字・`/` が 2 つ以上・空の slug は形が違うとする。ASCII だけなので、termsafe を通しても変わらないが、表示とエラーでは termsafe を通す (エラーに入れるのは 64 バイトまで切ったもの)。
- チームは org がリポジトリの持ち主 (`repo_meta` の owner) と大文字小文字を無視して同じものだけ使う。違えば「この組織のチームではありません」。
- 1 つの一覧 (案・設定・1 回の承認) は 15 まで (ユーザーとチームの合計)。重なり (小文字で同じ) は 1 つにまとめる。

### 2.2 出どころと初めの選択

| 出どころ | 書けるもの | 確認の画面の初めの選択 | 印 |
|---|---|---|---|
| エージェントの案 (`changes.proposed_reviewers`) | エージェント (と、DB を書ける sandbox) | **選ぶ** | `◆ agent の案` |
| 設定 `[review] reviewers` | 利用者 (`$XDG_CONFIG_HOME`、リポジトリの外) | 選ばない | `設定` |
| 画面で打った名前 (`+`) | 利用者 (`user:tui`) | 選ぶ | なし |
| 前にレビューした人 (返信を送る画面だけ) | GitHub | 今の決まり (第 2 段階 5.4) のまま | 今のまま |

- 案と設定の両方にある名前は 1 行にまとめ、案の印と選びを使う。
- 画面で入れ外ししても DB の案は変えない (今の `picked` と同じ。画面だけ)。
- 出さないもの: viewer 自身・PR の作者 (返信を送る画面)・今頼まれている人とチーム (返信を送る画面で、GitHub から読んだ `reviewRequests`。灰色で「頼み済み」と出し、選べない)。

## 3. 名前を id に直す (ghsync、読むだけ)

確認の画面を開くとき、出す候補 (2.2 の上 3 つ。15 + 50 まで) を 1 回の GraphQL の問い合わせで id に直す。別名 (`u0`・`t0` …) で並べ、変数で値を渡す (問い合わせの文に名前を埋めない)。

```graphql
query($u0: String!, $o: String!, $t0: String!) {
  u0: user(login: $u0) { id login }
  org: organization(login: $o) { t0: team(slug: $t0) { id slug } }
}
```

- 返った `id` は `github.ValidNodeID`、`login` は `ValidLogin`、`slug` は 2.1 の形を確かめ、問い合わせた名前と小文字で同じときだけ使う。違えば・`null` なら、その行は灰色で「GitHub にいません」(ユーザー) / 「チームを読めません」(チーム。`read:org` が無いときを含む。今の `scopesNote` を添える)。
- 表示する名前は GitHub が返した `login`・`<owner>/<slug>`。
- 画面で `+` を押して打った名前は、その場で同じ問い合わせを 1 件だけする (読むだけ。1 秒に 1 回まで)。つながらないときは打った名前を出さず、わけを出す。
- 問い合わせの結果は確認の画面のメモリにだけ持ち、DB に書かない (第 2 段階 6.2 と同じ)。
- 頼めるか (協力者か・チームにリポジトリの権限があるか) は前もって確かめない。GitHub が断れば送るときに `failed` (5.3)。

## 4. 承認に結ぶ

### 4.1 操作の中身 (`internal/domain/outbox`)

```go
type Reviewer struct { ID, Login string }              // 今のもの (json: id, login)
type TeamReviewer struct { ID, Slug string }           // Slug は "<org>/<slug>" (json: id, slug)

// 返信を送る承認: RespondPayload に足す
Teams []TeamReviewer `json:"teams,omitempty"`

// PR を出す承認の 3 つ目: 新しい payload
type RequestPayload struct {
    Owner, Name string                                   // json: owner, name
    Users []Reviewer        `json:"users,omitempty"`
    Teams []TeamReviewer    `json:"teams,omitempty"`
}
```

- ユーザーもチームも、承認のときに `ValidNodeID`・2.1 の形・数 (合計 1〜15) を domain の関数で確かめ、名前の小文字で並べ替えてから payload に入れる (同じ選びは同じバイトになる)。
- `RespondPayload.Teams` は `omitempty` なので、チームのない承認の payload と署名は今と同じバイト。

### 4.2 指紋

- 返信を送る承認の `request_reviews`: `own()` は今の `["request_reviews", [[id, login]…]]` に、チームがあるときだけ `[[id, slug]…]` を末尾に足す (チームのない承認の指紋は今と同じ)。全体 (`whole`) は今のまま。
- PR を出す承認の `request_reviews`: `RequestDigest(p, viewerID)` = `["request_reviews", "publish_pr", owner, name (小文字), viewerID, [[id, login 小文字]…], [[id, slug 小文字]…]]` の SHA-256。PR の題・本文・head は入れない。これらは同じ承認の `create_pr` の指紋が守り、PR ができたあとに head が進んでも依頼は止めない (第 2 段階の「前の操作が済んだことでは後ろを止めない」と同じ考え)。
- `create_pr` の `Fingerprint`・`CreatePayload` は変えない。レビュアーを選んでも選ばなくても、push と PR の作成の指紋・署名は今と同じ。

### 4.3 署名

- `SignedMessage`: `publish_pr` の承認でも、種類が `request_reviews` の操作は `yugao-approval-v2` (承認の種類と送り先を含む並び) で署名する。`push_branch`・`create_pr` は今のまま v1。
- `KindOf(publish_pr, request_reviews)` を真にする。store の CHECK も変える (6 章)。

### 4.4 承認のとき (`Publish.Approve`・`ApproveRespond`)

- 承認に渡すのは、確認の画面に出した行のうち選んだものの (id, 名前)。どちらの承認も、画面を開くときに作った候補 (メモリ) にちょうど同じ (id, 名前) があることを確かめ、無ければ積まない (TUI の外から id を混ぜない)。
- PR を出す承認: 選んだものが 1 つ以上なら seq 3 に `request_reviews` を積む。0 なら今と同じ 2 つ。
- 返信を送る承認: 今の `request_reviews` (0〜1) にチームを足す。1 回の承認の操作の数 (20 まで) は今のまま (依頼は何人でも 1 つ)。

## 5. 送る

### 5.1 GitHub (`internal/github`)

`RequestReviews(ctx, prID, users, teams []string)`。mutation に `teamIds: $t` を足す (`union: true` のまま)。合計 1〜50 (`MaxReviewers`)、すべて `ValidNodeID`。

### 5.2 PR を出す承認の 3 つ目

- 順番は push → 作成 → 依頼。作成が `done` になるまで送らない (`Next` の順のまま)。
- 送る前に確かめること (どれかが合わなければ `held`):
  1. 署名 (今の確かめ、いちばん先)。
  2. 指紋を payload と今の viewer から作り直して同じ。viewer が承認のときと違えば `held` (今と同じ)。
  3. 送り先の PR は、変更の PR の結び付き (`pr_link_sig` で署名したもの) から取る。結び付きの署名が合い、owner/name が payload と同じで、同じ承認の `create_pr` が `done` で、その `result.number` が結び付きの番号と同じこと。`create_pr` の `result` は署名の外なので、それだけでは使わない。
- 送れた: `done`。`pr_snapshots` の頼まれている人に足すのは、次の取り込みに任せる (今の第 2 段階の `request_reviews` の `done` と同じ扱いにそろえ、`requested` を真にする)。
- GitHub が断った (協力者でない・チームに権限がない など): `failed`。わけは GitHub のメッセージを `clip` して termsafe を通したもの。概要に「PR は出しました。レビューの依頼は送れませんでした: <わけ> (S で頼み直せます)」。
- 送り直してよい (`SafeToResend`。`union: true` なので二度届いても同じ)。照合はしない。

### 5.3 残った依頼の操作

PR を出す承認の `request_reviews` が `held`・`failed` のまま残ると、今の決まり (終わっていない操作があると新しい承認ができない) で返信を送る画面が開けなくなる。そこで:

- 返信を送る画面 (`S`) は、終わっていない操作が「`publish_pr` の承認の `request_reviews` の `held`・`failed`」だけなら開く。そのとき、その操作のレビュアーを (画面の候補として id を直したうえで) 初めから選んだ状態で出す。
- その画面で承認すると、同じトランザクションでその操作を `discarded` にする (今の「新しい承認で捨てる」と同じ)。
- 概要の `x` (捨てる) でも捨てられる (今のまま)。PR を出す確認の画面は PR を出したあとは開かないので、そこからの「承認し直す」はない。

## 6. store (マイグレーション 6)

```sql
-- outbox の CHECK に ('publish_pr', 'request_reviews') を足す。SQLite は CHECK を変えられないので、
-- 5 と同じ形で outbox_v3 を作って写し、名前を変える (列と索引は今のまま)。
ALTER TABLE changes ADD COLUMN proposed_reviewers TEXT NOT NULL DEFAULT '[]';
```

- `proposed_reviewers` は名前の文字列の JSON の配列 (`["octocat","amasok/core"]`)。書けるのは 7 章の道具だけ。読むときは `termsafe.Unmarshal` で読み、2.1 の形・数・org を確かめ直して、合わないものは落とす (DB に直に書かれたものもエージェントの案と同じに扱う。合わない数は画面に「案のうち n 件は形が違うので使いません」と出す)。4 KiB を超える値は全部使わない。
- 移行の前の写し (`backups/`) は今の仕組みのまま。

## 7. エージェントの道具 (MCP と CLI)

| 入り口 | 形 |
|---|---|
| MCP | `propose_reviewers { change?: string, reviewers: string[] }` (14 個目の道具。`Annotations: write`) |
| CLI | `yugao review reviewers [<change>] [--reviewer <名前>]... [--clear] [--json]` |

- 一覧を丸ごと置き換える (`[]`・`--clear` で消す)。返すのは `get_review` と同じ readmodel の変更 (`proposed_reviewers` の欄を足す)。
- 書き手は `agent:cli`・`agent:mcp:<名前>`。`actor.Can` の表に「案を置く」(エージェントだけ) を足す。TUI は案を書かない (画面の選びはメモリだけ)。
- 確かめ (どれかが合わなければ全部断り、何も書かない): 2.1 の形、15 まで、チームの org がリポジトリの持ち主と同じ、変更が `closed` でない。エラーは形の違う最初の 1 つを 64 バイトまで termsafe を通して出す。
- GitHub に問い合わせない (名前が実在するかは、確認の画面を開くときに分かる)。書き込みの回数の上限 (1 時間に 600) に数える。番は問わない (`open`・`published` のどちらでも置ける)。
- `next_action` の案内: PR を出す前と、渡す前に、頼みたい人がいれば `propose_reviewers` で置けること。置いても送られないこと。
- 名前に `request` を含まない (今の `request_review` はローカルの番の受け渡しで、別のもの)。道具の名前に `send`・`publish` などの禁じた語も含まない。

## 8. 信用できない入力のまとめ

| 入力 | 誰が書ける | 守り |
|---|---|---|
| エージェントの案 (MCP・CLI の引数) | エージェント | 2.1 の形・15 まで・org。GitHub に問い合わせない。初めは選ぶが、承認するのは人 (画面に `◆ agent の案` の印と名前の全部) |
| DB の `proposed_reviewers` | sandbox (`.git` を書ける) | 読むときに確かめ直す (6 章)。案と同じ扱いで、承認がなければ何も起きない |
| DB の outbox の `request_reviews` の行・payload | sandbox | 署名 (鍵はリポジトリの外) を最初に確かめる。書き足し・書き換えは `held` |
| DB の `create_pr` の `result` | sandbox | 送り先の PR には使わない。署名した PR の結び付きを使う (5.2 の 3) |
| 設定 `config.toml` | 利用者 (リポジトリの外) | 今の読み方 (普通のファイル・1 MiB まで)。`[review] reviewers` は 50 まで、2.1 の形。合わないと設定の読み込みのエラー (今の `validate` と同じ扱い) |
| GitHub の返す id・login・slug | GitHub | `ValidNodeID`・形・問い合わせた名前と同じか (3 章) |
| 画面で打った名前 | 利用者 | 2.1 の形。打った文字はそのまま問い合わせの変数にだけ使う |

- 承認の指紋と署名に入るのは: id と名前の両方 (4.2)。表示の名前だけ変えて別の id に送る、の書き換えは指紋と署名で止まる。
- 端末に出す名前は、ASCII の形を確かめたうえで termsafe を通す。
- トークンは今までどおり api.github.com にだけ送る。名前の問い合わせも同じクライアント。

## 9. 画面

### 9.1 PR を出す確認の画面

題と本文のあいだ (Asana の行の下) に段を足す。

```
 ── PR を出す ─────────────────────────────────────────────────────
  題      ログインの画面
  draft   しない (D で切り替え)
  Asana   ☑ https://app.asana.com/0/0/1203455468597469  (t で外す)
 ── レビューを頼む (2) ─ r で選ぶ ─ + で足す ─────────────────────
  [✓] octocat            ◆ agent の案
  [✓] amasok/core        ◆ agent の案   チーム
  [ ] hubot              設定
  [ ] amasok/infra       設定           チーム
      ghost              ◆ agent の案   GitHub にいません
 ── 本文 (全文) ───────────────────────────────────────────────────
   ...
 ─────────────────────────────────────────────────────────────────
  y 承認して送る  e 題と本文  D draft  t Asana  r レビュアー  + 足す  m 生の文字  esc 戻る
```

- `r` で段に入り、`j`/`k` で動き、`space` で入れ外し、`esc` で段から出る (段の外の `j`/`k` は今のスクロール)。
- `+` で 1 行の入力欄を開き、`octocat` か `amasok/core` を打って `enter`。形が違えば入力欄にわけを出す。
- 候補が 1 つもないときは、段の見出しだけ出す (`+` で足せる)。
- 送ったあとの進み具合: `push ✓ → PR #15 ✓ → レビューの依頼 ✓`。

### 9.2 返信を送る確認の画面

今の「レビューの再依頼」の段を「レビューを頼む」にし、同じ形の行を足す。前にレビューした人の行は今の決まりと印 (`変更の依頼` など・「未対応が 1 件残る」) のまま。`space` は今と同じ。`+` を足す。頼み済みの人とチームは灰色で「頼み済み」。

- 開く条件: 今の「送るものも push するものもない」ときは開かない、を「送るもの (選べる候補を含む) も push するものもない」ときは開かない、に変える。案か設定の候補が 1 つでもあれば開く。開いて何も選ばずに `y` なら「送るものがありません」と出して積まない。

## 10. テスト

- domain: 2.1 の形 (39/40 文字、先頭の `-`、`@` 2 つ、`a/b/c`、空の slug、制御文字、全角、前後の空白)、15/16 件、重なり、org の違い。`RequestDigest` が並びの順で変わらない・id か名前のどちらを変えても変わる。チームのない `RespondPayload` の JSON と `own()` が今と同じバイト (前に積んだ承認が `held` にならない)。`SignedMessage` で `publish_pr` の `push_branch`・`create_pr` が今と同じバイト、`request_reviews` は v2。
- store: 移行 6 の前後で outbox の行が同じ、`('publish_pr','request_reviews')` が入り、`('merge_pr','request_reviews')` は CHECK で断られる。
- ghsync / github: 偽の GitHub に `user`・`organization.team` の問い合わせと `requestReviews` の `teamIds` を足す。名前の違う login が返る・`null`・不正な id は使わない。
- app (PR を出す): 選んで承認すると偽の GitHub に push → `createPullRequest` → `requestReviews` (users と teams) の順に届く。選ばなければ `requestReviews` は届かず、操作は 2 つで指紋と署名は今と同じ。画面の候補にない id を承認に渡すと積まない。DB の outbox の依頼の payload の id を書き換えると `held` で届かない。`create_pr` の `result.number` を書き換えても、結び付きと違えば `held`。GitHub が依頼を断ると `failed` で、PR はできている。PR を作ったあとに head を進めても依頼は届く。
- app (返信を送る): チームを足して承認すると `teamIds` が届く。依頼だけでも開いて送れる。`publish_pr` の依頼が `failed` のとき `S` が開き、承認でそれが `discarded` になり、新しい依頼が届く。
- エージェント: `propose_reviewers` と CLI が同じ形を返す。16 件・形の違う名前・別の組織のチームを断り、何も書かない。どの道具でも偽の GitHub に何も届かない (今の「承認なしでは何も届かない」に道具を足す)。DB の `proposed_reviewers` に形の違う名前と 4 KiB を超える値を書いても、画面に出ない。
- 設定: `[review] reviewers` の 51 件・形の違う名前は読み込みのエラー。
- TUI: 段の入れ外し・`+`・灰色の行は選べない・`y` で渡る値。

## 11. 決めること

| # | 決めること | おすすめ | ほかの案 |
|---|---|---|---|
| 1 | エージェントの案を初めから選ぶか | **選ぶ** (案を置くのはそのため。送る前に人が画面で見て承認する) | 選ばない (毎回人が入れる。安全だが手間) |
| 2 | 設定の候補を初めから選ぶか | **選ばない** (設定はリポジトリをまたぐ 1 つの一覧なので、どのリポジトリでも同じ人に頼んでしまう) | 選ぶ。設定に `default = true` のような印を付ける |
| 3 | PR を出すときの依頼の送り方 | **同じ承認の 3 つ目の操作** (1 回の `y` で済む。PR ができてから送る) | PR を出したあとに `S` で別に承認する (今のまま。手間が残る) |
| 4 | 上限 | **1 回の承認・案は 15、設定は 50** | GitHub の上限まで |
| 5 | エージェントの道具の名前 | **`propose_reviewers`** / `yugao review reviewers` | `update_description` に `reviewers` の引数を足す |

## 12. 残る確かめ

- 本物の GitHub で (リーダーがユーザーに確かめてから、確認用のリポジトリで): draft の PR に `requestReviews` で頼めるか、チームの依頼に要るトークンの権限、協力者でない人を頼んだときの断り方。
