# ADR 0103: GitHub には GraphQL だけで届き、差分は手元の git で作り、pending review は使わない

- 状態: 提案
- 日付: 2026-12-04
- 関係: [コンテキストマップ](../context-map.md) の「GitHub 連携」、asagao の ADR 0012 と `internal/github`

## 背景

- yugao が GitHub に要るもの: PR の作成 (第 1 段階)、レビュー・スレッド・コメント・CI の結果の取り込み、返信・スレッドの解決・レビューの再依頼・merge (第 2 段階)、レビューの作成と提出 (第 3 段階)。
- GitHub のレビューには「pending review」(自分にだけ見える下書きのレビュー) があり、コメントを溜めてから提出できる。ただし 1 人が 1 つの PR に持てる pending review は 1 つで、ブラウザで作ったものとぶつかる。
- 差分は REST (`/pulls/{n}/files`) でも取れるが、大きな PR では切れ (patch が省かれる)、ページ送りが要る。
- asagao の `internal/github` は GraphQL だけを使い、トークンを `gh` から借り、リダイレクトを拒み、応答に上限を置き、エラーを「届いていない / 断られた / 分からない」に分けている。

## 決めたこと

1. **GitHub への読み書きは GraphQL だけ**。asagao の `internal/github` の client (固定のクエリ・変数・上限・エラーの型・Date ヘッダーの時刻) を持ってきて、yugao のクエリを足す。REST が要る操作が出たら、その変更で ADR を書き直す。
2. **トークンは `gh auth token` から借りる**。保存しない。`gh` がないとき・ログインしていないときは、PR を出す画面で案内する (流れ 1 のローカルの往復はトークンなしで使える)。設定でトークンを保存する方式 (asagao の `store`) は、要る人が出てから足す。
3. **差分は手元の git で作る**。自分のブランチはそのまま、他者の PR は `git fetch <remote> pull/<番号>/head:refs/yugao/pr/<番号>` で取ってきて、`git diff --no-ext-diff --no-textconv <merge-base> <head>` で作る。GitHub の差分の API は使わない。GitHub の `diffSide`・`line` と同じ意味の行番号を、手元の差分から計算する ([ADR 0105](0105-anchor-and-outdated.md))。
4. **pending review をローカルの下書きの置き場所にしない**。下書きはローカルに置き、送るときに 1 回の mutation で作って提出する。
   - 第 3 段階のレビュー: `addPullRequestReview` に `commitOID`・`event` (COMMENT / APPROVE / REQUEST_CHANGES)・`body`・`threads` (path・line・side・startLine・startSide・body) を渡して、作成と提出を 1 回で行う。途中で失敗しても、GitHub に中途半端な pending review が残らない。
   - ユーザーが既にブラウザで pending review を持っているときは、GitHub が断る。yugao はそれを消さず、「ブラウザの下書きのレビューを提出するか消してから、もう一度」と案内する (第 3 段階で形を確かめる)。
5. **使う mutation** (段階ごとに足す):

   | 段階 | 操作 | mutation | 照合 |
   |---|---|---|---|
   | 1 | PR の作成 | `createPullRequest` | 同じ head のブランチの開いた PR を探し、本文の末尾の印で確かめる (GitHub は同じ head と base の開いた PR を 2 つ作らせない) |
   | 2 | 返信 | `addPullRequestReviewThreadReply` | そのスレッドのコメントのうち、書き手が viewer で印を持つものを探す |
   | 2 | スレッドの解決 | `resolveReviewThread` | 再送してよい (同じ結果になる) |
   | 2 | レビューの再依頼 | `requestReviews` (`union: true`) | 再送してよい |
   | 2 | merge | `mergePullRequest` (`expectedHeadOid`) | PR の状態を読み直す。head が違えば GitHub が断る |
   | 3 | レビューの作成と提出 | `addPullRequestReview` (`event` 付き) | viewer のレビューのうち、本文の末尾の印を持つものを探す |

6. **上限**: 書き込みは 1 秒以上あけ、secondary rate limit では 60 秒から倍々で最大 15 分休む。1 回の送信で書く操作は 20 まで (asagao と同じ値から始め、実際に使って直す)。

## 理由

- GraphQL だけにすると、client・エラーの見分け・偽のサーバーのテスト (asagao の `fakegithub`) を 1 種類で済ませられ、asagao から持ってこられる。
- 手元の git で差分を作ると、大きな PR でも切れず、オフラインでも見られ、位置の当て直しも同じ差分の解析で行える。他者の PR をチェックアウトしないので、他者のコード (hooks・フィルター) が動かない。
- pending review を使わず 1 回で送ると、「送れた / 送れていない」の 2 つになり、照合が簡単になる。ブラウザの下書きとぶつかることもない。

## 結果

- 他者の PR を見るには、その PR の head を取ってこられる remote が手元にある必要がある (fork からの PR も `pull/<番号>/head` で取れる)。
- 印 (`<!-- yugao:op=… -->`) が投稿の本文に残る。GitHub の画面には出ないが、本文を生で見ると見える。
