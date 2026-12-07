# タスク

設計のレビューと、利用者の確認 (`APPROVED`) のあとに実装する。段階ごとに担当を替え、各段階で `go build ./... && go vet ./...` と変えたパッケージの `go test -race` が通る単位にする。リポジトリは `gitfixture`、`XDG_CONFIG_HOME` は一時ディレクトリ、GitHub は `fakegithub`。本物のブラウザ・認証器は使わず、テストはソフトウェアの鍵で assertion を作る。各段階の reviewer にはセキュリティの観点 (書き手の詐称・手元の Web サーバー・WebAuthn) を入れる。テストの一覧は design-web.md 8 章。

## 1. 書き手 `user:web` と store
- [x] 1.1 `internal/domain/actor/actor.go`: `UserWeb` を足し、`Kind()` で `KindUser`。`webOps` (`OpApprove`・`OpApproveRespond`・`OpApproveMerge`・`OpApproveReview`・`OpRefresh`・承認の用意の `OpSync`) を足し、`Can` で `user:web` はそれだけに絞る。今の `Approve*` (`internal/app` の `publish.go`・`respond.go`・`merge.go`・`review_send.go`) に `by == user:web` を断る確かめを、この段で入れる (design.md 2 章)
- [x] 1.2 `IsUser()` の洗い出し: `internal/app/reply.go` (26・205 行あたり)・`cross.go` (448)・`theirs.go` (186・516)・`sync.go` (228 の force)、`internal/domain/review/thread.go` (147・192)・`reply.go` (351・360) を、`== actor.UserTUI` に替えるか `user:web` を許すかを 1 つずつ決める (design.md 2 章の原則)。記録の読み (`cm.Author.IsUser()`・`WrittenBy.IsUser()`) は kind のまま
- [x] 1.3 `internal/store/schema.go`: `migrations` の末尾に、`outbox` の `approved_by` の CHECK を `IN ('user:tui','user:web')` に替える作り直しと、表 `web_approvals` (`approval_id`・`credential_id`・`challenge_input`・`client_data_json`・`authenticator_data`・`signature`・`created_at`) を足す
- [x] 1.4 `internal/domain/outbox/outbox.go`: `ErrBadSignature` の文の「この PC の TUI で承認されたものではありません」を「この PC で承認されたものではありません」に
- [x] 1.5 `internal/archtest`: `actor.UserWeb` を参照してよいのは `internal/webui`・`internal/app`・`internal/domain/actor`、`actor.UserTUI` は `internal/tui`・`internal/app`・`internal/domain/actor` だけ (テストを除く)
- [x] 1.6 ADR: `0112` を「採用」にし、`0101` の「結果」の Web UI の行と `0100` の決めたことの 3 に 0112 への参照を足す
- テスト: `actor` の表、`app` の `by` を取る公開のメソッドを `user:web` で呼ぶ表 (`Approve*` も断る)、1.2 で替えた箇所、マイグレーション

段 1 からの申し送り:
- `actor.UserWeb` は種類 user。`Can` は `webOps` (承認の 4 つ・`OpRefresh`・`OpSync`) だけを許し、ほかは `actor.ErrTUIOnly` (エージェントだけの操作は今までどおり `ErrAgentOnly`)。`OpRefresh`・`OpSync`・`OpApprove` を確かめる公開のメソッドのうち承認の用意でないもの (`Refresh`・`SyncPR`・`Cross.SyncOwn`・`FetchTheirs`・`Retry`・`Discard`・`LookupReviewer`) は、`internal/app/webactor.go` の `tuiOnly` で `user:web` を断る。`Prepare`・`PrepareRespond`・`PrepareMerge`・`PrepareReview`・`ReadForSend` は `user:web` で通る (中の `refresh` と `ReadForSend` も)。
- 今の `Approve*` は `refuseWebApprove` で `user:web` を `app.ErrWebApproveNeedsProof` で断る。3.2 の `ApproveVerified` は、この確かめを通らない中の段 (承認を積む部分) を `user:web` で呼ぶ形にする。`outbox.New*Approval` は `actor.Check` だけなので `user:web` で作れる (署名の文にも `approved_by` が入る)。
- 1.2 の決め: `internal/app` の `reply.go` の `githubThread`・`draftThread` は `!= actor.UserTUI` (`user:web` はエージェントと同じだけしか届かない。呼ぶ道は `Check` で既に断る)、`theirs.go` の確認つきの開始は `!= actor.UserTUI`、`FetchTheirs`・`SyncOwn` は `tuiOnly`、`sync.go` の force は `== actor.UserTUI`。`internal/domain/review` の `thread.go` (`NewComment`・`VisibleTo`・`NeedsAgent`)・`reply.go` (`writeDraft`) は kind のまま: `VisibleTo` は承認の画面を作る読みなので `user:web` にも見せ、`NewComment`・`writeDraft` は app の `Check` が `user:web` を通さない (archtest で domain/review は `UserTUI` を参照できない)。
- 表 `web_approvals` は `approval_id` が主キーで、列はすべて TEXT。store の driver は読んだ値をすべて termsafe に通す (BLOB も文字として)ので、3.2 では `challenge_input`・`client_data_json`・`authenticator_data`・`signature` を base64url で入れる (`credential_id` も base64url のまま)。
- archtest の `UserTUI` の許しに `scripts/demodata` (説明書きの作り物のデータ) を足した。

## 2. 本人確認の部品と鍵のファイル
- [ ] 2.1 `internal/webauthn` (新しい、common の層、`testguard`): `VerifyAssertion(cfg, creds, in) (Result, error)`・`VerifyRegistration(cfg, in) (Credential, error)`。ES256 (P-256)・RS256 (2048 ビット以上)、design.md 3.2 の 1〜5。`Result` の欄は外に出さない
- [ ] 2.2 `internal/app`: ポート `WebCredentials` (`Load`・`Add`・`Remove`・`RaiseSignCount`)。`internal/approvalkey` に `web-credentials.json` の実装 (鍵と同じファイルの確かめ、用途の印つきの HMAC、`web-credentials.lock` の中で読み直して書く、`RaiseSignCount` はある id だけを大きい方に)
- [ ] 2.3 `internal/settings/settings.go`・`internal/config`: `WebApproval WebApprovalConfig \`toml:"web_approval"\`` (`Enabled bool`)
- [ ] 2.4 `internal/browser`: `OpenLoopback(url)` (`http://localhost:<port>/` だけ。`Open` は https だけのまま)
- [ ] 2.5 `internal/archtest/rules_test.go`: `internal/webauthn` を common、`internal/webui` を入口の層に足す
- テスト: design-web.md 8 章の `internal/webauthn`、鍵のファイル (ロック・消した鍵を書き戻さない・HMAC・権限)

## 3. 承認の口と読むだけの揃え
- [ ] 3.1 `internal/app`: 承認の指紋の全体を承認と同じ計算で出す `ApprovalDigests(preview)` を、`publish.go` の `Approve`・`respond.go` の `ApproveRespond`・`merge.go` の `ApproveMerge`・`review_send.go` の `ApproveReview` の指紋の作り方から切り出す (振る舞いを変えない)
- [ ] 3.2 `internal/app`: `ChallengeInput` (JSON の配列、design.md 4.2)、`WebProof` と `NewWebProof(result, input)`、`ApproveVerified(ctx, by, preview, proof)` (design.md 4.3 の 3 つの確かめ、`web_approvals` に記録)。`ApproveVerified` は `user:web` 以外を断る
- [ ] 3.3 `internal/readmodel`: `WebScreen` (`screens[]` の要素と `github` の欄。欄の表 `approval_test.go` に区分 `fieldWeb`)。`approval.go` の `ApprovalOf` に `recorded.approved_by`
- [ ] 3.4 `internal/tui`: 概要の送り出しの行に「Web で承認」の印
- [ ] 3.5 `internal/archtest/publish_test.go`: `ApproveVerified`・`NewWebProof` は webui だけ、`Approve*` は tui のまま
- テスト: design-web.md 8 章の「承認」のうち `app` のもの、`approved_by` の出力 (CLI と MCP で同じ)

## 4. Web サーバー
- [ ] 4.1 `internal/webui` (新しい、`testguard`): サーバー (`127.0.0.1`・`::1`、port 0)、守り (design-web.md 5 章)、`/api/screens`・`refresh`・`approve/begin`・`approve/finish`・`results` (design-web.md 3 章)、画面の id に結ぶ 3 つと作り直し・1 変更 1 画面・6.2 の選べない画面 (design.md 4・6 章)、承認と送り出しはサーバーの ctx、`POST` が 15 分ないと止まる。同梱の `index.html`・`app.js`・`app.css` (`go:embed`、`textContent` だけ)
- [ ] 4.2 `internal/wire`: `OpenWeb` (TUI と同じ `Publish`・`Respond`・`Merge`・`ReviewSend` の組み立て、`WebCredentials`、`web.lock`)
- [ ] 4.3 `cmd/yugao`: `web` のサブコマンド (`enabled`・鍵・承認の鍵の確かめ、`OpenLoopback`、`--print-url`)
- [ ] 4.4 `internal/archtest/publish_test.go`: `Prepare*`・`ReadForSend` を webui にも許す。`WithSigner`・`WithResponding` は wire と app のまま
- テスト: design-web.md 8 章の `internal/webui`・「承認」・「無効の設定」、`cmd/yugao` の `web` が `wire.OpenWeb` で組むこと

## 5. TUI の鍵の登録と文書
- [ ] 5.1 `internal/app`: ポート `WebRegistrar` (登録のサーバーを立て、受け付けた鍵と割り込みの合図を返す)。`internal/webui` に実装 (登録のページ、`navigator.webdriver`、登録の直後の `get`、design.md 3.1 の 4 の取り消し)、`internal/wire` でつなぎ、`cmd/yugao` が TUI に渡す (`Asker` と同じ)
- [ ] 5.2 `internal/tui`: 一覧の `W` で鍵の画面 (一覧・`a`・`x`)、`y`/`n` の確かめ、時間切れ (design-web.md 4 章)。保存と消すは `WebCredentials` を通す
- [ ] 5.3 文書: `docs/web.md`・`docs/en/web.md` (新しい)、`docs/cli.md`・`docs/mcp.md` と英語版、CLAUDE.md のパッケージの表 (design-web.md 7 章)。archive のときに `openspec/specs/approval-report/spec.md` の Purpose の「承認は TUI の画面が正」を「承認は人の入口 (TUI と Web) の画面が正」に
- テスト: design-web.md 8 章の「登録」
