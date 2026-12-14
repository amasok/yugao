# タスク

設計のレビューと、利用者の確認 (`APPROVED`) のあとに実装する。段ごとに 1 つのブランチ (`fix-170-a`・`fix-170-b`) で、`go build ./... && go vet ./...` と、変えたパッケージの `go test -race` が通る単位にする。リポジトリは一時ディレクトリの `gitfixture`、`XDG_CONFIG_HOME`・state・ホームは `testenv` にし、利用者の store と設定には触らない。マイグレーションは足さない。2 つの段は同じリリースに入れる。信用できない入力 (`repo` の引数・`config.toml`) を扱うので、どちらの段のレビューにもセキュリティの観点を入れる。

## a. 設定・開き方・読む道具・ADR (`fix-170-a`)

- [ ] a.1 `internal/settings/settings.go`: `Config.MCP MCPConfig` (`toml:"mcp"`)・`MCPConfig{ Repos []string }`・`Config.MCPReposRefused string`・`Config.ReadFrom string` (どちらも `toml:"-"`)。`MaxMCPRepos = 100`
- [ ] a.2 `internal/config/config.go`: `LoadFile` で `ReadFrom` (読んだ実体のパス) を入れ、`len(Repos) > MaxMCPRepos`・`writableByOthers(fi)` のとき `Repos` を空にして `MCPReposRefused` (design.md 1 章)。文は `config/text.go` の組。テストは `config/mcprepos_test.go`・`mcprepos_attack_test.go`
- [ ] a.3 `internal/wire/mcp_repos.go` (新): `type MCPRepos struct` (`env`・`registry` (`CachedBook`)・`home *Services`・`homeScope`・開いた `map[string]*Services` とロック・前に出した標準エラーの行)。`NewMCPRepos(ctx, home *Services, opts ...Option) *MCPRepos`・`Enabled() bool` (起動のときの `repos`)・`Allowed(ctx) (allowed, error)` (`config.Load` の印での読み直し・形の確かめ・`Entries.Scopes()`・design.md 6 章の守り (`safefile.Under`)。結果は `scope → workspace.Entry` と `missing`・`bare`)・`Lookup(ctx, repo string) (*Services, error)` (design.md 2 章の順)・`List(ctx) (readmodel.MCPRepos, error)`・`FolderStatus(ctx, opts statusOpts) (*app.Status, error)` (`allowedRegistry` で絞った `registryAdapter`・`countedReviews`・`registryPlanned`)・`Close()`。エラーの sentinel と組は `wire/text.go` (design-mcp.md 3 章)
- [ ] a.4 `internal/wire/wire.go`: `WithExistingOrNew()` (design.md 3 章の store の開き方。`Open` の `switch` に足す)。`OpenMCP` は今のまま。`internal/wire/status.go`・`cross.go`: `CrossRepo.Scope` を入れる (`Scopes().ByKey` にあるときだけ)。`readmodel/cross.go` の `CrossRepo` に `Scope string \`json:"scope,omitempty"\``、`readmodel/status_test.go` のキーの表
- [ ] a.5 `internal/readmodel/mcp_repos.go` (新): `MCPReposSchemaVersion = 1`・`MCPRepos{SchemaVersion int; Repos []MCPRepo}`・`MCPRepo{Scope string; Missing, Bare bool}` (termsafe を通す)
- [ ] a.6 `internal/mcpserver/server.go`: `type Face struct { Agent app.Agent; Status *app.Status; Approval *app.ApprovalShow; ApprovalList *app.ApprovalList }` と、ポート `type RepoBook interface { Enabled() bool; Lookup(ctx, repo string) (Face, error); List(ctx) (readmodel.MCPRepos, error); FolderStatus(ctx, in StatusInput) (*app.Status, error) }` (wire の `MCPRepos` を合わせる薄い adapter は `cmd/yugao/mcp.go` に置く)。`Server.Repos RepoBook` (nil は今と同じ)・`Server.face(ctx, repo string) (Face, error)` (省いたらホーム、ホームが無ければ `ErrRepoRequired`)。`addTool` で `Repos` が無効なら入力の schema から `repo` を消す。instructions の 1 段 (design-mcp.md 1 章)
- [ ] a.7 `internal/mcpserver/tools.go`: `RepoArg` を `ChangeInput`・`ApprovalInput`・`StatusInput`・`ListApprovalsInput`・`get_diff` の入力・`list_threads` の入力に埋め込み、`getReview`・`listThreads`・`getDiff`・`getStatus`・`getApproval`・`listApprovals` を `s.face(ctx, in.Repo)` から呼ぶ。`get_status` はホームが無く `repo` も無いとき `Repos.FolderStatus`。`list_repos` (読む、書き込みに数えない) を足し、`ToolNames` は `Repos` が有効なときだけ 17 個 (`ToolNamesFor(enabled bool)`)。`diffpage.go` の `diffKey` に `scope` を入れる
- [ ] a.8 `cmd/yugao/mcp.go`: `wire.Locate` で外か中かを決め、外で `repos` が空なら今の文で断る。中は `wire.OpenMCP` (今のまま)。`wire.NewMCPRepos` を作り、標準エラーへの行 (design.md 8 章) を `cmd.ErrOrStderr()` に渡す。`Server.Repos` に入れて `defer Close`
- [ ] a.9 `internal/archtest`: `agentface_test.go` で `mcpserver.Face` の欄の型を固定。`rules_test.go` は import の向きが変わらないことだけを確かめる (`mcpserver` は `wire` を import しない)
- [ ] a.10 ADR: `docs/design/adr/0115-mcp-allowed-repos.md` の状態を「採用」にし、0111 の 2・0113 の 3 に「0115 で変えた」の行を足す
- [ ] a.11 テスト: design-mcp.md 4 章のうち段 a の道具に当たるもの (今と同じ・扱える (読む道具で)・断る・外で起動・設定の守り・読み直す・store の版・付け替え・上限の `get_diff`・GitHub の読みの `get_status`・見せない・parity)

## b. 書く道具・待つ道具・prompt・文書 (`fix-170-b`)

- [ ] b.1 `internal/mcpserver/tools.go`: `RepoArg` を `StartReviewInput`・`add_comment`・`reply`・`mark_addressed`・`request_review`・`update_description`・`draft_reply`・`propose_reviewers`・`sync_reviews`・`wait_for_review` の入力に埋め込み、各ハンドラを `s.face(ctx, in.Repo)` から呼ぶ。書き込みの回数 (`s.writes`)・同時の数 (`s.busy`) は今の 1 つのまま
- [ ] b.2 `internal/mcpserver/prompt.go`: `ask_review` に引数 `repo` (`Repos` が有効なときだけ)、`s.face` の `Agent.Query.AskPoint` を使う
- [ ] b.3 テスト: design-mcp.md 4 章の残り (扱える (書く道具)・上限の書き込みと `wait_for_review`・GitHub の読みの `sync_reviews`・書き手)
- [ ] b.4 文書: `docs/mcp.md` (道具 17 個、`repo` と `list_repos`、`[mcp] repos` の書き方と守り、空から足したら起動し直す、外で起動したとき、36 行目の理由の段落を「許したものだけ」に)、`docs/cli.md` (`status --json` の `repos[].scope`)、`docs/README.md` の道具の数、英語版 (`docs/en/`)。CLAUDE.md の `internal/mcpserver`・`internal/wire` の行
- [ ] b.5 web-anywhere・pr-edit のどちらかが先に main に入っていれば、design.md 9 章のとおり道具の数・`open_approval_page` の `repo`・spec の文を合わせる
- [ ] b.6 archive (`OPENSPEC_TELEMETRY=0 openspec archive mcp-repos -y`)、コードと文書の `openspec/changes/mcp-repos` を archive のパスに直す、`npm run -s spec:validate`
