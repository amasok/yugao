# タスク

設計のレビューと、ユーザーの確認のあとに実装する。design.md 1 章の段に分け、どの段も 1 つの PR (大きければ 2 つ) で `go build ./... && go vet ./... && go test -race ./...` が通る単位にする。git は一時ディレクトリのリポジトリ、GitHub は偽の GraphQL (`fakegithub`) でテストし、本物の GitHub には design.md 10 章の決まりのときだけ書く。移行の番号 (3〜5) は、取り込む順番をリーダーが決める。

## 1. 取り込み (段 1、stages.md の 2-1)
- [x] 1.1 `internal/github`: `PullRequestReview` (design.md 2.2 のクエリ、ページ送り、8 MiB を超えたらページを半分に、40 回の上限、PENDING のレビューを外す、429 と二次の上限)・`OpenPullRequests`。`fakegithub` に PR・レビュー・review thread・コメント・CI の様子・`authorAssociation`・Bot を持たせる
- [x] 1.2 `ghsync.Importer`: 2.3 の確かめ (PR の結び付きとブランチと repo、書き手の形と種類と関係者、本文、パス、行、URL の分解と作り直し、oid、node id、数)、内側の型への写し。第 1 段階の `o` の URL の確かめも 2.3 の形に変える
- [x] 1.3 store の移行 3 (`changes.pr_link_sig`、threads・comments の列、`pr_snapshots` (`synced_at` を含む)、`gh_backoff`)。GitHub の行の「あれば直す」書き方、`read_at` の比べ、消えたものの扱い (全部読めたときだけ、gone のスレッドのコメントは残す、送り出しが足したものは消さない)、`gh_awaiting` の計算
- [x] 1.4 `approvalkey` に PR の結び付きの署名。`domain/review`: `Origin`、GitHub のスレッドの状態の写し方 (2.4 の 4、新しいコメントで `addressed` → `open`)、今の位置 (GitHub の head → 手元の head の `anchor.Map` をトランザクションの外で、`gh_outdated_local`)。app `SyncPR`・`LinkPR`・`StartFromPR` (2.5)。`Refresh` は GitHub のスレッドを動かさない。`MERGED` で変更を閉じる (終わっていない操作があれば閉じない、閉じる処理は何度でも)。第 1 段階の `create_pr` の完了で結び付きに署名する
- [x] 1.5 TUI: 一覧の PR の様子と `N`・`✗ PR 閉じた`、MCP の取り込みで入った指摘の知らせ (`data_version`)、概要の GitHub の段とスレッドの一覧 (`j`/`k`・`enter`)、`g`・起動時・概要を開いたとき・5 分ごと・CI を待つ間 30 秒の裏の取り込み (10 秒あける)、`L` (0・1・2 以上の文)、「新しい指摘」の知らせ、取り込めなかったとき・上限で休むときの知らせ、GitHub のブランチに手元にないコミットがあるときの状態ごとの案内 (`git worktree list` で場所を出す)、`X` (PR が閉じているとき)
- [x] 1.6 readmodel の GitHub のスレッドとコメントの欄 (design.md 7.2)。MCP・CLI の出力には、`agent_visible = 0` のコメントと、見えるコメントのない GitHub のスレッドを出さない
- [x] 1.6a MCP の `sync_reviews` (design.md 2.1・7.1): 読むだけの GitHub の client と、承認の鍵から派生させた結び付きの鍵の `approvalkey.LinkVerifier` を MCP に組み立てる (`internal/wire`、鍵を作らない)、間隔の上限 (60 秒・リポジトリの外のファイルで数える 1 時間 30 回・GitHub の残り・`gh_backoff` と未来の時刻の頭打ち)、出力は数と PR の様子だけ。archtest: `internal/mcpserver` は承認の鍵の口と書き込みの口を import しない
- [x] 1.7 テスト: design.md 10 章の「取り込み」(`sync_reviews` を含む) と「攻撃」(sbx の想定を含む)、書き手 (`LinkPR`・`StartFromPR` はユーザーだけ、`SyncPR` は `agent:cli` だけ断る)、移行 3
- [x] 1.8 早送り (design.md 5.7、ADR 0110): `gitrepo` に一時の bare リポジトリでの fetch と、手元への pack の移し替え (`index-pack`。手元では fetch しない)・動くものの一覧 (第 1 段階の `PushRuns` を広げる)・作業ツリーの確かめ (`--work-tree` で固定、足されるパスの lstat)・`update-ref`・oid への `merge --ff-only` (どれも `-c` の固定とフックなし)。app `FastForward` (`user:tui`、送り出しのロック)。TUI の `F` と確認の画面、できないときの案内 (5.2)
- [x] 1.9 テスト: design.md 10 章の「早送り」(sbx の想定: 設定・フック・filter・`.gitattributes`・`insteadOf`・`.git/worktrees/*/gitdir` の書き換えでコマンドが動かない)

## 2. PR を出したあとの往復と返信の下書き (段 2、2-2)
- [x] 2.1 `domain/review`: `published` で使える操作の表 (4.1)、`needs_agent` と「渡さない」の決まり (4.2)、`GHReply` (4.4。エージェントが書き換えたら `picked` と `resolve_on_send` を外す、送っている途中は直せない)。`domain/actor` に `OpDraftReply`・`OpPickReply`
- [x] 2.2 store の移行 4 (`gh_replies`・`resolve_on_send`・`hold`)。app `DraftReply`・`PickReply`・`SetResolveOnSend`・`SetHold`、`HandOff` で渡すスレッドのコメントを `agent_visible = 1` に、`HandOff`・`RequestReview`・`MarkAddressed`・`Reply`・`AddComment` を `published` で使えるように、`UpdateDescription` は断る、`Close` は PR が閉じているとき
- [x] 2.3 MCP・CLI: `draft_reply` (道具 11)・`wait_for_review` の `after_publish`・`change` にブランチの名前と `published` の既定・`list_threads` の `origin`・`get_review` の `pr.not_handed`・`next_action` の行 (7.3)・instructions (7.4)
- [x] 2.4 TUI: 対応の画面 (5.3)。段と `tab`、外部のコメントの印と種類と注、HTML のコメントの印、suggestion の見出し、入力欄の頭の文、修正の差分 (200 行まで)、`a`・`x`・`e`・`r`・`D`・`s`・`n`・`]`/`[`・スクロール、`seen`。渡すときの確かめの一覧と、渡したあとの貼る 1 行 (`c` で写す)
- [x] 2.5 テスト: 書き手 (ユーザーの下書きをエージェントが置き換えられない、`picked`・`hold` はユーザーだけ)、`needs_agent` (bot・外部の人・ユーザーの下書き・解決を選んだもの・APPROVED の本文)、エージェントに見せる範囲 (渡す前は出ない、渡したあとのコメントは次に渡すまで出ない)、往復、`after_publish` の有無、MCP の道具の一覧に送る・解決・merge・早送りがなく、取り込みは `sync_reviews` だけであること、teatest で対応の画面

## 3. 送る (段 3、2-3)
- [x] 3.1 store の移行 5 (outbox の作り直し、`approval_kind`・`target`、`(approval_kind, kind)` の CHECK)。第 1 段階の行の署名が v1 のまま合うこと、行の数と値が同じこと (テスト)
- [x] 3.2 `domain/outbox`: 種類 (`reply_thread`・`comment_pr`・`resolve_thread`・`request_reviews`・`merge_pr`)、操作ごとの指紋 (`RespondFingerprint`)、`SignedMessage` v2、`SafeToResend` の表、返信の本文の組み立て (6.3)、照合の決まり (6.5)
- [x] 3.3 `internal/github`: `AddThreadReply`・`AddPRComment`・`ResolveThread`・`RequestReviews`、照合と送り先の確かめの読み取り (`ThreadComments`・`PRComments`)。archtest: 書き込みは ghsync だけ
- [x] 3.4 `ghsync.Sender`: 種類ごとの送り方、返信とコメントの送る前の照合 (6.5)、送り先のスレッドが PR のものかの確かめ (6.2)、送れたあとの記録 (6.4。閉じた変更でも、ぶつかっても失敗しない)。app `ApproveRespond` (画面のメモリの値と DB を突き合わせる・20 まで)・retry・承認し直し・捨てる (照合の済まない返信の印を残す)
- [x] 3.5 TUI: 返信を送る確認の画面 (5.4)。開かない条件、開くときの取り込みの結果をメモリに持つ、初めの選択 (再依頼は関係者で未対応が残らない人だけ)、生の文字が既定と「見えない部分」「外の画像」の印、`space`、進み具合、`held`・`failed` の表示
- [x] 3.6 テスト: design.md 10 章の「送り出し」と「移行」、承認から送れたまでの往復
- [x] 3.7 本物で確かめる (ユーザーの了承を得て、使い捨てのリポジトリで 1 回: 返信・PR へのコメント・解決・再依頼) (再依頼は、viewer のほかにレビューする人がいないため本物では試せていない)

## 4. merge (段 4、2-4)
- [x] 4.1 `domain/outbox`: `MergeFingerprint` (base を含む)。`internal/github`: `PullRequestState`・`MergePullRequest`
- [x] 4.2 `ghsync.Sender` の merge の送り方 (6.6。指紋より先に読み直す)。app `ApproveMerge`。merge したら変更を閉じる
- [x] 4.3 TUI: merge の確認の画面 (5.5)。開く条件 (`mergeStateStatus` の各値と、返らないとき)、そろっていないものの表示、方法の選び方
- [x] 4.4 テスト: design.md 10 章の「merge」、teatest で merge の流れ
- [x] 4.5 本物で確かめる (使い捨てのリポジトリで 1 回。`mergeStateStatus` の値も確かめる)

## 5. 文書 (変えた段の PR に入れる)
- [x] 5.1 docs/tui.md・mcp.md・cli.md・agents.md・github.md・install.md (design.md 11 章。`sync_reviews` と早送りを含む)
- [x] 5.2 glossary・aggregates の第 2 段階の行・requirements の「未確認」
