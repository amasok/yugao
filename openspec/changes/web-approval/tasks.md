# タスク

設計のレビューと、利用者の確認 (`APPROVED`) のあとに実装する。段階ごとに担当を替え、各段階で `go build ./... && go vet ./...` と変えたパッケージの `go test -race` が通る単位にする。リポジトリは `gitfixture`、`XDG_CONFIG_HOME` は一時ディレクトリ、GitHub は `fakegithub`。本物のブラウザ・認証器は使わず、テストはソフトウェアの鍵で assertion を作る。各段階の reviewer にはセキュリティの観点 (書き手の詐称・手元の Web サーバー・WebAuthn) を入れる。

## 1. 書き手 `user:web` と store
- [ ] 1.1 `internal/domain/actor/actor.go`: `UserWeb` を足し、`Kind()` で `KindUser`。`webOps` (`OpApprove`・`OpApproveRespond`・`OpApproveMerge`・`OpApproveReview`) を足し、`Can` で `user:web` はそれだけに絞る。`Check` の文は今の `ErrUserOnly` (design.md 2 章)
- [ ] 1.2 `internal/store/schema.go`: `migrations` の末尾に、outbox (と theirs のレビューの行の表) の `approved_by` の CHECK を `IN ('user:tui','user:web')` に替える作り直しと、表 `web_approvals` (`approval_id`・`credential_id`・`challenge`・`client_data_json`・`authenticator_data`・`signature`・`created_at`) を足す。`internal/store/outbox.go` の INSERT はそのまま
- [ ] 1.3 `internal/archtest`: `actor.UserWeb` を参照してよいのは `internal/webui`・`internal/app` (確かめのため)・`internal/domain/actor`、`actor.UserTUI` は `internal/tui`・`internal/app`・`internal/domain/actor` だけ (テストを除く)
- [ ] 1.4 ADR: `docs/design/adr/0112-web-approval-with-user-verification.md` を「採用」にし、`0101` の「結果」の Web UI の行に 0112 への参照を足す
- テスト: `actor` の表 (user:web で承認 4 つだけ ○)、マイグレーション (design-web.md 7 章の最後)

## 2. 本人確認の部品
- [ ] 2.1 `internal/webauthn` (新しい、`testguard`): `VerifyAssertion(cfg, stored, in) (Result, error)`・`VerifyRegistration(cfg, in) (Credential, error)`。ES256・RS256、clientDataJSON・authenticatorData・rpIdHash・旗・sign count (design.md 3.2)。ファイル・ネットワークに触れない
- [ ] 2.2 `internal/approvalkey`: `web-credentials.json` の `LoadCredentials`・`SaveCredentials`・`RemoveCredential`・`UpdateSignCount` (鍵と同じファイルの確かめ、承認の鍵の HMAC、付け替えで書く)
- [ ] 2.3 `internal/settings/settings.go`・`internal/config`: `WebApproval WebApprovalConfig \`toml:"web_approval"\`` (`Enabled bool`)
- [ ] 2.4 `internal/browser`: `OpenLoopback(url)` (`http://localhost:<port>/` だけ。`Open` は https だけのまま)
- [ ] 2.5 archtest: `internal/webauthn` の依存 (標準ライブラリだけ)、新しいパッケージを `rules_test.go` に足す
- テスト: design-web.md 7 章の `internal/webauthn` と登録のファイルのもの

## 3. 承認の口
- [ ] 3.1 `internal/app`: 承認の指紋の全体を承認と同じ計算で出す `ApprovalDigests(preview)` を、`publish.go` の `Approve`・`respond.go` の `ApproveRespond`・`merge.go` の `ApproveMerge`・`review_send.go` の `ApproveReview` の指紋の作り方から切り出す (振る舞いを変えない)
- [ ] 3.2 `internal/app`: `WebProof` (外から作れない欄。`internal/webauthn` の `Result` と、画面ごとの指紋の全体から作る `NewWebProof`) と `ApproveVerified(ctx, by, preview, proof)`。トランザクションの中で指紋を作り直して `proof` と比べ、記録に `web_approvals` を足す。`Approve*` は `by == user:web` を断り、`ApproveVerified` は `user:web` 以外を断る (design.md 2・4.3)
- [ ] 3.3 `internal/readmodel/approval.go`: `recorded.approved_by` を足す (`ApprovalOf`)。`internal/tui` の概要の送り出しの行に「Web で承認」の印
- テスト: 書き手の表 (design-web.md 7 章の「書き手」)、`ApproveVerified` の指紋の違い、`approved_by` の出力 (CLI と MCP で同じ)

## 4. Web サーバー
- [ ] 4.1 `internal/webui` (新しい、`testguard`): サーバー (`127.0.0.1`・`::1`、port 0)、守りの中継ぎ (Host・トークンと cookie・Origin・CSRF・Content-Type・Sec-Fetch-Site・ヘッダー・上限、design.md 5 章)、`/api/screens`・`refresh`・`approve/begin`・`approve/finish` (design-web.md 3 章)、画面の作り直しと承認の選び (design.md 4・6.2)、15 分で止まる。同梱の `index.html`・`app.js`・`app.css` (`go:embed`、`textContent` だけ)
- [ ] 4.2 `internal/wire`: `OpenWeb` (TUI と同じ `Publish`・`Respond`・`Merge`・`ReviewSend` の組み立てに、`approvalkey` の鍵の一覧と `web.lock`)
- [ ] 4.3 `cmd/yugao`: `web` のサブコマンド (`enabled`・鍵・承認の鍵の確かめ、`OpenLoopback`、`--print-url`)
- テスト: design-web.md 7 章の `internal/webui` と「承認」と「無効の設定」

## 5. TUI の鍵の登録と文書
- [ ] 5.1 `internal/tui`: 一覧の `W` で鍵の画面 (一覧・`a`・`x`)、登録専用のサーバー (`internal/webui` の登録の口を使う) と `y`/`n` の確かめ、2 つ目の登録・時間切れ (design-web.md 4 章)
- [ ] 5.2 文書: `docs/web.md`・`docs/en/web.md` (新しい)、`docs/cli.md`・`docs/mcp.md` と英語版、CLAUDE.md のパッケージの表 (design-web.md 6 章)
- テスト: design-web.md 7 章の「登録」
