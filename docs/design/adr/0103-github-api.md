# ADR 0103: GitHub には GraphQL だけで届き、差分は手元の git で作り、pending review は送り方で選んだときだけ使う

- 状態: 採用
- 日付: 2026-12-04 (2026-12-06 改訂: pending review を送り方で選べるようにした。[review-others の design-pending.md](../../../openspec/changes/archive/2026-12-06-review-others/design-pending.md)、#29)
- 関係: [コンテキストマップ](../context-map.md) の「GitHub 連携」、asagao の ADR 0012 と `internal/github`

## 背景

- yugao が GitHub に要るもの: PR の作成 (第 1 段階)、レビュー・スレッド・コメント・CI の結果の取り込み、返信・スレッドの解決・レビューの再依頼・merge (第 2 段階)、レビューの作成と提出 (第 3 段階)。
- GitHub のレビューには「pending review」(自分にだけ見える下書きのレビュー) があり、コメントを溜めてから提出できる。ただし 1 人が 1 つの PR に持てる pending review は 1 つで、ブラウザで作ったものとぶつかる。
- 差分は REST (`/pulls/{n}/files`) でも取れるが、大きな PR では切れ (patch が省かれる)、ページ送りが要る。
- asagao の `internal/github` は GraphQL だけを使い、トークンを `gh` から借り、リダイレクトを拒み、応答に上限を置き、エラーを「届いていない / 断られた / 分からない」に分けている。

## 決めたこと

1. **GitHub への読み書きは GraphQL が中心で、GraphQL に無いものだけ REST を使う**。asagao の `internal/github` の client (固定のクエリ・変数・上限・エラーの型・Date ヘッダーの時刻) を持ってきて、yugao のクエリを足す。REST を使うのは次の 4 つだけで、送り先は GraphQL と同じホスト (`api.github.com`)、トークン・リダイレクトを追わないこと・応答の上限・エラーの型も GraphQL と同じにする (`internal/github/rest.go`)。REST の口を足すときは、ここに書き足す。
   - PR の artifacts の読み: `GET /repos/{owner}/{repo}/pulls/{番号}/artifacts` (#387、`openspec/changes/archive/2026-12-25-pr-artifacts/`)。
   - PR の artifact を付ける・置き換える (#387、同じ設計): `PUT /repos/{owner}/{repo}/pulls/{番号}/artifacts/{名前}` (`internal/github/artifact_put.go`)。送るのは、承認した本文・種類 (`type`)・結ぶコミット (`commit_oid`) だけ。
   - GitHub の stack の merge (#368、`openspec/changes/archive/2026-12-25-stacked-prs/design-github.md`): 頼むのは `PUT /repos/{owner}/{repo}/pulls/{番号}/merge-async`、結果を見るのは `GET …/merge-async/{uuid}` (`internal/github/merge_async.go`)。stack の PR は GraphQL の `mergePullRequest` では merge できない。段の並びと head は GraphQL (`stack { entries }`) で読む。`PUT` には、いちばん上に入れる段の head (`sha`) と `merge_action: direct_merge` を必ず付け、`bypass_rules` は必ず false にする (保護のルールを飛ばさない)。既にある依頼 (409) は、head・方法・`merge_action` が同じで `bypass_rules` が true でないとき (欄が無ければ、GitHub の既定の false) だけ引き継ぐ。`uuid` は形を確かめてからパスに入れる。
   - GitHub の stack を作る・足す (#368、同じ設計の 4 章): `POST /repos/{owner}/{repo}/stacks` と `POST …/stacks/{番号}/add` (`internal/github/stacks.go`)。どちらも body は `pull_requests` (PR の番号。下から順)。いまの stack の並びは REST では読まず、GraphQL (`stack { entries }`) で読む。
2. **トークンは `gh auth token` から借りる**。保存しない。`gh` がないとき・ログインしていないときは、PR を出す画面で案内する (流れ 1 のローカルの往復はトークンなしで使える)。設定でトークンを保存する方式 (asagao の `store`) は、要る人が出てから足す。
3. **差分は手元の git で作る**。自分のブランチはそのまま、他者の PR は `git fetch <remote> pull/<番号>/head:refs/yugao/pr/<番号>` で取ってきて、`git diff --no-ext-diff --no-textconv <merge-base> <head>` で作る。GitHub の差分の API は使わない。GitHub の `diffSide`・`line` と同じ意味の行番号を、手元の差分から計算する ([ADR 0105](0105-anchor-and-outdated.md))。
4. **pending review は、ユーザーが送り方で選んだときだけ使い、ローカルの下書きの置き場所にはしない**。下書きはローカルに置く。送り方は、確認の画面で「すぐ送る」(既定) か「下書きのレビューに積む」を選ぶ (設定 `[review] send`、画面の `p`)。
   - すぐ送る: 返信は 1 つずつすぐ送る。第 3 段階のレビューは `addPullRequestReview` に `commitOID`・`event` (COMMENT / APPROVE / REQUEST_CHANGES)・`body`・`threads` を渡して、作成と提出を 1 回で行う (途中で失敗しても、中途半端な pending review を残さない)。
   - 下書きのレビューに積む: viewer の pending review (`reviews(first: 1, states: [PENDING])`) があれば、それに追記する (ブラウザで作ったものにも足す)。なければ `addPullRequestReview` を `event`・`body`・`threads` なしで送って作り、pending のまま残す。返信は `addPullRequestReviewThreadReply` に `pullRequestReviewId`、会話への返事は、pending review を作るときの `body` に付ける (2026-12-06 に本物で確かめた: GitHub は本文なしで作った pending review への `updatePullRequestReview` を `Could not edit a review with a missing body.` で断る。そのため、既にある pending review には、本文が空でも積まず、確認の画面で選べなくし、承認のあとなら保留)。Submit はユーザーが GitHub で行う。解決とレビューの依頼は、今のまますぐ届く。
   - 照合: pending review の id は DB に書くが使わない。積む操作の直前に、毎回 GitHub から viewer の pending review を読み直し (書き手が viewer のものだけ)、その id に足す。なければ保留 (承認し直すと、探す・作るからやり直す)。積んだ返信は、スレッドの viewer のコメント (pending のものも viewer には見える) の印で、本文は pending review と viewer の提出済みのレビューの本文の印で探す。pending review を作る操作は、読み直してから作るので、応答が切れても 2 つ目を作らない (GitHub も 1 人 1 つしか許さない)。
   - ブラウザの下書きとの関係: 第 3 段階の「作って提出する」は、既に pending review があると GitHub が断る。yugao はそれを消さず、「ブラウザの下書きのレビューを提出するか消してから、もう一度」と案内する。積む送り方では、ブラウザのものに足す。
5. **使う mutation** (段階ごとに足す):

   | 段階 | 操作 | mutation | 照合 |
   |---|---|---|---|
   | 1 | PR の作成 | `createPullRequest` | 同じ head のブランチの開いた PR を探し、本文の末尾の印で確かめる (GitHub は同じ head と base の開いた PR を 2 つ作らせない) |
   | 2 | 返信 | `addPullRequestReviewThreadReply` | そのスレッドのコメントのうち、書き手が viewer で印を持つものを探す |
   | 2 | スレッドの解決 | `resolveReviewThread` | 再送してよい (同じ結果になる) |
   | 2 | レビューの再依頼 | `requestReviews` (`union: true`) | 再送してよい |
   | 2 | merge | `mergePullRequest` (`expectedHeadOid`) | PR の状態を読み直す。head が違えば GitHub が断る |
   | 2 | GitHub の stack の merge | (REST) `PUT …/merge-async` (`sha`) | 全部の段の PR を読み直す。merge 済みなら頼まない。頼んだあとは `uuid` で結果を見る (操作は `waiting`)。404 (24 時間たった) なら PR の状態で決める |
   | 2 | GitHub の stack を作る・足す | (REST) `POST …/stacks`・`POST …/stacks/{番号}/add` | 頼む前と応答が切れたあとに、PR の stack の並びを読む。もう並びどおりなら頼まない。409 は間を空けて 1 回だけ頼み直す |
   | 2 | PR の artifact を付ける・置き換える | (REST) `PUT …/artifacts/{名前}` | 送る直前と応答が切れたあとに、自分の artifacts を読み直す。承認した本文がもうあれば送らない。置き換える相手が承認のときと違えば保留 |
   | 3 | レビューの作成と提出 | `addPullRequestReview` (`event` 付き) | viewer のレビューのうち、本文の末尾の印を持つものを探す |
   | 3 段 1 | 下書きのレビューを探す・作る | `addPullRequestReview` (`event` なし) | viewer の pending review を読み直し、あれば作らない |
   | 3 段 1 | 下書きのレビューへの返信 | `addPullRequestReviewThreadReply` (`pullRequestReviewId`) | スレッドの viewer のコメント (pending を含む) の印 |
   | 3 段 1 | 下書きのレビューの本文 | (書き込みなし。作るときの `body`) | pending review と viewer の提出済みのレビューの本文の印 |

6. **上限**: 書き込みは 1 秒以上あけ、secondary rate limit では 60 秒から倍々で最大 15 分休む。1 回の送信で書く操作は 20 まで (asagao と同じ値から始め、実際に使って直す)。

## 理由

- GraphQL だけにすると、client・エラーの見分け・偽のサーバーのテスト (asagao の `fakegithub`) を 1 種類で済ませられ、asagao から持ってこられる。
- 手元の git で差分を作ると、大きな PR でも切れず、オフラインでも見られ、位置の当て直しも同じ差分の解析で行える。他者の PR をチェックアウトしないので、他者のコード (hooks・フィルター) が動かない。
- 既定 (すぐ送る) で pending review を使わず 1 回で送ると、「送れた / 送れていない」の 2 つになり、照合が簡単になる。ブラウザの下書きとぶつかることもない。
- ただ、「1 件ずつ承認して、最後に GitHub でまとめて Submit したい」使い方 (#29) には pending review が要る。2 回目の承認が 1 回目に作った pending review にぶつかるので、断らずに追記する。DB の id を使わず送る直前に読み直すので、sandbox が DB を書き換えても、別のレビューに足すことはない。

## 結果

- 他者の PR を見るには、その PR の head を取ってこられる remote が手元にある必要がある (fork からの PR も `pull/<番号>/head` で取れる)。
- 印 (`<!-- yugao:op=… -->`) が投稿の本文に残る。GitHub の画面には出ないが、本文を生で見ると見える。
