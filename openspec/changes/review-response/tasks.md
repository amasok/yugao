# タスク

設計のレビューと、ユーザーの確認のあとに実装する。design.md 1 章の段に分け、どの段も 1 つの PR (大きければ 2 つ) で `go build ./... && go vet ./... && go test -race ./...` が通る単位にする。git は一時ディレクトリのリポジトリ、GitHub は偽の GraphQL (`fakegithub`) でテストし、本物の GitHub には design.md 10 章の決まりのときだけ書く。移行の番号 (3〜5) は、取り込む順番をリーダーが決める。

## 1. 取り込み (段 1、stages.md の 2-1)
- [ ] 1.1 `internal/github`: `PullRequestReview` (design.md 2.2 のクエリ、ページ送り、40 回の上限)。`fakegithub` に PR・レビュー・review thread・コメント・CI の様子を持たせる
- [ ] 1.2 `ghsync.Importer`: 2.3 の確かめ (PR のブランチと repo、login・本文・パス・行・URL・oid・node id・数)、内側の型への写し
- [ ] 1.3 store の移行 3 (threads・comments の列、`pr_snapshots`)。GitHub の行の「あれば直す」書き方、消えたものの扱い (全部読めたときだけ)
- [ ] 1.4 `domain/review`: `Origin`、GitHub のスレッドの状態の写し方 (2.4 の 2)、今の位置 (GitHub の head → 手元の head の `anchor.Map`、`gh_outdated_local`)。app `SyncPR` (変更が `published` で PR が同じことを条件に 1 つのトランザクション)・`LinkPR` (2.5)。`MERGED` で変更を閉じる
- [ ] 1.5 TUI: 一覧の PR の様子、概要の GitHub の段とスレッドの一覧、`g`・起動時・概要を開いたとき・5 分ごとの裏の取り込み (10 秒あける)、`L`、「新」の印 (`seen_at`)、取り込めなかったときの知らせ、GitHub のブランチに手元にないコミットがあるときの知らせ
- [ ] 1.6 readmodel・MCP・CLI の出力に GitHub のスレッドとコメントの欄 (design.md 7.2 の `origin`・`github`・`author_kind: github`・`external`・`pr`)
- [ ] 1.7 テスト: design.md 10 章の「取り込み」と「攻撃」、書き手 (`SyncPR`・`LinkPR` はユーザーだけ)、移行 3

## 2. PR を出したあとの往復と返信の下書き (段 2、2-2)
- [ ] 2.1 `domain/review`: `published` で使える操作の表 (4.1)、`needs_agent` の決まり (4.2)、`GHReply` (4.3)。`domain/actor` に `OpDraftReply`・`OpPickReply`
- [ ] 2.2 store の移行 4 (`gh_replies`・`resolve_on_send`)。app `DraftReply`・`PickReply`・`SetResolveOnSend`、`HandOff`・`RequestReview`・`MarkAddressed`・`Reply`・`AddComment` を `published` で使えるように、`UpdateDescription` は断る
- [ ] 2.3 MCP・CLI: `draft_reply` (道具 11)・`wait_for_review` の `after_publish`・`list_threads` の `origin`・`next_action` の行 (7.3)・instructions (7.4)
- [ ] 2.4 TUI: 対応の画面 (5.3)。外部のコメントの印と注、HTML のコメントの印、suggestion の見出し、修正の差分 (200 行まで)、`a`・`x`・`e`・`R`・`r`・`D`・`]`/`[`
- [ ] 2.5 テスト: 書き手 (ユーザーの下書きをエージェントが置き換えられない、`picked` はユーザーだけ、本文が変わると `picked` が戻る)、往復 (取り込む → 渡す → 待つ → 直す・下書き → 頼む → 並ぶ)、`after_publish` の有無、MCP の道具の一覧に送る・解決・merge・取り込みがないこと、teatest で対応の画面

## 3. 送る (段 3、2-3)
- [ ] 3.1 store の移行 5 (outbox の作り直し、`approval_kind`、行の数の確かめ)。第 1 段階の行の署名が v1 のまま合うこと
- [ ] 3.2 `domain/outbox`: 種類 (`reply_thread`・`comment_pr`・`resolve_thread`・`request_reviews`・`merge_pr`)、`RespondFingerprint`、`SignedMessage` v2、`SafeToResend` の表、返信の本文の組み立て (6.3)
- [ ] 3.3 `internal/github`: `AddThreadReply`・`AddPRComment`・`ResolveThread`・`RequestReviews`、照合の読み取り (`ThreadComments`・`PRComments`)。archtest: 書き込みは ghsync だけ
- [ ] 3.4 `ghsync.Sender`: 種類ごとの送り方と照合 (6.5)、送れたあとの記録 (6.4)。app `ApproveRespond` (画面の値と比べる・20 まで)・retry・承認し直し・捨てる
- [ ] 3.5 TUI: 返信を送る確認の画面 (5.4)。開かない条件、初めの選択、`space`、進み具合、`held`・`failed` の表示
- [ ] 3.6 テスト: design.md 10 章の「送り出し」と「移行」、承認から送れたまでの往復
- [ ] 3.7 本物で確かめる (ユーザーの了承を得て、使い捨てのリポジトリで 1 回: 返信・PR へのコメント・解決・再依頼)

## 4. merge (段 4、2-4)
- [ ] 4.1 `domain/outbox`: `MergeFingerprint`。`internal/github`: `PullRequestState`・`MergePullRequest`
- [ ] 4.2 `ghsync.Sender` の merge の送り方 (6.6)。app `ApproveMerge`。merge したら変更を閉じる
- [ ] 4.3 TUI: merge の確認の画面 (5.5)。開く条件と、そろっていないものの表示、方法の選び方
- [ ] 4.4 テスト: design.md 10 章の「merge」、teatest で merge の流れ
- [ ] 4.5 本物で確かめる (使い捨てのリポジトリで 1 回。`mergeStateStatus` の値も確かめる)

## 5. 文書 (段 3 と 4 で、変えた段の PR に入れる)
- [ ] 5.1 docs/tui.md・mcp.md・cli.md・agents.md・github.md (design.md 11 章)
- [ ] 5.2 glossary・aggregates の第 2 段階の行・requirements の「未確認」
