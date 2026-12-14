# タスク

設計のレビューと、利用者の確認 (`APPROVED`) のあとに実装する。段ごとに 1 つのブランチ (`fix-167-wa`・`fix-167-wb`) で、`go build ./... && go vet ./...` と、変えたパッケージの `go test -race` が通る単位にする。リポジトリは `gitfixture`、`XDG_*` とホームは `testenv` の一時フォルダにし、利用者の store と設定には触らない。マイグレーションは足さない。段 a の前に ghq-anywhere の段 8 が main に入っていれば、bare の段 (design.md 2.1) の扱いをそれに合わせて見直す。

## a. 横断の `yugao web`

- [x] a.1 `internal/app/webapprove.go`: `ChallengeInput` を v2 に (design.md 7.1): 部分 `part{nonce, scope, items}`・`JSON()` (T)・`Part(scope)`・`check()` (部分ごとに change の順・(scope, change) の重なり・全部で `MaxWebScreens`・`scope` の比べは `workspace` を使わず小文字で)。`WebProof.take(scope, change, kind)`
- [x] a.2 `internal/app/webprover.go` (新): `WebProver`・`NewWebProver(creds WebCredentials, rand io.Reader)`・`NewChallengeInput(parts map[string][]ChallengeItem)`・`NewWebProof(result, input)` (今の `Publish.NewWebProof` を移す。`webProved` もここへ)。`Publish` から `webProved`・`webMu`・`NewWebProof`・`NewChallengeInput` を外す
- [x] a.3 `internal/app/webapprove.go` の `ApproveVerified`: design.md 7.2 の 1〜3 (部分のハッシュが T にある・`repo_meta` と `scope`・指紋)。`Publish.WithScope(scope string)`。`InsertWebApproval` に入れる文を 7.3 の記録の形に
- [x] a.4 `internal/store/webapproval.go`: 変えない (列は TEXT のまま) ことをテストで固定 (`webapproval_test.go` に v2 の記録を入れて読む)
- [x] a.5 `internal/wire/web_cross.go` (新): `OpenCrossWeb(ctx, dir, opts...) (*CrossWeb, error)` (横断の web のロック `crossWebLock` (design-open.md 2.1 の候補すべて)・起動の条件・承認の鍵が登録のすべての外 `keyOutsideRegistry`)、`CrossWeb.Repos(ctx)` (段の一覧。`registryApprovals` を使う)、`CrossWeb.Open(ctx, scope) (*webRepo, error)` (design.md 3 章の 1〜6。`scope` ごとの mutex で冪等。`openExisting`: store を作らない・移さない開き方、`WithCommonDir`)、`webRepo{services, unlock, scope, 使っている数, 閉じ始めの印}`・`webRepo.Release` (design.md 5 章の外す手順)、`CrossWeb.Close`。同時に 20 まで、埋まれば承認中でない段を放す
- [x] a.6 `internal/wire/web.go`: `OpenWeb` の `place.Cross` で `ErrWebOutside` を返すのをやめ、`cmd/yugao` が `OpenCrossWeb` を呼べるよう `ErrWebCross` (sentinel) を返す。`ErrWebRunning` の文 (design.md 4 章)。中の web も `WebProver` をつなぐ。`wire/text.go` に組
- [x] a.7 `internal/webui/server.go`: `Options` に `Repos RepoSource` (段の一覧・開く・版。中の web は 1 つだけを返す実装) と `Prover`。`Publisher` から `NewChallengeInput`・`NewWebProof` を外す。`watchVersion` を開いた段ごとに (design.md 5 章)
- [x] a.8 `internal/webui/screens.go`: `screenSet` を段ごとに (`sections map[scope]*section`)。`bound` に `scope`。`GET /api/screens` に段の一覧と状態 (design.md 2.1)、`POST /api/repos/open`
- [x] a.9 `internal/webui/approve.go`: `postBegin` で `repoOf` の「1 リポジトリだけ」をやめ、`scope` ごとに部分を作る。`postFinish`・`approve` で項目ごとにその段の `Publisher` を引く。外した段の項目は「閉じました」。`send` を承認したリポジトリごとに
- [x] a.10 `internal/webui/guard.go`: `GET /c/<1 段>/<1 段>` で `index.html` を返す (cookie が要る)
- [x] a.11 `internal/webui/assets/app.js`・`index.html`・`app.css`: 段 (開く・閉じる・状態の文)、`/c/…` で来たときの段と画面、`<dialog>` と結果に `scope` (design.md 6 章)。`textContent` だけ
- [x] a.12 `cmd/yugao/web.go`: リポジトリの外で `wire.OpenCrossWeb` → `webui.Start`。起動の文 (design.md 2 章)。cmd/yugao は i18n の組に移していない (main は archtest の組の検査で import できない) ので、今の `yugao web` の文と同じく日本語のまま
- [x] a.12s `internal/readmodel/approval_list.go`: `ParseWebPath(escaped string) (scope, change string, err error)` (design-open.md 1 章の段の切り方。クライアント・`gate`・`browser` が使う)
- [x] a.13 `internal/archtest`: `WebProver.NewWebProof` は webui だけ、`OpenCrossWeb` は `cmd/yugao` だけ、`webui` は `workspace`・`store` を import しない
- [x] a.14 テスト: design-open.md 7 章の段 a の行 (`wire/web_cross_test.go`・`web_cross_attack_test.go`、`app/webprover_test.go`、`webui/cross_test.go`)
- [x] a.15 文書: ADR `docs/design/adr/0114-web-anywhere.md` (0112 の 1 リポジトリ・0111 の段を開いたときの git)。`docs/web.md` (日本語と `docs/en/`) に横断の web と段の状態。CLAUDE.md の `internal/webui`・`internal/app` (`WebProver`)・`internal/wire` (`web_cross.go`) の行

## b. 直リンク

- [x] b.1 `internal/webui/guard.go`: `gate` のトークンを表に (`tokens map[[32]byte]tokenEntry{path, until}`、16 まで)・`IssueToken(path string) (string, error)`・`takeToken` を design-open.md 3 章に (引いたら消す・`EscapedPath()` で `path` の一致・表の `path` へ 200 の meta refresh)。起動のトークンも meta refresh に。`touch` をトークンの使用に移し、作るときは止まるまでの残りを 90 秒以上にするだけ
- [x] b.2 `internal/webui/socket.go` (新、`//go:build unix`): `ServeSocket(ctx, path string, s *Server)`・`peerUID(conn)` (`peer_linux.go`・`peer_darwin.go`)・1 行の要求の読み (1 KiB・2 秒)・`url` と `open` (web のプロセスが `browser.OpenLoopback`)・1 分 10 回・`error` の決まった文
- [x] b.3 `internal/webui/sockdir.go` (新): `SocketDirs(e env.Env) []string` (design-open.md 2.1 の候補・確かめ・長さ・登録の外)・候補すべてのロックとソケット・`removeStale(path)` (つないで `ECONNREFUSED` のときだけ)。`internal/xdg` に `RuntimeDir(e)`
- [x] b.4 `internal/webui/dial.go` (新): `RequestURL(ctx, e, path) (string, error)`・`RequestOpen(ctx, e, path) error` (候補を順に・フォルダとソケットの確かめ・相手の uid・2.3 のやりとり)。`cmd/yugao` と `mcpserver` が使う (mcpserver には `wire` のポートで渡す)
- [x] b.5 `internal/browser/browser.go`: `loopbackURL` に `/c/<1 段>/<1 段>` と `t` だけのクエリ
- [x] b.6 `cmd/yugao/web_open.go` (新): `web open [--print-url] [<scope>:<change> | <web_path>]`・引数の直し (`readmodel.WebPath`)・起こす前の軽い確かめ・起こす (`spawnWeb`、design-open.md 4 章、`env.Command`、fd 3 の起動の成否)・`web.log` (`privfile` の開き方、1 MiB、`archtest/open_test.go`)・終了コードと `<コード>: <文>`。`web --serve` (隠したフラグ。`Locate` によらず横断、起動のトークンを作らない)。Windows (`web_open_windows.go`) は断る
- [x] b.7 `cmd/yugao/web.go`: 横断の web の起動でソケットを待つ。決めること 2 の案 A (動いていれば開く)
- [x] b.8 `internal/mcpserver/tools.go`: `open_approval_page` (17 個目、design-open.md 5 章。ソケットの `open` だけを使う)。`server.go` の instructions の数。`cmd/yugao/parity_test.go` に `web open` と `open_approval_page` の行
- [x] b.9 テスト: design-open.md 7 章の段 b の行 (`webui/socket_test.go`・`token_test.go`、`cmd/yugao/web_open_test.go`、`mcpserver/open_approval_page_test.go`)
- [x] b.10 文書: `docs/web.md` に `web open`・`--print-url`・ダッシュボードの約束、`docs/mcp.md`・`docs/README.md` に道具 17 個 (英語版も)。CLAUDE.md の `internal/webui`・`internal/browser`・`internal/mcpserver` の行

### 段 b の実装で設計と変えたところ

- ソケットのフォルダの候補は `xdg.WebRunDirs(e)` に置いた (`webui` のテストが `wire` を import するため、`wire` から `webui` を引けない)。`webui.SocketDirs` はそれを返すだけ。`ServeSocket` は候補すべてで待つ `ServeSockets(ctx, dirs, s)` にした。`xdg.RuntimeDir` は作らず、`WebRunDirs` が `$XDG_RUNTIME_DIR` を読む。
- 決まったコードを足した: ソケットの `bad_request`・`not_running`・`unsafe_socket`・`unsupported`・`no_socket`・`bad_answer`・`cannot_open`・`socket_too_long`、`web open` の `disabled`・`running`・`no_passkey`・`key_in_repository`・`refused`・`cannot_start`。
- 起こした web は、親が環境 `YUGAO_WEB_READY_FD=3` を付けたときだけ fd 3 に起動の成否を書く (手で `web --serve` を動かしたときに fd 3 を使わない)。
- `web.log` は `os.OpenFile` (`O_NOFOLLOW|O_NONBLOCK`、0600、開いたあと持ち主と権限を確かめる) で開くので、`archtest/open_test.go` の表には足していない。
- MCP の `open_approval_page` は、`wire` のポートでなく `mcpserver.Server.OpenPage` (関数) を `cmd/yugao` が `webui.RequestOpen` で入れる。
- `testguard` が `XDG_RUNTIME_DIR` を外す (テストで本物のランタイムのフォルダを使わない)。
