# タスク

設計のレビューと、利用者の確認 (`APPROVED`) のあとに実装する。段ごとに Issue と PR にし、`go build ./... && go vet ./...` と変えたパッケージの `go test -race` が通る単位にする。リポジトリは一時ディレクトリの `gitfixture`、`XDG_CONFIG_HOME` も一時ディレクトリにし、利用者の store と設定には触らない。GitHub は偽のサーバーだけ。移行の番号 (7・8・9) は取り込む順で決まるので、段 1 と段 2 を並べるときはリーダーが順を決める。

## 1. 段 1: 下書きのレビューとして積む (#29、design-pending.md)
- [x] 1.1 `internal/settings/settings.go` (`ReviewConfig.Send`)・`internal/config/config.go` (`validate` で `submit`・`pending` だけ)
- [x] 1.2 `internal/domain/outbox` (`outbox.go` の Kind に `KindPendingReview`・`KindReviewBody`、`KindOf`・`SignedMessage`、`respond.go` の `RespondPayload.Mode`・`RespondOp` の `Pending`・`RespondDigest`): 送り方と seq の順 (design-pending.md 2・3 章)
- [x] 1.3 `internal/store/schema.go`: 移行 7 (outbox の作り直し・`gh_replies.on_pending`)。`internal/store/reply.go` の `posted` の書き込みに `on_pending`、`internal/store/outbox.go` の payload の読み分け
- [x] 1.4 `internal/github`: `review.go` の PR の読み取りに viewer の pending review (`reviews(first:1, states:[PENDING])`)、`respond.go` に `AddPendingReview`・`AddThreadReply` の `pullRequestReviewId`・`UpdateReviewBody`・pending review の読み直しと印の照合の問い合わせ
- [x] 1.5 `internal/ghsync/respond.go` (`Reply`・`Look`・新しい `EnsurePending`・`ReviewBody`)
- [x] 1.6 `internal/app/respond.go` (`PrepareRespond` に pending review の有無、`respondItems`・`ApproveRespond` の送り方)・`respond_send.go` (`sendRespond`・`respondNow`・`recordRespond`・`verifiedOthers` の pending)・`internal/app/sync.go` (`on_pending` を 0・2 にする)、`internal/domain/review/reply.go` の `NeedsAgentGH` (積んだ返信)
- [x] 1.7 `internal/readmodel`・`internal/mcpserver/tools.go`・`internal/cli`: `reply_draft.on_pending`、`pr.send_mode`、`next_action` の文
- [x] 1.8 `internal/tui/respond.go` (`renderSend`・`sendLines`・`sendKey` の `p`、進み具合)
- [x] 1.9 `internal/testsupport/fakegithub`: pending review (viewer に 1 つ、作る・足す・本文・断り)
- [x] 1.10 テスト: design-pending.md 7 章。文書: `docs/tui.md` (送り方と `p`)、`docs/agents.md`・設定の書き方 (`[review] send`)
- [x] 1.11 `docs/design/adr/0103-github-api.md` を改訂する: pending review を使う条件 (送り方が pending のとき・既にあるものに追記)、照合 (印・読み直した id)、ブラウザの下書きとの関係 (作って提出は断る・足す)。「pending review は使わない」の決まりを置き換える

## 2. 段 2: ほかの人の PR を取ってきて読む (design-theirs.md)
- [x] 2.1 `internal/domain/review/review.go` (`Role` の `RoleTheirs`、`Change` の操作の可否)・`internal/domain/actor` (`Can` の表)
- [x] 2.2 `internal/store/schema.go`: 移行 8 (`changes` の作り直し、外部キーを止める移行の印と `foreign_key_check`)。`internal/store/review.go` (`InsertChange`・読み取りの `role`、`pr:<番号>` での引き方)、横断の読み取りに `role = 'mine'`
- [x] 2.3 `internal/gitrepo/fastforward.go` の一時のリポジトリ・fetch・pack の部品を、PR の取り込み (`FetchPR`: `refs/pull/<n>/head` と base、1,000 コミット・512 MiB) で使えるよう分ける。`refs/yugao/pr/<n>/{head,base,keep/*}` の書き込みと消し方
- [x] 2.4 `internal/github/review.go`: PR の読み取りに作者・`baseRefOid`・`viewerDidAuthor`・題・本文・数
- [x] 2.5 `internal/ghsync`: `fastforward.go` に並べて PR を取ってくる関数、結び付きの署名 (`role` 入り)
- [x] 2.6 `internal/app`: `review.go` に `StartTheirs(ctx, actor, number)`、`sync.go` で head が変わったら取ってきて `Refresh`、閉じたら ref を消す。`cross.go` (`Cross.Others` を 1 つのリポジトリで使う口、`theirs` の行の印)
- [x] 2.7 `internal/readmodel`・`internal/mcpserver/tools.go` (`startReview` の `pr`、`external`、断る道具)・`internal/cli/review.go` (`reviewStart` の `--pr` を断る、`pr:<番号>`)
- [x] 2.8 `internal/tui`: `cross_view.go` の行の `enter` (確かめの 1 行と開く)、一覧の `O` と `theirs` の段、概要の PR の作者・本文 (外部の印)
- [x] 2.9 `internal/wire`: 取ってくる部品をつなぐ
- [x] 2.10 テスト: design-theirs.md 5 章。文書: `docs/tui.md`・`docs/agents.md`・`docs/mcp.md`・`docs/cli.md`、`docs/design/stages.md` の第 3 段階の表、CLAUDE.md

## 3. 段 3: 下書きとレビューの送り出し (design-review.md 1〜3 章)
- [x] 3.1 `internal/domain/review/reply.go` (位置つきの下書き、コメント 0 のローカルのスレッド、`theirs` での書ける場所、上限)・`internal/domain/outbox` (`ApprovalReview`・`KindSubmitReview`・`KindReviewThread`、`ReviewPayload`・`ReviewDigest`)
- [x] 3.2 `internal/store/schema.go`: 移行 9 (outbox の CHECK に `review_pr`)。`internal/store/outbox.go` の payload の読み分け
- [x] 3.3 `internal/github`: `SubmitReview` (`addPullRequestReview` の event・threads)・`AddReviewThread`・viewer のレビューの印の照合
- [x] 3.4 `internal/ghsync`: レビューの送り出しと照合
- [x] 3.5 `internal/app`: 新しい `review_send.go` (`PrepareReview`・`ApproveReview`・送る・記録)、`review.go` の `DraftReply` の位置
- [x] 3.6 `internal/mcpserver/tools.go` (`draft_reply` の位置)・`internal/cli/thread.go` (`draft-reply` の `--path`・`--line`)・`internal/readmodel`
- [x] 3.7 `internal/tui`: 新しい `review_send.go` (確認の画面、`p`・`v`)、差分の画面の `W`、概要の `S`
- [x] 3.8 `internal/testsupport/fakegithub`: `addPullRequestReview` (event・threads)・`addPullRequestReviewThread`・viewer のレビューの一覧
- [x] 3.9 テスト: design-review.md 6 章の段 3 の分。文書: `docs/tui.md`・`docs/agents.md`

## 4. 段 4: 自分のスレッドを確かめて解決する (design-review.md 4 章)
- [x] 4.1 `internal/app/sync.go`: `theirs` の「返事あり」(`gh_awaiting`) と「新しい push」
- [x] 4.2 `internal/app/review_send.go`: 返信と解決の段 (viewer が立てたスレッドだけ、GitHub から読んだ値で)、レビューなしで返信と解決だけ
- [x] 4.3 `internal/tui`: 対応の画面の修正の差分 (`originalCommit` から、パスの一致で絞る)、一覧・概要・横断の画面 (`cross_view.go`) の「返事あり n」
- [x] 4.4 `internal/app/cross.go`・`internal/store` の横断の読み取りに `theirs` の数
- [x] 4.5 テスト: design-review.md 6 章の段 4 の分。文書: `docs/tui.md`、`docs/requirements.md` の未確認の項目を、本物で確かめた結果で直す
- [x] 4.6 archive (yugao-coder の 6)
