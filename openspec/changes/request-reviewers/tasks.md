# タスク

設計のレビューと、利用者の確認 (`APPROVED`) のあとに実装する。段階ごとに `go build ./... && go vet ./...` と変えたパッケージの `go test -race` が通る単位にする。リポジトリは一時ディレクトリの `gitfixture`、`XDG_CONFIG_HOME` も一時ディレクトリにし、利用者の store と設定には触らない。GitHub は偽のサーバーだけ。

## 1. 形・承認・送る部品 (domain・store・github・ghsync・設定)
- [x] 1.1 `internal/domain/review`: `ReviewerName` (種類・小文字の名前)・`ParseReviewerName`・`ParseReviewers` (前後の空白と `@`、15 まで、重なり、org と持ち主の比べ)、`MaxReviewers = 15` (design.md 2.1)
- [x] 1.2 `internal/domain/outbox` (`outbox.go`・`respond.go`): `TeamReviewer`、`RespondPayload.Teams` と `own()` のチームの足し方、`RequestPayload`・`RequestDigest`、`KindOf(ApprovalPublish, KindRequest)`、`SignedMessage` で `publish_pr` の `request_reviews` を v2 に、`NewApproval` の確かめ、`Op.Request *RequestPayload`、`NewRespondApproval` で全体の値から `Teams` を消す (`Reviewers` と同じ)、`RespondChanges` にチーム (4 章)
- [x] 1.3 `internal/domain/actor`: `Can` の表に「案を置く」(エージェントだけ)
- [x] 1.4 `internal/store/schema.go`: マイグレーション 6 (outbox の作り直しで CHECK に `('publish_pr','request_reviews')`、`changes.proposed_reviewers`)。store の変更の読み書き (`proposed_reviewers` の JSON、4 KiB、`termsafe.Unmarshal`)、`internal/store/outbox.go` の payload の読み書きの分け方 (`publish_pr` の `request_reviews` は `RequestPayload`、`termsafe.Unmarshal`)、依頼が `done` のときに案を空にする書き込み (2.2・6 章)
- [x] 1.5 `internal/github/respond.go`: `RequestReviews(ctx, prID, users, teams)` と `teamIds`。新しい `reviewers.go` に名前を id に直す問い合わせ (ユーザーとチームを別に、`errors` の `path` ごとの扱い、3 章)。`review.go` の PR の読み取りの `reviewRequests` に `... on Team { id combinedSlug }`、持ち主の `__typename`
- [x] 1.6 `internal/ghsync/respond.go`: `Sender.RequestReviews` のチーム、`publish_pr` の依頼を送る関数、`LookupReviewers` の確かめ (`ValidNodeID`・名前が同じか)、`review.PRRead` に頼まれているチーム (メモリだけ)
- [x] 1.7 `internal/settings/settings.go`・`internal/config/config.go`: `[review] reviewers` と `validate` (50 まで、形)
- [x] 1.8 `internal/testsupport/fakegithub` (`respond.go`・`pulls.go`): `user`・`organization.team` の問い合わせ、`requestReviews` の `teamIds`、`reviewRequests` のチーム、`NOT_FOUND`・`INSUFFICIENT_SCOPES` の部分的な失敗、依頼を断る設定
- [x] 1.9 テスト: design.md 10 章の domain・store・ghsync/github・設定

## 2. ユースケースとエージェントの道具 (app・readmodel・MCP・CLI)
- [x] 2.1 `internal/app/publish.go`: `Remote` に `LookupReviewers`、`Prepare` で候補を作る (`PublishPreview.Reviewers`)、`ApproveInput.Reviewers` と `Approve` の確かめと seq 3、`Send`・`sendOne` の依頼 (送り先は署名した PR の結び付き)、`finish` の取り消しを操作の単位に (`<承認>#<seq>`、`sendOne` は両方を確かめる、5.2)、承認し直しでの選びの引き継ぎ (9.1)
- [x] 2.2 `internal/app/respond.go`・`respond_send.go`: `respondItems` の候補 (案・設定・頼み済み)、開く条件 (`ErrNothingToSend`)、前の依頼のレビュアーを初めから選ぶ (5.3)、前にレビューした人と案のまとめ方 (2.2)、`ApproveRespond` のチーム。`internal/app/publish.go` の `Query.opsOf` と進み具合に `publish_pr` の依頼
- [x] 2.3 `internal/app/review.go`: `ProposeReviewers(ctx, actor, change, names)` (7 章)。`next_action` の文
- [x] 2.4 `internal/readmodel`: 変更に `proposed_reviewers`、確認の画面の候補の行 (`PublishReviewer`・`RespondReviewer` にチームと出どころ)
- [x] 2.5 `internal/mcpserver/tools.go`: `propose_reviewers` (14 個目)。`internal/cli/review.go`: `reviewers` の下位コマンド
- [x] 2.6 `internal/wire`: 設定の候補と `LookupReviewers` をつなぐ
- [x] 2.7 テスト: design.md 10 章の app とエージェント (偽の GitHub に届く順、`held` の場面、道具が何も送らないこと)

## 3. 画面と文書
- [ ] 3.1 `internal/tui/publish.go`: 「レビューを頼む」の段 (`renderPublish`・`publishLines`・`publishKey` の `r`・`space`・`+`、`approve` で渡す値)、進み具合の「レビューの依頼」(9.1)
- [ ] 3.2 `internal/tui/respond.go`: 段の名前と行 (チーム・出どころ・頼み済み)、`+`、何も選ばない `y` (9.2)
- [ ] 3.3 テスト: design.md 10 章の TUI
- [ ] 3.4 文書: `docs/tui.md` (2 つの確認の画面の段とキー)、`docs/agents.md`・`docs/mcp.md`・`docs/cli.md` (`propose_reviewers` / `yugao review reviewers`、案は送られないこと)、設定の書き方 (`[review] reviewers`)、CLAUDE.md の MCP の道具の数
