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
- [x] 2.1 `internal/webauthn` (新しい、common の層、`testguard`): `VerifyAssertion(cfg, creds, in) (Result, error)`・`VerifyRegistration(cfg, in) (Credential, error)`。ES256 (P-256)・RS256 (2048 ビット以上)、design.md 3.2 の 1〜5。`Result` の欄は外に出さない
- [x] 2.2 `internal/app`: ポート `WebCredentials` (`Load`・`Add`・`Remove`・`RaiseSignCount`)。`internal/approvalkey` に `web-credentials.json` の実装 (鍵と同じファイルの確かめ、用途の印つきの HMAC、`web-credentials.lock` の中で読み直して書く、`RaiseSignCount` はある id だけを大きい方に)
- [x] 2.3 `internal/settings/settings.go`・`internal/config`: `WebApproval WebApprovalConfig \`toml:"web_approval"\`` (`Enabled bool`)
- [x] 2.4 `internal/browser`: `OpenLoopback(url)` (`http://localhost:<port>/` だけ。`Open` は https だけのまま)
- [x] 2.5 `internal/archtest/rules_test.go`: `internal/webauthn` を common、`internal/webui` を入口の層に足す
- テスト: design-web.md 8 章の `internal/webauthn`、鍵のファイル (ロック・消した鍵を書き戻さない・HMAC・権限)

段 2 からの申し送り:
- `webauthn.VerifyAssertion(cfg, creds, in)`: `cfg` は `Config{RPID: "localhost", Origin: "http://localhost:<port>"}`、`in` は `AssertionInput` (`Challenge` はサーバーが作った期待する値。ブラウザの値ではない)。design.md 3.2 の 1 のうち「このサーバーが作った・2 分以内・使ったらすぐ消す」は**呼ぶ側 (段 4 の webui のセッション) の担当**で、webauthn は clientDataJSON の challenge との一致 (16 バイト以上) だけを見る。`creds` は確かめのたびに `WebCredentials.Load()` で読み直したものを渡す。
- `Result` は欄を出さず、`OK()`・`CredentialID()`・`Challenge()`・`ClientDataJSON()`・`AuthenticatorData()`・`Signature()`・`SignCount()` で読む (写しを返す)。`NewWebProof` は `OK()` が偽なら断る。
- sign count の保存: 確かめのあとに `WebCredentials.RaiseSignCount(id, result.SignCount())` を呼び、**エラーなら承認しない** (`approvalkey.ErrWebCredentialGone` = その間に TUI で消された、`webauthn.ErrSignCount` = 同じ数の別の承認が先に通った・写された鍵)。ロックの中で比べるので、Load と保存の間の競合はここで捕まる。
- `VerifyRegistration(cfg, in)` は `RegistrationInput` に create の結果 (`getAuthenticatorData()`・`getPublicKey()`・`getPublicKeyAlgorithm()`) と、直後の get (`Proof`、別の challenge) をまとめて渡す。返る `Credential` の `SignCount` は Proof のもの、`CreatedAt` は空 (`Add` が付ける)。段 5 の登録の流れは、create を受けたら get を求め、両方そろってから 1 回呼ぶ。
- `approvalkey.NewWebCredentials(key)` は承認の鍵と同じフォルダの `web-credentials.json`。`Add` は、署名が合わない・承認の鍵がない・形が壊れたファイルを `web-credentials.json.bad-<時刻>` に移して新しい鍵 1 つで作り直す (TUI の `y` だけが呼ぶ前提。エラーの文が「W で登録し直して」と案内するため)。`Remove`・`RaiseSignCount` は作り直さない。置き場所の問題 (リンク・持ち主・権限・リポジトリの中) は作り直さずに断る。`approvalkey` は `app` を import できないので、`app.WebCredentials` を満たすことの確かめは段 4 の `wire` で (`var _ app.WebCredentials = (*approvalkey.WebCredentials)(nil)`)。
- `config`: `[web_approval] enabled` は、ほかの人が書ける `config.toml` (または断られた設定) からは偽になり、`WebApprovalRefused` に理由が入る。段 4 の `yugao web` の起動の断りの文に使える。
- `browser.OpenLoopback` は `http://localhost:<port>/` とクエリだけ (`#` も断る)。
- 残る穴 (段 2 では扱わない): `web-credentials.json` の HMAC には版がないので、古い署名済みの写しを戻すと消した鍵が戻る (sandbox がファイルを書けないことが守り。`webcreds_attack_test.go` の `TestAttackWebCredentialsOldCopyVerifies` に記録)。古いロックを 2 つのプロセスが同時に取り上げる競合も残る (30 秒以上止まったロックのときだけ)。

## 3. 承認の口と読むだけの揃え
- [x] 3.1 `internal/app`: 承認の指紋の全体を承認と同じ計算で出す `ApprovalDigests(preview)` を、`publish.go` の `Approve`・`respond.go` の `ApproveRespond`・`merge.go` の `ApproveMerge`・`review_send.go` の `ApproveReview` の指紋の作り方から切り出す (振る舞いを変えない)
- [x] 3.2 `internal/app`: `ChallengeInput` (JSON の配列、design.md 4.2)、`WebProof` と `NewWebProof(result, input)`、`ApproveVerified(ctx, by, preview, proof)` (design.md 4.3 の 3 つの確かめ、`web_approvals` に記録)。`ApproveVerified` は `user:web` 以外を断る
- [x] 3.3 `internal/readmodel`: `WebScreen` (`screens[]` の要素と `github` の欄。欄の表 `approval_test.go` に区分 `fieldWeb`)。`approval.go` の `ApprovalOf` に `recorded.approved_by`
- [x] 3.4 `internal/tui`: 概要の送り出しの行に「Web で承認」の印
- [x] 3.5 `internal/archtest/publish_test.go`: `ApproveVerified`・`NewWebProof` は webui だけ、`Approve*` は tui のまま
- テスト: design-web.md 8 章の「承認」のうち `app` のもの、`approved_by` の出力 (CLI と MCP で同じ)

段 3 からの申し送り:
- 画面は `any` で渡す: `readmodel.PublishPreview`・`RespondPreview`・`MergePreview`・`ReviewPreview` の値 (ポインタでない)。PR を出す画面は `app.ApproveInputOf(pv)` で TUI の初めの選び (draft・`TaskOff` でなければタスクのリンク・初めに選んだレビュアー) にして承認する。ほかの 3 つは preview の `Selected` などをそのまま使う。
- `Publish.ApprovalDigests(ctx, by, preview)` は `app.ChallengeItem{Change, Kind, Fingerprint}` を返す (`Change` は解決した変更の id、`Kind` は `readmodel.Screen*`、`Fingerprint` は `readmodel.ApprovalFingerprint` と同じ 64 桁)。承認と同じ `plan`→`build` を読むだけのトランザクションで動かす (書かない。id の乱数は使う)。画面の id に結ぶ (1) はこれ。
- `app.NewChallengeInput(repo, items)` の `repo` は `owner/name` (preview の `Repo`)。`ApproveVerified` は store の `RepoMeta` と大文字小文字を区別せずに比べる。items は 1〜20 (`app.MaxWebScreens`)、1 つの変更に 1 つ、変更の id の順に並べ直す。`Challenge()` が WebAuthn の challenge (SHA-256)。
- `Publish.NewWebProof(result, input)` は、challenge の一致を見てから `WebCredentials.RaiseSignCount` を呼び、エラーならそのまま返す (`webauthn.ErrSignCount`・`approvalkey.ErrWebCredentialGone` を webui が断る文に写す)。同じ challenge の 2 回目は `ErrWebProof` (成否によらず 1 回だけ。sign count が 0 のままの鍵でも)。`WithWebCredentials` をつながないと `ErrNoWebCredentials`。段 4 の `wire.OpenWeb` で `Publish.WithWebCredentials(approvalkey.NewWebCredentials(key))` をつなぐ。
- `Publish.ApproveVerified(ctx, user:web, preview, proof)` は画面ごとに呼ぶ。断る: `ErrWebOnly` (user:web でない)、`ErrWebProof`、`ErrNotInChallenge` (challenge にない画面・同じ proof で同じ変更の 2 回目)、`ErrChangedSinceProof` (`errors.Is(err, ErrChanged)` も真。作り直した指紋かリポジトリが違う)、ほかは `Approve*` と同じ (`ErrChanged` など)。**その画面の項目は、断られても使ったことになる** (やり直しは begin からで、本人確認を取り直す)。`web_approvals` の行は承認と同じトランザクションで入る。
- `ApproveVerified` は 6.2 の画面 (署名が合わずに保留になった操作の「承認し直す」・`hidden_items`・切った本文など) を app では断らない。**webui の begin で外し、そのテストを書く**。challenge の 2 分・一度きりも webui のセッションの役目。
- `readmodel.WebScreenOf(in, visible)` は `ApprovalOf` と同じ画面の要素に `github` (`WebGitHub`: merge の head・base・head の oid と条件、返信の `github_oid`・`unshown`、pending review) を足す。開かない画面には `github` がない。
- 概要は `readmodel.Overview.OutboxByWeb` (app が `approved_by == user:web` で立てる。readmodel・tui は `user:web` の文字を書けないため bool)。`recorded.approved_by` は user のどちらかなら store の値、ほかは `?`。`docs/cli.md`・`docs/en/cli.md` の `recorded` の行に `approved_by` を足した。
- store: `Tx.InsertWebApproval`・`ReadTx.WebApproval(approvalID)` (`outbox.WebApproval`、値は base64url)。

## 4. Web サーバー
- [x] 4.1 `internal/webui` (新しい、`testguard`): サーバー (`127.0.0.1`・`::1`、port 0)、守り (design-web.md 5 章)、`/api/screens`・`refresh`・`approve/begin`・`approve/finish`・`results` (design-web.md 3 章)、画面の id に結ぶ 3 つと作り直し・1 変更 1 画面・6.2 の選べない画面 (design.md 4・6 章)、承認と送り出しはサーバーの ctx、`POST` が 15 分ないと止まる。同梱の `index.html`・`app.js`・`app.css` (`go:embed`、`textContent` だけ)
- [x] 4.2 `internal/wire`: `OpenWeb` (TUI と同じ `Publish`・`Respond`・`Merge`・`ReviewSend` の組み立て、`WebCredentials`、`web.lock`)
- [x] 4.3 `cmd/yugao`: `web` のサブコマンド (`enabled`・鍵・承認の鍵の確かめ、`OpenLoopback`、`--print-url`)
- [x] 4.4 `internal/archtest/publish_test.go`: `Prepare*`・`ReadForSend` を webui にも許す。`WithSigner`・`WithResponding` は wire と app のまま
- テスト: design-web.md 8 章の `internal/webui`・「承認」・「無効の設定」、`cmd/yugao` の `web` が `wire.OpenWeb` で組むこと

段 4 からの申し送り:
- 画面の一覧は `app.Publish.WebScreens(ctx, user:web)` (変更ごとに TUI と同じ `Prepare*` を `user:web` で呼び、`readmodel.WebScreenOf` とエージェントに見える範囲で描く。最後の承認の id と「署名が合わずに保留」(`SignatureHeld`) も返す)、begin の作り直しは `WebScreenAgain(ctx, user:web, change, kind)`。どちらも webui だけが呼ぶ。エージェントの番の自分の変更とほかの人の PR は作らず `NotYourTurn` に名前だけ。変更は 50 まで (`app.MaxWebChanges`)。
- `internal/webui`: `Start(ctx, Options{Publish, Credentials, Log})` が `127.0.0.1:0` と同じ port の `::1` で待つ (`::1` の port がふさがっていれば port を選び直す。IPv6 のない機械は v4 だけ)。`URL()` (トークンつき)・`Origin()`・`Done()`・`Close()`。守りは `guard.go`、画面と 6.2 は `screens.go` (`whyNotWeb`。push のときに動くものは `in_repo` かつ `usual` でないものを TUI の印と同じに数える)、承認は `approve.go` (begin は 1 つだけ持ち、新しい begin で前の challenge を捨てる。finish は成否によらず 1 回、2 分。承認中の begin・finish は 409)。承認と送り出しはサーバーの ctx、結果は 16 セッションまで。送り出しのあとの `SyncPR` (TUI がする取り込み) はしない (`tuiOnly`)。
- 段 5 の登録のサーバーは同じ守り (`guard.go` の `handler`・`postRefused`・`takeToken`) を使える形にしてある。登録では「トークンの 2 回目・cookie なし・CSRF/Origin 違い・2 つ目の登録」で取り消す (design.md 3.1 の 4) ので、`postRefused` などで断ったときに合図を出す口を足すこと。今の `yugao web` は断るだけで止まらない。
- `wire.OpenWeb(ctx, dir, opts...)` は `WebServices{Services, Credentials}`。`web.lock` (`store.LockWeb`、`ErrWebRunning`)・`approvalkey.Key.Check` (足した)・`web-credentials.json` を `Load` して 1 つ以上、の順に確かめる。`cmd/yugao/web.go` は `[web_approval] enabled` を見て、断るときは終了コード 2 (`cli.ExitError`)。段 5 で TUI に `WebRegistrar` を渡すとき、`wire.Open` の `Services` に承認の鍵 (`approvalKey`、非公開の欄) があるので、そこから `approvalkey.NewWebCredentials` を作れる。
- 残り: design.md 1 章の「store の版が合わなくなったとき止まる」は入れていない (止まらずに、各要求が store のエラーを返す)。`--print-url` のときはブラウザを開かない。ページ (`assets/app.js`) は本物のブラウザで動かしていない (テストは Go の HTTP で API だけ)。Safari の `http://localhost` での WebAuthn は段 5 の文書で確かめる。

## 5. TUI の鍵の登録と文書
- [x] 5.1 `internal/app`: ポート `WebRegistrar` (登録のサーバーを立て、受け付けた鍵と割り込みの合図を返す)。`internal/webui` に実装 (登録のページ、`navigator.webdriver`、登録の直後の `get`、design.md 3.1 の 4 の取り消し)、`internal/wire` でつなぎ、`cmd/yugao` が TUI に渡す (`Asker` と同じ)
- [x] 5.2 `internal/tui`: 一覧の `W` で鍵の画面 (一覧・`a`・`x`)、`y`/`n` の確かめ、時間切れ (design-web.md 4 章)。保存と消すは `WebCredentials` を通す
- [x] 5.3 文書: `docs/web.md`・`docs/en/web.md` (新しい)、`docs/cli.md`・`docs/mcp.md` と英語版、CLAUDE.md のパッケージの表 (design-web.md 7 章)。archive のときに `openspec/specs/approval-report/spec.md` の Purpose の「承認は TUI の画面が正」を「承認は人の入口 (TUI と Web) の画面が正」に
- テスト: design-web.md 8 章の「登録」

段 5 の記録:
- 登録のサーバーは `internal/webui/register.go` (`StartRegistration`・`Registrar`)。守りは `guard.go` の `gate` を `yugao web` と分け合い、`gate.refused` で断った要求 (Host 違い・トークンの 2 回目や違い・cookie なし・`POST` の CSRF/Origin/Content-Type/Sec-Fetch-Site 違い) を合図にする。`/favicon.ico` は割り込みにしない (ブラウザが自分で取りにくるため)。begin・create・proof は 1 回ずつで、順番の違う要求や 2 回目は割り込み。ページは begin を開いたときに呼び、create と get はボタンから (Safari はユーザーの操作からしか WebAuthn を動かさないため)。ページを読み直すと begin の 2 回目になり取り消される (docs に書いた)。
- `internal/wire` は `webui` を import できない (webui のテストが wire を使うため循環する)。`webui.Registrar` は `cmd/yugao/tui.go` が TUI に渡す。`wire` は `Services.WebCredentials()`・`CrossServices.WebCredentials()` (横断の画面はリポジトリがないので承認の鍵の `inside` なし)・`WebServices.VersionChanged`。
- store の版: `Store.SchemaVersion` を `webui.Options.VersionChanged` で 2 秒ごとに見て、変われば止まる。
- 残り: 登録と承認のページは本物のブラウザ (Safari を含む) で動かしていない。
