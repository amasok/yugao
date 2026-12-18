# 設計: 送ったものの URL と、GitHub の新着のカーソル (`hub-feed`)

Issue #214 (1 章) と #215 (2 章) を 1 つの変更にまとめる。どちらも Issue のコメントで質問者と合意した推し案のとおりで、ここはその形と、合意で決めていない細かいところを決める。store の移行は無い。

## 1. 記録された操作の `url` と `pending` (#214)

### 1.1 出す所と形

`approval show --json` と MCP の `get_approval` の `recorded.ops[]` の 1 件ごとに、次のどちらかを足す (版 1・2 とも。キーを足すだけなので `schema_version` は変えない)。

| キー | 出す時 |
|---|---|
| `url` | 操作が `done` で、GitHub に見えるものを作り、その場所の印が取り出せたとき |
| `pending: true` | 操作が `done` で、保留中のレビューに積んだまま、まだ提出されていないとき (`url` は出さない) |

どちらも無い操作 (push・PR の作成・解決・レビュアーの依頼・merge・題と本文の書き換え・保留中のレビューを作る `pending_review`・まだ送っていないもの・印が取り出せないもの) は今のまま。1 つの承認に返信とコメントがいくつあっても、1 件ごとに付く。

```json
"recorded": {"kind": "respond_pr", "approved_by": "user:tui", "signature_checked": false, "fingerprint": "…",
  "ops": [
    {"op": "push_branch", "state": "done", "attempts": 1, "fingerprint": "…"},
    {"op": "reply_thread", "state": "done", "attempts": 1, "fingerprint": "…",
     "url": "https://github.com/acme/api/pull/42#discussion_r1234567"},
    {"op": "comment_pr", "state": "done", "attempts": 1, "fingerprint": "…",
     "url": "https://github.com/acme/api/pull/42#issuecomment-7654321"}]}
```

保留中のレビューに積んだ返信:

```json
{"op": "review_thread", "state": "done", "attempts": 1, "fingerprint": "…", "pending": true}
```

`approval_sent` の行 (events) は今のまま。hub は `approval_sent` を見たら `get_approval` を読む (合意の 3A)。

### 1.2 `url` の組み直し

store の URL (`outbox` の操作の結果 `Result.URL`) は sandbox から書き換えられる前提なので、そのまま出さない。読むときに、次の 3 つだけから組み直す。

1. **owner/name**: 登録 (`repos.toml`、無ければ `folders.toml`) のこのリポジトリの `github`。照らし方は `get_status` の `reviews` と同じ `wire.registeredRepo` (共通ディレクトリが 1 項目の `path` と同じファイル。2 項目なら無し)。store の `repo_meta` も、操作の payload の `owner`・`name` も使わない。
2. **PR の番号**: 変更の `pr_number` (`changes`)。0 以下なら無し。操作の payload に PR の番号 (`Number`) があり、それと違うときも無し (つなぎ直したあとに別の PR を指さないため)。
3. **印**: store の URL (1.3 の「印の出どころ」) から取り出した断片。取り出し方は、512 バイト以下・`https://github.com/` で始まる・`#` がちょうど 1 つ・`#` の後が `pullrequestreview-数字`・`discussion_r数字`・`issuecomment-数字` (数字は 1〜20 桁。今の `review.fragmentRE`) のどれかに丸ごと当たる、のすべてを満たすときだけ。URL の道筋 (owner・name・番号) は見ない (リポジトリの名前を変えたあとでも、1 と 2 で組むので同じ所を指す)。

3 つがそろったときだけ `https://github.com/<owner>/<name>/pull/<番号>#<印>` を出し、どれかが欠ければ `url` を出さない。組むのは `internal/domain/review/ghurl.go` に足す `CommentMark(u string) string` (印か "") と、今の `PullURL` を使う `CommentPlace(owner, name string, number int, mark string) string` (形の違う値なら "")。

**書き換えられた store で起きうること**: 印を別の数字に書き換えると、同じ PR のページの中の別の場所 (か、無い場所) を指す。PR のページの外 (別のリポジトリ・別のホスト) は指さない。PR の番号は store の `changes.pr_number` なので、これと payload の番号を両方書き換えると、登録したリポジトリの別の PR を指しうる (approval show は署名を確かめないので防げない。`signature_checked: false` のとおり)。指紋と同じく、署名を確かめていない記録であることは `recorded.signature_checked: false` のまま示す。

### 1.3 保留中かどうか

保留中のレビューに積んだものは、ほかの人に見えないので `url` を出さない (合意の 2)。積んだかどうかと、そのあと提出されたかは次で決める。

- **積んだ操作**: 送る側が「積んだ」と記録するものと同じ (`respond_send.go` の `stacked := o.Kind == KindReviewBody || ap.Pending || o.Result.Pending`、`review_send.go` の `stacked := o.Kind != KindSubmitReview`)。2 か所の決まりを 1 つの関数 (`outbox.Stacked(o Op) bool`、`internal/domain/outbox`) にまとめ、送る側と読む側で共有する (食い違わないため)。
- **提出されたか**: 操作の `Result.NodeID` が、取り込んだ GitHub のコメント (変更のスレッドのコメントと会話のコメント。`loadView` が読む `CommentsOfChange` の `GH.NodeID`) にあれば提出済み。取り込みが提出を見たかの決め方 (`sync_plan.go` の `planPending` の `submitted`) と同じ集まりで、`gh_replies` の行の有無に頼らない (下書きが送る前に変わって行が無いときも、提出を取り込めば提出済みになる)。
- **届かなかったか**: 提出済みでなく、`gh_replies` に `posted_node_id` が `Result.NodeID` と同じで `on_pending` が `GonePending` の行があれば、届かなかったもの。

| 操作 | 出すもの |
|---|---|
| 積んでいない | 印があれば `url` |
| 積んだ・提出済み | 印があれば `url` |
| 積んだ・届かなかった | どちらも出さない |
| 積んだ・そのほか | `pending: true` |

**印の出どころ**: まず操作の `Result.URL`。積んだ操作で、それに印が無いとき (保留中のレビューの本文 `review_body` の結果は URL を持たない。`ghsync/pending.go`) は、提出済みなら、同じ node id の取り込んだコメントの URL (取り込むときに `CheckCommentURL` で組み直してある。レビューの本文は `#pullrequestreview-数字`) から取る。どちらの値も 1.2 の取り出し方だけを通す。これで、保留中のレビューを提出したあとは、レビューそのものの `url` も出る。

hub は `pending: true` を見たら、利用者が GitHub で提出して yugao が取り込んだ (`sync_reviews`・TUI の同期) あとに読み直せば `url` を得る (質問者のコメントの「`pending: false` になった後の再読」)。キーは `pending: true` のときだけ出し、`false` は出さない。

読むのは `ApprovalShow.show` の Tx の中で、`loadView` の読んだコメントと `RepliesOfChange(c.ID)` を 1 回。node id → URL と node id → `on_pending` の表にして `readmodel.ApprovalOfLinked` に渡す。

### 1.4 CLI の `--json` なし

`yugao approval show` (`--json` なし) の「最後の承認」の行の下に、`url` のある操作を 1 行ずつ (`  返信 https://github.com/…#discussion_r…`、10 行まで・超えたら「ほか n 件」)、`pending: true` の数を 1 行 (`  保留中のレビューに積んだもの n 件 (提出すると URL が出ます)`) 出す。文は組 (`i18n.New`) で書く。

### 1.5 決まりの文を直す

「URL を出さない」を「store の URL をそのまま出さない」に直す: `docs/cli.md` の approval show の節 (`署名・鍵の値・PR の URL は出しません` → `署名・鍵の値・store の URL はそのまま出しません。recorded.ops[].url は 1.2 で組み直したもの`)、`docs/mcp.md` の `get_approval`、英語版、`openspec/specs/approval-report` (specs の差分)。`events` の行の「URL を出さない」は今のまま (#214 では行を変えない)。`create_pr` の PR の URL は記録に出さない (印が無い。番号は `change.pr_number`)。

## 2. `list_events` の `reviews: true` (#215)

### 2.1 引数と流れ

`list_events` に `reviews` (bool、既定 false) を足す。`reviews: true` の 1 回の呼び出し:

1. 引数を確かめる (今のとおり。`since` の GitHub の部分も 2.2 の形で確かめる)。
2. GitHub を **始めの 1 回だけ** 読む。読みは、同じ `repo` 引数の `get_status` の `reviews: true` と同じ読み手 (`app.Status` の reviews の読み手。リポジトリの中は `Sync.AgentOthers`、`[mcp] repos` でリポジトリの外の `repo` なしは `FolderStatus` の読み手) で、上限 (60 秒に 1 回・エージェントの読み 1 時間 30 回、`sync_reviews`・`start_review` の `pr` と分け合う) も同じ数え方。読まなかった `wait` は数えない。
3. 読んだものを、カーソルの GitHub の部分が指す前回の一覧 (基準) と比べ、CLI の `--follow --reviews` と同じ `diffReviews` で行を作る (2.3)。
4. store の出来事を今のとおり読む (`Events.Wait`)。`wait_sec` の間に待つのは store の出来事だけで、GitHub は読み直さない。2 で新着か `gap` の行が出たときは待たない (`wait`・`unavailable` の行だけなら待つ。待たないと、上限の間に呼び続ける見回りが空回りするため)。
5. GitHub の行を先に、store の行をその後に並べて返す。

`reviews` を省いたとき (と `false`) は今のまま。ただし `since` に GitHub の部分があれば、返す `cursor` にもそのまま付けて運ぶ (2.2)。

### 2.2 カーソルの GitHub の部分

今のカーソル `e1_<鍵>.<epoch>.<seq>_…` の最後に、`gh.<id>` の部分を `_` でつないで足せる (`<id>` は 16 進 12 字)。store の部分が空なら `e1_gh.<id>`。字は今の決まり (`[a-z0-9._]`) のまま、`gh` の部分は 1 つだけ・最後だけ。長さの上限 8 KiB は store の部分に掛け、全体は 8 KiB + 16 バイトまで (サーバーが返したカーソルを自分で断らないため)。

- `id` は、MCP サーバーがメモリに持つ基準の名前で、サーバーが `crypto/rand` で作る (`internal/app` のポート `Clock` と同じく、乱数は注入できる関数で渡す)。中に PR・リポジトリ・時刻を入れない。サーバーが起動し直すと、前の `id` はどれも知らないものになる。
- `readmodel.ParseCursor` は `gh` の部分を受け付けて、別に返す (`Cursor` とは別の値。`ParseFeedCursor(s) (Cursor, gh string, err)`)。store の読み (`app.Events`) は今のとおり `gh` を見ない。
- 返す `cursor` と、その呼び出しで返す store の行の `cursor` には、新しい `gh.<id>` を付ける。GitHub の行 (`review_requested` などと、GitHub の `gap`・`wait`・`unavailable`) には、CLI と同じく 1 行ごとの `cursor` を付けない (1 行に 8 KiB までのカーソルを 100 行付けると 512 KiB を越えうるため)。**残すのは結果の `cursor`** (今の `list_events` の決まりのまま)。
- CLI の `yugao events --since` は `gh` の部分を受け付けて捨てる (出すカーソルに付けない)。CLI の行の形は変えない。

### 2.3 基準 (前回の一覧)

- 基準は、`diffReviews` が返す「見た PR の組」(`seenSet`) で、MCP サーバーのメモリにだけ持つ (store・ファイル・カーソルに書かない。合意の 2A)。
- 置き場所は範囲 (`repo` 引数を `workspace.ScopeKey` と同じく小文字にしたもの。省いたものは 1 つの範囲) ごとに分け、1 つの範囲で 4 つまで。5 つ目を作るときは一番古く作ったものを捨てる。範囲の数は許したリポジトリの数 + 1 までなので、メモリは上限を持つ。サーバーのリポジトリでも、`repo` を省いたときと `repo: "<自分の owner/name>"` では別の範囲になる (害は無い。同じ呼び方を続ければよい)。
- 同じ範囲を `since` なしの `reviews: true` で何度も呼ぶ別の呼び手がいると、基準が押し出されて hub に `gap` が出る。docs に書く (hub は 1 つの範囲を 1 本のカーソルで読む)。
- `since` の `gh.<id>` がその範囲の基準にあれば、それと比べて新着の行を出し、比べたあとの組を **新しい `id`** で足す (前の `id` は捨てない)。返り値が届かずに hub が同じ `since` で呼び直しても、前の基準が残っていれば同じ新着がもう 1 度出る (取りこぼさない。2 つの hub が別々のカーソルで読んでも、4 つあれば互いに押し出しにくい)。
- 基準が無いとき (`gh` の部分が無い・知らない `id`・別の範囲の `id`・サーバーの起動し直し) は、読んだものを基準にして新しい `id` で足し、新着の行は出さずに GitHub の `gap` の行を 1 行出す (合意の 3)。hub は `gap` を受けたら一覧を取り直す (`get_status` の `reviews: true`)。60 秒の間隔を分け合うので、`gap` の行に次に読めるまでの秒数 `retry_after_sec` (今読んだので 60) を付け、hub はその秒数を待ってから取り直す。`gap` から取り直すまでの間に来た新着は、取り直した一覧と次の `list_events` の新着の両方に出ることがある (hub は `repo` と `number` で重ねない)。docs に書く。

### 2.3a 読みの回数の目安

`list_events` の `reviews: true`・`get_status` の `reviews: true`・`sync_reviews`・`start_review` の `pr` は、エージェントの GitHub の読み (1 時間 30 回) を分け合う (合意の 4。上限そのものは変えない)。hub が 61 秒ごとに `reviews: true` を付けると、それだけで 1 時間の枠を使い切り、利用者と agent の取り込み (`sync_reviews`。#214 の `pending` が `url` に変わるのもこれ) が止まる。CLI の見回りが枠の半分 (1 時間 15 回) に収まるよう間隔を延ばすのと同じ考えで、docs (`docs/mcp.md`・`docs/usecases.md` の hub の例) に「`reviews: true` を付けるのは 1 時間 15 回ほど (4〜5 分に 1 回) まで。store の出来事だけを読むときは `reviews` を付けない」と書き、道具の説明にも 1 文足す。MCP 側で間隔を延ばす仕組みは作らない (いま要るのは目安)。
- 基準と比べたときの決まり (一部だけ読めた回の持ち越し、戻ってきた PR を出し直さない、100 行と `more`) は `diffReviews` のまま。

### 2.4 行

行の形は CLI の `events --follow --reviews` と同じ (`v: 1`)。足すものだけ:

| `kind` | いつ | 欄 |
|---|---|---|
| `review_requested`・`pr_opened`・`my_pr_activity`・`more` | 基準と比べて新しいもの (CLI と同じ) | CLI と同じ |
| `gap` | 基準が無かった (2.3) | `github: true`・`at`・`retry_after_sec` (一覧を取り直せるまで)・`summary`。`repo`・`cursor` は無し |
| `wait` | 上限で読まなかった | `retry_after_sec` (CLI と同じ) |
| `unavailable` | 上限のほかの理由で読めなかった | `reason` (`unavailable`: 登録が無い・トークンが無い・間隔のファイルが使えない / `failed`: 読んで失敗した。`get_status` の `reviews.state` と同じ値)。わけの文は出さない (エラーの文を出さない決まり)。わけは `get_status` の `reviews.reason` で読む |

- `wait`・`unavailable` のときは基準を変えず、返す `cursor` の GitHub の部分は `since` のまま (無ければ無し)。store の行はそのまま返す (合意の 4)。
- `wait` は、上限の間に呼ばれるたびに出る (CLI の「続く間 1 回」は、呼び出しをまたいだ覚えが要るのでしない)。hub は `retry_after_sec` を見て `reviews` を付ける間隔を決める。
- `limit` は store の行の数にだけ効く。GitHub の行は切らず (多くて 101 行と、`gap`・`wait`・`unavailable` の 1 行。1 行は題 200 バイト・名前 100 バイトまで。JSON で `<>&` が 6 バイトの Unicode エスケープになる最悪でも 1 行 3 KiB ほど、合わせて 300 KiB ほどで 512 KiB に収まる)、512 KiB に収める切り詰め (`fitEvents`) も store の行だけを切る。GitHub の行を切ると、返す `cursor` の新しい `id` で続きが失われるため。

```json
{"events": [
  {"v": 1, "kind": "review_requested", "at": "2026-12-18T09:00:00Z", "repo": "acme/web", "number": 318,
   "title": "Fix login", "author": "bob", "to": "me", "summary": "レビューを頼まれました"},
  {"v": 1, "kind": "approval_sent", "cursor": "e1_a1b2c3d4.3f9a0c1b2d4e.124_gh.9c0d1e2f3a4b", "at": "…", "repo": "acme/api", "…": "…"}],
 "cursor": "e1_a1b2c3d4.3f9a0c1b2d4e.124_gh.9c0d1e2f3a4b", "more": false}
```

### 2.5 組み立て

- `internal/app/events_feed.go` (新): `ReviewsFeed` (範囲ごとの基準の表と mutex、乱数の関数、時計)。`Read(ctx, scope, gh string, read func(ctx) (readmodel.Others, error)) FeedRead` (`Lines`・`GitHub` (返すカーソルの `gh` の部分。空なら付けない)・`News` (新着か `gap` があり、待たない))。範囲の mutex は読みの間も持つ (同じ範囲の 2 つ目の呼び出しは、間隔の `wait` を受ける)。誤りの振り分けは `reviewsNotRead` と同じ (`WaitError`・`AgentLimitError` → `wait`、`ErrNoReviewRepo`・トークン無し・`unavailableError` → `unavailable`、ほか → `failed`)。
- `internal/app/status.go`: `Status.ReadReviews(ctx) (readmodel.Others, error)` (reviews の読み手を、`get_status` の `readReviews` と同じ経路で読む: 時間切れ `reviewsMax` と `ctx.Done` を同じに掛ける。無ければ `ErrNoReviewRepo`)。`archtest/agentface_test.go` の `Status` の一覧に足し、`ReviewsFeed` の行を足す。
- `internal/mcpserver/events.go`: `ListEventsInput.Reviews`。`Server` に `ReviewsFeed` を 1 つ持つ (`New` で作る)。範囲の読み手は、`get_status` と同じ選び方 (`s.readFace(ctx, repo).Status`、リポジトリの外の `repo` なしは `s.Repos.FolderStatus`)。
- 書き込みの回数には数えない。同時の数は今の `wait_for_review` の数え方のまま (`wait_sec` があるとき)。

### 2.6 決まりの文を直す

`openspec/specs/event-feed` の「GitHub の行にはカーソルを付けない」を「CLI の行と MCP の GitHub の行は 1 行ごとのカーソルを持たない。MCP の `list_events` は返す `cursor` に GitHub の部分を持つ」に直し、`agent-interface` の `list_events` (「GitHub の新着は返さない」) と「GitHub に問い合わせる道具」の一覧に `list_events` の `reviews: true` を足す。`docs/mcp.md` (`list_events` の行・「GitHub に問い合わせるのは」の文)・`docs/cli.md` (カーソルに `gh` の部分があっても `--since` に渡せる)・`docs/agents.md` (問い合わせる道具)・英語版。

## 3. TUI・CLI・MCP

| | TUI | CLI | MCP |
|---|---|---|---|
| 送ったものの URL | 今のまま (概要で GitHub のスレッドを見る) | `approval show` (`--json` と文) | `get_approval` |
| GitHub の新着の差分 | ダッシュボード (今のまま) | `events --follow --reviews` (今のまま) | `list_events` の `reviews: true` |

CLI に GitHub の新着のカーソルを足さないのは合意のとおり (CLI は `--follow` で続けて出せる。続かない呼び方は MCP を使う)。

## 4. セキュリティ

- **store の URL**: そのまま出さない。印は決まった 3 つの形の数字だけ、owner/name は登録から、番号は変更から (1.2)。ホスト・道筋・クエリ・userinfo は store から来ない。
- **保留中かの値**: `gh_replies.on_pending` も store なので書き換えられる。書き換えで変わるのは `url` と `pending` のどちらを出すかだけで、出す URL は 1.2 の形を出ない。
- **GitHub から来た値**: 題・作成者・チームの名前は今の `EventReviewRequestedLine` などのとおり termsafe を通して 1 行・200 / 100 バイトに切る。`summary` に入れない。
- **agent が渡すカーソル**: `gh.<id>` は 16 進 12 字だけで、パスもリポジトリも指さない。知らない `id` は `gap` になるだけ。別の範囲の `id` を渡しても、その範囲の基準は使わない (範囲ごとの表)。
- **メモリ**: 基準は範囲ごとに 4 つまで、範囲は許したリポジトリ + 1 まで。1 つの基準は読んだ PR の組 (1 回の読みで多くて数百件) だけ。
- **GitHub の読みの回数**: `get_status` の `reviews` と同じ上限と間隔のファイル (`others-read.json`・`agent-sync.json`) に数えるので、`list_events` を短い間隔で呼んでも上限を越えない。
