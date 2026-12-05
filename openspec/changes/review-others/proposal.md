# ほかの人の PR をレビューする (第 3 段階) と、下書きのレビューとして積む送り方

振る舞いを足す変更。Issue #26 (本文とコメント) と #29 に応える。第 1 段階のレビューの核 (spec `local-review`)、第 2 段階の取り込みと送り出し (spec `pr-sync`・`pr-publish`)、横断の画面 (spec `cross-repo-view`)、エージェントの道具 (spec `agent-interface`) の上に作る。大きいので 4 つの段に分け、段ごとに Issue と PR にする (design.md 1 章、tasks.md)。

## なぜ

- 自分にレビューを頼まれている、ほかの人の PR は、いま GitHub の画面で読んで書いている。エージェントと手元で下書きし、ユーザーが 1 つずつ確かめてから送れるようにしたい (#26)。
- 自分が立てたスレッドは、相手の返信と修正を読んで、問題がないと確かめてから自分で解決したい (#26、#23 で決めた「解決はスレッドを立てた人」)。
- 承認するとすぐ相手に見えるので、GitHub 上でもう一度確かめてから人が Submit する運用に使えない (#26 のコメント、#29)。

## 何を変えるか

1. **下書きのレビューとして積む送り方** (段 1、#29。spec `pr-publish`・`pr-sync`): 確認の画面で「すぐ送る」と「下書きのレビューに積む (pending)」を選べる。既定は設定 `[review] send`。積むときは自分の pending review を探し、なければ作り、返信を `addPullRequestReviewThreadReply` の `pullRequestReviewId` 付きで足す。submit はしない。既にある pending review には追記する。解決と再依頼は今のまま (すぐ届く)。
2. **ほかの人の PR を取ってきて読む** (段 2。spec `local-review`・`pr-sync`・`cross-repo-view`・`agent-interface`): 横断の画面の行の `enter`、リポジトリの画面の一覧の `O`、MCP の `start_review` の `pr` で、ほかの人の PR の変更 (`role = theirs`) を作る。PR の head と base は、リポジトリの外の一時のリポジトリで fetch し (ADR 0110 の形)、手元には `refs/yugao/pr/<番号>/head` だけを書く。チェックアウトせず、リポジトリの中の設定のコマンドもフックも動かさない。差分は第 1 段階の差分の画面で読み、既にあるスレッドは第 2 段階の取り込みで写す。
3. **下書きとレビューの送り出し** (段 3。spec `local-review`・`pr-publish`・`review-tui`・`agent-interface`): エージェントとユーザーが、行と全体の「GitHub に送る下書き」を書く (第 2 段階の返信の下書き `gh_replies` を使い回す)。確認の画面で、送る下書きと種類 (コメント・承認・変更の依頼) を選んで承認すると、`addPullRequestReview` 1 回で作って提出する。pending を選んだときは、自分の pending review に行のスレッドを足すだけで提出しない (#26 のコメント)。
4. **自分のスレッドの返事と修正を確かめて解決する** (段 4。spec `pr-sync`・`pr-publish`・`review-tui`・`cross-repo-view`): 自分が立てたスレッドに相手の返事か新しい push があれば「返事あり」と出す。対応の画面に、相手の返信と、スレッドを立てたときからの、そのファイルの修正の差分を並べる。確かめたら「送るときに解決」を選び、確認の画面の承認で解決する。

信用できない入力 (他者の PR の本文・差分・コメント、エージェントの入力) と、承認の関門・二重に送らない仕組みは design.md 2・3 章。「決めること」は design.md 4 章。

## やらないこと

- 他者の PR のブランチをチェックアウトする・ビルドやテストを動かす・手元で直して push する。
- 他者が立てたスレッドを解決する (立てた人が解決する、#23)。
- pending review を消す・既にある pending review の行のコメントを直す。GitHub の画面で行う。
- pending review の提出 (`submitPullRequestReview`)。積んだものは GitHub の画面で人が Submit する (#26 のコメント)。
- エージェントが GitHub に送る道具・承認の道具・種類 (承認・変更の依頼) を選ぶ道具。
- 提案 (` ```suggestion `) を書く補助、ファイル全体へのコメント (`subjectType: FILE`)、差分の外の行へのコメント。
- レビューを頼まれていない PR の一覧を GitHub で探すこと (横断の画面に出るものと、番号を指定したものだけ)。
- 第 2 段階の PR へのコメント (`comment_pr`) を pending にすること (PR の会話への返事は、pending のときはレビューの本文に積む。design-pending.md 3 章)。
