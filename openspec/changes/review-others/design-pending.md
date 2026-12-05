# 設計 段 1: 下書きのレビュー (pending review) として積む (#29)

共通の方針・承認・二重送信は design.md。ここは第 2 段階の返信を送る流れ (`respond_pr`、第 2 段階の design 5.4・6 章) に足すものだけ。段 3 の pending (design-review.md 3 章) も、ここの部品を使う。

## 1. 送り方の選び

- 設定 `config.toml` の `[review] send = "submit" | "pending"` (既定 `"submit"`)。ほかの値は設定の読み込みで断る (`settings.ReviewConfig.Send`、`config.validate`)。
- 返信を送る確認の画面の初めの送り方は設定の値。`p` でその画面の間だけ切り替える (DB にも設定にも書かない)。
- 送り方は TUI の確認の画面でだけ選ぶ (承認は TUI だけなので)。エージェントの入り口には選ぶ道具を作らない。`get_review` の `pr.send_mode` に設定の値を出し、エージェントの案内 (`next_action`) で「返信はユーザーが承認したときに、すぐか、GitHub の下書きのレビューに積まれます」と言う。

## 2. pending review を探す・作る (`pending_review`)

- 確認の画面を開くときの取り込みと同じ問い合わせで、viewer の pending review を読む: `pullRequest.reviews(first: 1, states: [PENDING])` の `id`・`body`・`commit { oid }`・`comments { totalCount }`・`author { login }`。pending review のコミットは画面に出し (「コミット 1a2b3c4 のもの」)、指紋の承認の全体に入れる (段 3 の行のコメントの位置がこのコミットで読まれるため。design-review.md 3.3)。GitHub は viewer の pending だけを返す前提 (design.md 5 章の 4)。author が viewer でないものは無いものとして扱う。
- 画面に出す: 「GitHub の下書きのレビュー: なし (作ります)」か「あり (コメント 3 件。足します)」。
- 承認の seq の順 (push のあと、返信の前): `pending_review` → `reply_thread` (pending) × n → `review_body` (0〜1) → `resolve_thread` × m → `request_reviews` (0〜1)。
- `pending_review` を送るとき: viewer の pending review を読み直し、あれば何もせず `done` (結果に id)。なければ `addPullRequestReview(pullRequestId, commitOID: <送る時点の GitHub の head。同じ承認に push があれば、push した手元の head>)` を `event`・`body`・`threads` なしで送る (pending のまま残る)。分からない結果は `pending + verify` で、次は読み直しから (あれば `done`)。GitHub が「既にある」で断ったら、読み直して `done`。
- 後ろの操作は、送る直前に viewer の pending review を読み直し、その id を使う。なければ (ユーザーがブラウザで消した・Submit した) `held` (「GitHub の下書きのレビューがなくなりました。承認し直してください」)。承認し直すと `pending_review` からやり直す。

## 3. 積む操作

| 操作 | 送るもの | 照合 (design.md 3.3) |
|---|---|---|
| `reply_thread` (payload に `pending: true`) | `addPullRequestReviewThreadReply(pullRequestReviewThreadId, body, pullRequestReviewId)`。本文は第 2 段階の 6.3 のまま (本文 + 修正コミットのリンク + 印) | スレッドの `comments(last: 100)` の viewer の印。pending のコメントも数える |
| `review_body` | PR の会話への返事の下書き (会話のスレッドの `gh_replies`) を、pending review の本文に置く。読み直した本文が空なら `updatePullRequestReview(id, body)`。本文に**この操作の印** (と、第 2 段階の 6.5 の 2 と同じく、同じ会話のスレッドへのまだ `done` でない操作の印) があれば、その操作を `done` にする。ほかの印 (前の承認で積んだ別の返事) やほかの文があれば `held` (「GitHub の下書きのレビューに本文があります。GitHub で Submit するか本文を消すか、すぐ送るに切り替えてください」) | pending review の本文と、viewer の提出済みのレビュー (`reviews(last: 50)` のうち viewer のもの) の本文の印 |

- pending のときに `comment_pr` は積まない (会話の返事は `review_body` になる)。
- `resolve_thread`・`request_reviews` は今のまますぐ届く。画面の注: 「解決とレビューの依頼はすぐ届きます。返信は GitHub で Submit するまで相手に見えません」。
- 指紋の承認の全体に `send_mode`、`reply_thread` の操作だけの値に `pending`。`pending_review` と `review_body` の操作だけの値は、それぞれ なし・本文。

## 4. 確認の画面 (返信を送る、第 2 段階の 5.4 に足す)

```
 返信を送る ─ amasok/yugao PR #12                                              (1/2 画面)
 ────────────────────────────────────────────────────────────────────────────────
 GitHub     @<viewer> として送る
 送り方     ◉ 下書きのレビューに積む (pending)   ○ すぐ送る           p で切り替え
            GitHub の下書きのレビュー: あり (コメント 2 件) → 足します。Submit は GitHub で
 push       feat/anchor-map  GitHub 9f8e7d6 → 手元 c4d5e6f (2 コミット、fast-forward)
 ─ 返信 (2) ─ 下書きのレビューに積む ─ 生の文字で表示 (m で整形) ─────────────────────────────
 [✓] map.go:42 (octocat)   ◆ agent の下書き                                    解決も [ ]
     ご指摘ありがとうございます。範囲の端を含めるよう直しました。
 [✓] 会話 (octocat)        ● あなたの下書き              → 下書きのレビューの本文に置きます
     全体の構成について…
 ─ 解決だけ (1) ─ すぐ届きます ──────────────────────────────────────────────────────
 [✓] store.go:88 (hubot)
 ─ 注意 ──────────────────────────────────────────────────────────────────────────
   解決とレビューの依頼はすぐ届きます。返信は GitHub で Submit するまで相手に見えません
 ────────────────────────────────────────────────────────────────────────────────
 y 承認して積む  p 送り方  space 入れる / 外す  e 本文を直す  m 整形 / 生  esc やめる
```

- pending で、GitHub の下書きのレビューに本文があり、会話の返事を選んでいるときは、その行を灰色にして選べない (「GitHub の下書きのレビューに本文があります」)。
- 進み具合: `push ✓ → 下書きのレビュー ✓ → 返信 1/2 ✓ … → 本文 ✓ → 解決 ✓`。終わったら「GitHub の下書きのレビューに積みました。Submit は GitHub で (o で開く)」。

## 5. 積んだあと

- `reply_thread` (pending)・`review_body` が `done`: 返信の下書きを `posted` にし、`gh_replies.on_pending = 1` を書く (移行 7)。`posted_node_id` には、返信はコメントの node id、`review_body` は pending review の node id を書く (本文はコメントでないため)。GitHub のコメントとしてスレッドには足さない (取り込みは viewer の PENDING のコメントを写さないので、写しと食い違わないように)。`gh_awaiting` は変えない (相手にはまだ見えない)。
- 対応の画面と概要: 積んだ返信を「GitHub の下書きのレビューに積んだ (未提出)」の印で出す。スレッドの `needs_agent` は、積んだ返信があれば偽 (第 2 段階の 4.2 の 3 に足す。ユーザーが答えたもの)。
- 取り込み (第 2 段階の 2.4) で、`on_pending = 1` の返信の `posted_node_id` が PENDING でないコメントとして写ったら (Submit された)、`on_pending = 0` にする。`review_body` の分は、その node id のレビューが PENDING でない状態で `reviews` に見つかれば 0 にする。全部読めた取り込みで viewer の pending review がなく、そのコメント (本文はそのレビュー) も見つからないときは `on_pending = 2` (「GitHub の下書きのレビューから消えました」) にし、表示だけ変える。送り直さない。消えた返信は答えたものに数えない (`needs_agent` は積む前と同じ決まりで決まる)。TUI は「GitHub の下書きのレビューから消えました」と本文を出し、`e` で書き直せる (本文は引き継がない。送った本文には修正コミットのリンクと印が入っているため)。エージェントには `reply_draft` の `"state": "posted"`・`"pending_gone": true` で出す。
- エージェントへの出力: `reply_draft` に `"state": "posted"`・`"on_pending": true` を出す (第 2 段階の 7.2 に足す欄)。

## 6. 表 (移行 7)

```sql
-- outbox を作り直す (第 2 段階の 3.3 と同じ手順、列と行はそのまま)。CHECK の respond_pr に
-- 'pending_review','review_body' を足す。
CHECK ((approval_kind = 'publish_pr' AND kind IN ('push_branch','create_pr','request_reviews'))
    OR (approval_kind = 'respond_pr' AND kind IN ('push_branch','reply_thread','comment_pr','resolve_thread',
                                                   'request_reviews','pending_review','review_body'))
    OR (approval_kind = 'merge_pr'   AND kind = 'merge_pr'))
ALTER TABLE gh_replies ADD COLUMN on_pending INTEGER NOT NULL DEFAULT 0 CHECK (on_pending IN (0,1,2));
```

- 前の版の store の行は `on_pending = 0`。移行の前に `backups/` に写しを取る (今の仕組み)。

## 7. テスト

- domain: `RespondDigest` に `send_mode` と `pending` が入り、変えると指紋が変わる。`pending` の承認の seq の順。
- store: 移行 7 の前後で outbox の行と値が同じ、CHECK が `respond_pr` の `pending_review` を通し `merge_pr` の `review_body` を断る。
- ghsync/github (偽の GitHub): pending review がない → `addPullRequestReview` (event なし) → 返信に `pullRequestReviewId` が付く。ある → 作らずに足す。`pending_review` の結果が分からない → 次は読み直して作らない。送る前に pending review が消えた → `held`。DB の pending review の id を書き換えても、読み直した id に足す。済んだ pending の返信を `pending` に戻しても二度届かない (印の照合)。本文がある pending review に `review_body` → `held`。前の承認の返事の印だけがある本文に次の承認の `review_body` → `held` (`done` にならない)。
- app: pending のとき `comment_pr` を積まず `review_body` を積む。`resolve_thread`・`request_reviews` は今のまま。
- 取り込み: Submit されたら `on_pending = 0` (返信はコメント、本文はレビューの node id で)、消えたら `2`。積んだ返信のあるスレッドは `needs_agent` でない。
- TUI: `p` で送り方が変わり、承認の指紋に入る。設定 `"pending"` で初めから pending。
