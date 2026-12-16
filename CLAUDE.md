# yugao (Claude 向けメモ)

GitHub の PR レビューを、エージェント (Claude Code など) とユーザーがまず「ローカルで」行い、ユーザーが承認したものだけを GitHub に反映する Go 製ツール。TUI (Bubble Tea v2)・CLI (cobra)・MCP サーバー (stdio) の 3 つの入り口を持つ。兄弟のリポジトリ asagao (Asana をローカルにキャッシュするツール) の開発スタイルにならう。

機能の設計は `openspec/` と `docs/design/` にある。今の振る舞いの基準は `openspec/specs/`、済んだ変更の設計は `openspec/changes/archive/` にある。

## パッケージ

| パッケージ | 役割 |
|---|---|
| `cmd/yugao` | エントリポイント。cobra のルートと `version`、CLI (`internal/cli`) を `internal/wire` でつなぐ |
| `internal/domain/actor`・`review`・`anchor` | 書き手と `Can` の表 (ADR 0101)、変更・スレッド・コメント・ラウンドの決まりと上限、差分の位置の検証と、新しい head への写し (`anchor.Map`・`Follow`、ADR 0105)、修正コミットの trailer の読み方。ファイル・プロセス・乱数に触れない |
| `internal/domain/outbox` | GitHub に送る操作 (`push_branch`・`create_pr`・PR の題と本文の書き換え `update_pr` (承認の種類 `edit_pr`、`edit.go`) など) の状態の移り方・承認の指紋 (`Fingerprint.Digest`)・送り直してよいか・PR の本文の印 (design.md 7 章、ADR 0100)。署名と取り消しを確かめた操作 `Verified` (作れるのは `Verify` だけ。`app.Remote` の GitHub に読み書きするメソッドはこれを受ける。`Verify` を本番で呼んでよいのは `internal/app/approval_core.go` だけ (`archtest/verified_test.go`)、#141) |
| `internal/app` | ユースケース (`Review`・PR を出す `Publish`) と読み取り (`Query`)。store・git・時計はここで定義したポート (ADR 0005)。承認の核 (`approval_core.go`: 承認の操作を署名して入れる `queue` と、送る前に `Verified` にする `verify`)。送る側 (`sender.go` の `sender`: drain・sendOne・begin・finish。(承認の種類, 操作の種類) ごとの処理は表 `opHandlers` の 1 か所に置き、表にない種類は送らずに断る。#142)。同期の反映は、純粋な `planSync` (`sync_plan.go`: 今の行 + 読んだもの → 書く操作) と、それを Tx に書く `writeOps` (`sync.go`) に分ける。PR とのつなぎは `sync_link.go`、休みは `sync_pause.go` (#145)。エージェントの面 (`agent.go`: `AgentReview`・`AgentQuery`・`AgentSync` と、まとめた `Agent`)。cli・mcpserver が持てるのはこの面 (と `Status`・`ApprovalShow`・`ApprovalList`) だけで、wire は `Services.Agent()` で渡す (`archtest/agentface_test.go` が型で確かめ、面のメソッドを固定する。#143)。Web の承認の challenge v2 (`webapprove.go`: リポジトリごとの部分と全体、`ApproveVerified` は自分の部分と `repo_meta` を確かめる) と、サーバーに 1 つの `WebProver` (`webprover.go`: challenge を作り、sign count を確認ごとに 1 回上げる。ADR 0114) |
| `internal/readmodel` | CLI の `--json` (と、のちの MCP・TUI) が出す型。文字列はすべて termsafe を通す (コードとパスは `termsafe.Visible`)。外から来た端末に出す文と、それが混ざる文 (理由・注記・警告) は `termsafe.Text` で持つ (#155、`docs/design/termsafe-text.md`)。言語を選んで見せるエラーの出口は `MessageText(l, err)` |
| `internal/cli` | エージェント向けの CLI (`review`・`thread`・`diff`・`wait`・`openspec`・登録の `repos`・会話と頼みごとの `agent`・下書きと提案の `draft list`)。書き手は常に `agent:cli`。読むだけの `status` (`StatusCommand`、書き手なし、`wire.OpenStatus` で store を読むだけで開く。`--reviews` のときだけ `wire.WithStatusReviews()` で、登録した `owner/name` のレビューを頼まれた PR を GitHub から読む。60 秒の間隔は `approvalkey.OthersGate`。`openspec/changes/archive/2026-12-08-status-reviews/`。`--planned` のときだけ `wire.WithStatusPlanned()` で PR 予定の worktree を読む)と `approval show` (承認の確認の画面の中身と記録。書き手なし、`wire.OpenApproval` で store と git を読むだけ。GitHub・承認の鍵に触れない) と `approval list` (承認待ちの一覧。書き手なし、`wire.OpenApprovalList` で store を読むだけで開く。リポジトリの外は全体の登録のすべて、中はそのリポジトリだけ。登録したリポジトリで git を動かさず、GitHub・承認の鍵に触れない。手元のパスを出さない。`openspec/changes/archive/2026-12-14-approval-list/`) |
| `internal/tui` | ユーザーの TUI (`yugao` / `yugao tui`、Bubble Tea v2)。一覧・概要・差分・スレッド・入力欄。書き手は常に `user:tui` で、書くのはユースケースを通してだけ。`data_version` を 1 秒ごとに見て、他のプロセスの書き込みを出す。`$EDITOR` は `cmd/yugao` が `tea.ExecProcess` で動かす (入り口は `os/exec` を使わない)。初めの画面はダッシュボード (`dash*.go`。リポジトリの外は登録したすべて、中はそのリポジトリだけ) で、`R` でリポジトリの管理 (`cross_repos.go`) を開く。どちらも横断の画面 `CrossModel` (`cross*.go`、`app.Cross`。描画は `cross_render.go`・キーは `cross_keys.go`・リポジトリの管理の絞り込みは `cross_filter.go`) のページで、行からリポジトリの画面に入る・`esc` で戻る (まとめの画面と 1 つのリポジトリの画面は tui-redesign 段階 12 で消した)。キーの一覧 (`?`) は、どこでも効くキー・vim の動き・画面ごとのキーと印の順に出す。`ports.go` は画面ごとの interface (`*app.X` を入れるときは nil を確かめる)。画面は `view.go` の interface (`view`) を満たす値で、積み上げ (`Model.stack`) に積む。上の画面は型で比べる (`onTop[*diffView](m)`・`viewOf`。#153、`docs/design/tui-views.md`)。変更のレビューの画面はタブを持つ 1 つの画面 `tabsView` (`tabs.go`。概要は `Model.oview`、差分は `Model.dview` を包む) で、`onTop`・`viewOf` はタブの中の画面も見る。Markdown の整形 / 原文 (`m`) はプロセスで 1 つ (`Model.raw`。確認の画面は自分の選び)。描画とキーのテストは偽 (`fake_test.go`。本物とのずれは `fake_wire_test.go` が確かめる) で、wire を通すのは store と git の結び付きを見る代表だけ |
| `internal/webui` | `yugao web` (ブラウザの承認、`openspec/changes/archive/2026-12-07-web-approval/`) と、TUI の `W` の鍵の登録のサーバー (`register.go`、`app.WebRegistrar` の実装)。`127.0.0.1`・`::1` だけで待ち、守り (`guard.go` の `gate`: `Host`・1 回きりのトークンから cookie・`POST` の CSRF・`Origin`・`Content-Type`) は両方で同じ。登録は守りに断られた要求・2 つ目の登録で取り消す (`Interrupted`)。書き手は `user:web` で、承認は `ApproveVerified` からだけ (承認の種類は outbox の操作と、エージェントの取り込みの案を結ぶ `link_pr` (`web_approvals.kind`、結んだ後に `Publish.SyncLinked` で取り込む。#169))。ページは `go:embed` で `textContent` だけで描く。確認の画面の選び (`POST /api/screens/pick`、`picks.go`) はサーバーのメモリだけで store に書かず、画面ごとの `rev` に結ぶ (`begin` と `finish` で比べ、変えると challenge を捨てる。ADR 0116、#168)。store の版が変わると止まる。リポジトリの外では横断の web (`repos.go` の `RepoSource`・`Repo` のポート、段ごとの画面と版、`POST /api/repos/open`、`/c/<scope>/<change>` は `readmodel.ParseWebPath`。`openspec/changes/archive/2026-12-15-web-anywhere/`、ADR 0114)。承認は段ごとに部分を作り、1 回の本人確認でまとめる。`yugao web open` のための 1 回・60 秒・1 パスのトークンの表 (`guard.go`、使うと 200 の meta refresh で移る) と、UNIX ソケット (`socket.go`・`sockdir.go`・`sockproto.go`・`dial.go`: `web.sock` 0600・0700 のフォルダ・相手の uid・1 行の JSON・1 分 10 回。候補のフォルダは `xdg.WebRunDirs`。ブラウザを開くのは web のプロセス)。`workspace`・`store` を import しない (`archtest/webcross_test.go`) |
| `internal/webauthn` | WebAuthn の確かめ (`VerifyAssertion`・`VerifyRegistration`、ES256・RS256、標準ライブラリだけ・CBOR を読まない)。challenge の新しさと sign count の保存は呼ぶ側 |
| `internal/mcpserver` | `yugao mcp` (stdio の MCP サーバー、go-sdk)。道具 25 個 (`[mcp] repos` があれば `list_repos` を足して 26 個。そのときだけ全部の道具とプロンプトに引数 `repo` が付き、`Server.face` が `RepoBook` (cmd/yugao が `wire.MCPRepos` を合わせる) から許したリポジトリの面 `Face` を引く。書き込みの回数と同時の数はサーバーで 1 つ。リポジトリの外では `repo` が要る (`get_status` は許したもの全部)。`repos` が空のときの道具の入力は `testdata/repos_off.golden.json` と同じ。ADR 0115) (`open_approval_page` は動いている横断の web にソケットで画面を開かせるだけで、URL を受け取らない。1 分に 1 回。`get_status` は `repo` を省けばサーバーのリポジトリだけを読む。`reviews: true` のときだけ、登録した `owner/name` のレビューを頼まれた PR を GitHub から読む (`app.Sync.AgentOthers`。60 秒の間隔と、エージェントの GitHub の読み 1 時間 30 回)。`planned: true` のときだけ PR 予定の worktree を読む (GitHub に問い合わせない)。会話の `list_messages` (設定のコマンドの答え `agent:ask` を出さない)・`post_message`、下書きと提案の `list_drafts` (渡したスレッドだけ、ほかは数) は `yugao agent messages|say`・`yugao draft list` と同じ形 (受け入れる・捨てるはユーザーだけ。tui-redesign 段階 9)。頼みごとの `wait_for_request` (書き込みに数えない)・`take_request` (条件付きの更新で 1 つの agent だけ)・`finish_request` (受け取った書き手だけ、取り消しのあとは断る) は `yugao agent wait|take|finish` と同じ形で、`draft_reply`・`propose_review` の `request` で下書きを頼みごとに結ぶ (頼む・取り消すはユーザーだけ。tui-redesign 段階 10、`app/requests.go`)。道具を受けるたびに state のフォルダの `agent-seen.json` に時刻を書く (1 分に 1 回、`Server.Seen`)。`get_approval` は `approval show --json` と同じものを読むだけで、書き込みの回数に数えない。`list_approvals` は引数が `schema_version` (1 か 2) と `repo` だけで、サーバーのリポジトリ (か `repo` のリポジトリ) の承認待ちを、リポジトリの中の `approval list --json` と同じ形で読むだけ (書き込みの回数に数えない)。`get_approval`・`list_approvals` は既定で版 2 (PR の題と本文の書き換え `edit_pr` を含む) で、版 1 では出さずに数える。`update_description` は PR を出したあとは書き換えの案を置くだけで、送らない (承認は TUI の `E` と Web)。`propose_reviewers` はレビュアーの案を置くだけで送らない。`propose_review` はほかの人の PR のレビューの種類と送り方の案を置くだけで送らない (確認の画面の初めの値になるだけ。`APPROVE` はならない、#168)。`start_review` の `pr` が自分の PR なら、取り込みの案を置くだけで結ばない (結ぶのは TUI の `B` と Web の `link_pr` の承認、#169))、書き手は `agent:mcp:<クライアントの名前>`。結果は readmodel の型を termsafe の JSON で 512 KiB まで、`get_diff` は 256 KiB ずつ `cursor` で。書き込みは 1 時間に 600 回まで。`--tool-prefix` (#189) を付けると、一番外の middleware `publicNames` (`toolnames.go`) が `tools/list`・`prompts/list` の名前に接頭辞を付け、`tools/call`・`prompts/get` の名前から外す (付けない名前は `unknown tool`)。中 (表・回数・同時の数・上限・書き手) は中の名前のまま。説明・instructions・エラー・結果の案内の欄 (`guides.go` の `guideFields`) の道具名は `ToolPrefix.Text` で替える |
| `internal/ghsync` | `app.Publish` のポート `Remote` の実装。viewer・リポジトリの問い合わせ、push (`gitrepo`)、PR の作成と照合 (`github`)、GitHub の時計。adapter で `github` と `gitrepo` を import してよいのはここだけ |
| `internal/workspace` | 横断の画面の登録 (`$XDG_CONFIG_HOME/yugao/folders.toml` の読み書きとロック。フォルダごとの PR 予定の場所 `worktrees` を含む) と、フォルダの直下のリポジトリの探し方 (`Lstat` と `.git/config` の読みだけ。git を動かさない)、登録したリポジトリの worktree の探し方 (`Folder.Worktrees`、`worktrees.go`。`Lstat` と `.git`・`commondir`・`gitdir`・`HEAD` の小さな読みだけで、worktree はブランチを読む先としてだけ使う。#65、`openspec/changes/archive/2026-12-09-cross-planned/`)。全体の登録 `repos.toml` (`registry.go`。worktree の置き場所 `worktrees` は 8 か所までの並び (`Places`)。無い間は `folders.toml` を読むだけで使い、初めて書くときにロックの中で移す)、形の見つけ方 (`forms.go` の `FindRepo`、ふつうと bare の形 1・2・3)、ghq の root の下の場所の引き方 (`Locate`) は `openspec/changes/archive/2026-12-14-ghq-anywhere/`。import してよいのは `internal/wire` だけ (ADR 0111)。登録の読み書きは `book.go` の `Book`・`CachedBook` (Lstat の印で使い回す。#146)。外に出すリポジトリの鍵 `scope` (登録の `github` の `owner/name` だけから作り、重なりは使わない) の決まりは `scope.go` の `Entries.Scopes`・`ScopeKey` の 1 か所 (`openspec/changes/archive/2026-12-14-approval-list/`) |
| `internal/ghq` | `ghq root --all` を一時のフォルダで、環境を外して 5 秒・64 KiB・16 行まで動かす (`Roots`)。`ghq get --no-recursive [--bare] <yugao が組んだ URL>` を一時のフォルダで動かすコマンドとして作る (`Get`、`gitrepo.GhqGet` の環境。利用者の端末で `yugao repos get` が動かす)。ghq がないときは `GHQ_ROOT` → `git config --global ghq.root` → `~/ghq`。import してよいのは `internal/wire` だけ |
| `internal/approvalkey` | 承認に署名する鍵 (`$XDG_CONFIG_HOME/yugao/approval.key`、0600、リポジトリの外)。sbx の sandbox は `.git` を書けるので、DB に書き足された承認を送らないため (ADR 0100 の 7、design.md 7.5)。Web の承認の鍵の一覧 `web-credentials.json` (承認の鍵の HMAC つき、`app.WebCredentials`)。state のフォルダの、エージェントの GitHub の読みの回数 `agent-sync.json` (`AgentSyncs`) と、`status --reviews`・`get_status` の 60 秒の間隔と GitHub の上限の時刻 `others-read.json` (`OthersGate`。時刻だけで、PR・題・login は書かない) |
| `internal/filelock` | yugao のフォルダのファイルの、プロセスのあいだのロック (flock、Windows は LockFileEx)。ファイルの古さで奪わない (#39・#83)。`workspace` と `approvalkey` が使う |
| `internal/wire` | gitrepo・store・ghsync・approvalkey・時計からユースケースを組み立てる。リポジトリの外の `yugao web` (`web_cross.go` の `OpenCrossWeb`: 横断の web のロック、承認の鍵が登録の外か、段を開くときは store を作らない・移さない・`web.lock` を取る・`repo_meta` を比べる、20 まで。呼んでよいのは `cmd/yugao` だけ)。MCP が扱う許したリポジトリ (`mcp_repos.go` の `MCPRepos`: 呼び出しのたびに `config.toml` と登録を読み直して守り (設定の道筋が登録の中にないか) を確かめ、`scope` と worktree ごとに開いて使い回す (bare の形の登録は、道具の `head`・`change`・`thread` が名指す枝の worktree を、登録の置き場所から探して開く。1 つの `scope` で 4 つまで。`openspec/changes/archive/2026-12-15-mcp-repos-bare/`)。書く道具は store を作り、読む道具は作らず、`ReadOnly` は git なし。開けないわけは `WithMCPLog` のログにだけ出す。ADR 0115) |
| `internal/store` | ローカルの SQLite。置き場所はリポジトリごとの `<git の共通ディレクトリ>/yugao/yugao.db` で、開く前に種類・持ち主・権限を確かめる (`location.go`、ADR 0106)。マイグレーションの仕組み (`schema.go` の `migrations`、末尾に足すだけ)。読んだ TEXT はすべて termsafe を通る (`termsafe_driver.go`)。移行の前に `backups/` へ写しを作る。送り出しのロック (`send.lock`) |
| `internal/github` | GitHub の GraphQL クライアントの土台。トークンは api.github.com だけに送り、リダイレクトに従わない。`gh auth token` を借りる (`gh.go`)。入り口は import しない |
| `internal/gitrepo` | git のコマンドを動かす (共通ディレクトリを `--git-dir` で、`GIT_DIR` などの環境変数を外して、30 秒と出力の上限つき)。git の環境は `Environ` (`environ.go`、`Read`・`Net`・`Ghq`・`GhqGet` の `Policy`) の 1 か所で決め、git を作るのは `gitCmd` だけ (`ghq` も `Environ(e, Ghq)` を使う。`archtest/env_test.go`)。読むための git は `GIT_NO_LAZY_FETCH=1` と `GIT_ALLOW_PROTOCOL=none` で動かし、部分クローンの欠けたオブジェクトを取りにいかない (#49。要るときは `ErrNotFetched`)。差分の解析・ブランチと oid・merge-base・コミットの trailer (`Log`)。早送りとほかの人の PR の取り込み (`FetchPR`、`pullfetch.go`) は、リポジトリの外の一時の bare リポジトリでフックと中の設定を使わずに fetch し、pack だけを手元に移す (ADR 0110)。入り口は `os/exec` で git を直接動かさない (`archtest`)。作業ツリーが自分のものかの確かめは `OwnTree` (`owntree.go`。#146)。差分・プレビュー・承認の送る範囲は、読んだオブジェクトのハッシュを Go で計算し直して oid と比べる (`objcheck.go`、上限つき、ADR 0100) |
| `internal/browser` | URL (https だけ) をブラウザで開く。`OpenLoopback` は `http://localhost:<port>/` と `/c/<scope>/<change>` (`readmodel.ParseWebPath`) だけ、クエリは `t` 1 つだけ (`yugao web` と鍵の登録) |
| `internal/agentask` | `[agent]` のエージェントに質問を渡して答えを受ける (#35、`openspec/changes/archive/2026-12-06-ask-agent/`)。設定のコマンドをシェルなしで、空の一時フォルダ・新しいセッション・トークンを外した環境で動かし、まとめた文章は標準入力にだけ渡す。答えは 64 KiB まで、termsafe を通す (unix だけ)。`exchange_dir` のときは共有フォルダに `ask-<id>.question.md` を書き、`ask-<id>.answer.md` を待つ (`folder.go`、`privfile` を通す)。入り口からは使わない (TUI の `A` は tui-redesign 段階 9 から agent のタブの会話。`wire.Asker` と `[agent]` の設定は残してある) |
| `internal/privfile` | 共有フォルダ (`[agent] exchange_dir`) の検査 (`OpenDirAs`: `/`・ホーム・yugao のフォルダ・`.` で始まるフォルダ・`~/Library`・`.git` のあるフォルダ・ほかの人が書けるフォルダを断る) と、その中だけの読み書き (`os.Root`、0600、付け替え、シンボリックリンクと FIFO を読まない)。asagao から写した |
| `internal/config` / `internal/settings` | 設定ファイル (`$XDG_CONFIG_HOME/yugao/config.toml`) の読み込みと、設定の型 |
| `internal/mdrender` | Markdown を glamour で描く (描く前後の termsafe と SGR 以外のエスケープの除去、リンクは `文字 ⟨URL⟩`、上限、同時に 1 つ) と、ファイルのプレビューのブロック (`Blocks`)。入り口の共通の層 |
| `internal/termsafe` | 端末の制御文字・向きを変える文字・タグ文字を取り除く。`Clip` は取り除いたうえで 1 行に畳んで n 文字までに切る (エラーの短い文)。通した文の型 `Text` (作れるのは `text.go` の `TextOf`・`VisibleText`・`PathText`・`TextsOf`・`ErrorText`・`Clip`・`CutBytes` だけ。エラーの文は `ErrorText(err)` で通す。`archtest/termsafe_text_test.go` が確かめる、#155) |
| `internal/textfit` | 安全にした後の文を 1 行にする (`OneLine`: 改行とタブを空白に) と、n 文字までに切る (`Clip`)。termsafe は通さない。標準ライブラリだけ (共通の層) |
| `internal/safefile` | ほかの人が書き換えうる小さなファイルの読み方を 1 つにしたもの (#131): `Lstat` → `O_NOFOLLOW\|O_NONBLOCK` で開く → 同じ通常のファイルかを確かめ、上限まで読む (`Read`・`ReadSeen`・`ReadIn`)。持ち主・書き込みの権限・NUL・入れ替えのやり直し・断るときのエラーは、呼ぶ側が `Policy` で選ぶ。持ち主 (`OwnedBy`・`OwnedByMe`)、名前で中にあるか (`Within`)、ファイルとして中にあるか (`Under`) も置く。`os.Open`・`os.ReadFile` を使ってよいファイルは `archtest/open_test.go` の表だけ。標準ライブラリだけ (共通の層) |
| `internal/repopath` | 確かめたリポジトリのパスの型 (#154 段 c): 共通ディレクトリ `Common` と作業ツリーの root `Top`。素の string ではないので、確かめていないパスを store・`gitrepo.OwnTree` に渡せず、2 つを取り違えられない。`Common` を作れるのは、リンクをすべて解く `ResolveCommon` (本番では `gitrepo` だけ) と、Lstat で確かめたままを持つ `FoundCommon` (本番では `workspace` だけ) で、`archtest/repopath_test.go` が確かめる。解いた `Common` は store が開く前に解き直さない。標準ライブラリだけ (共通の層) |
| `internal/i18n` | 表示の言語 (日本語・英語) と文言の組 (`New`・`NewN`、パッケージの変数で書く)、組から作るエラー (`Errorf`・`ErrorfN`、表示する入り口が `Message(l, err)` で文にする)、言語の決め方 (`Detect`: `YUGAO_LANG` → `[ui] language` → ロケール。移している間 (#46 の段 1〜16) は `auto` を日本語にする)。標準ライブラリだけで、ドメインの層 (どの層からも使う)。言語を決めて `SetDefault` を呼ぶのは `cmd/yugao/main.go` の `decideLang` だけで、TUI・MCP・Web・CLI には `Options.Lang`・`Server.Lang`・`cli.SetLang` で渡す。asagao から写した (`openspec/changes/i18n/`) |
| `internal/env` | プロセスの環境 (環境変数・`PATH`・ホーム) の読み口 `Env` (`OS()`・`Map`)。`LookPath`・`Command` は渡した `Env` の `PATH` で探し、その変数で動かす。`os.Getenv`・`exec.Command` などを呼んでよいのはここだけで、`env.OS()` を作るのは `cmd/yugao` の `main`・`wire` の `newOptions`・`xdg` だけ (`archtest/env_test.go`、`openspec/changes/archive/2026-12-14-test-env/`) |
| `internal/xdg` | 設定・データの置き場所 (XDG ベースディレクトリ)。環境は `Env` から。テストの中では本物のフォルダを返さない |
| `internal/archtest` / `internal/testguard` | 層と依存の向き・`TestMain` 隔離の自動検証 |
| `internal/testsupport` (`fakehttp`・`fakegithub`・`storefile`・`gitfixture`・`testenv`) | テスト専用の偽のサービスと、移行済みの store をテストごとにコピーする `storefile`、一時ディレクトリに git のリポジトリを作る `gitfixture` (使うパッケージは、`TestMain` のファイルの `init` で `gitfixture.ProcessEnv()` を呼ぶ。呼ばないと `Env` が止める)、テストごとの `Env` (ホームと XDG を一時フォルダに) を作る `testenv`。本番のコードからは import しない (`archtest`) |

層と依存の向きは `docs/design/adr/0003-layers-and-dependency-direction.md`、表は `internal/archtest/rules_test.go`。新しいパッケージを作ったら、表に足す。

## 確認コマンド

```sh
gofmt -l ./cmd ./internal   # 何も出なければよい
go build ./... && go vet ./... && go test -race ./...
npm run -s spec:validate    # 仕様 (openspec/) を変えたとき
```

`.claude/settings.json` の `env` で、Bash の既定の上限を 10 分 (`BASH_DEFAULT_TIMEOUT_MS`)、`go test` の上限を 40 分 (`GOFLAGS=-timeout=40m`。`scripts/land.sh` の `-timeout` と同じ値) にしてある。`-timeout` や Bash の `timeout` は付けなくてよい。

CI は PR のときだけ ubuntu で `go vet`・`go test`・govulncheck (依存の脆弱性)・仕様の検証 (design.md の大きさを含む)・`scripts/land_test.sh` とフックのテストを回す (文書だけの変更では回らない)。macOS は週に 1 回と手動 (`gh workflow run CI`) だけ。出力を読むときは `| grep -v '^ok\|no test files'` で失敗だけに絞る。

- **コミットの前に `gofmt -w` をかける。** CI は gofmt を検査しない。`gofmt -l ./cmd ./internal` が空になってからコミットする。

## 守ること

- **機能は、設計を承認してから実装する。** 使い勝手が変わる機能の Issue は、いきなりコードを書かない。
  1. `openspec/changes/<変更>/` に proposal・design (画面のモック付き)・tasks・specs を書き、`openspec validate <変更> --strict` を通す。design.md は 25KB まで。超えるなら段階ごとのファイル (`design-<段階>.md`) に分ける (`npm run spec:validate` の `scripts/check_design_size.sh` が確かめる)。
  2. 名前を付けないレビューのサブエージェント 1 人に、観点 (使い勝手・データの安全性など) を並べて渡して見てもらい、high/medium を直す。
  3. リーダーが要点と「決めること」をユーザーに見せる。ユーザーが確かめたら、リーダーが `openspec/changes/<変更>/APPROVED` (日付と「ユーザー承認」) を置く。実装担当は自分で置かない。
  4. 実装・テスト・レビュー。
  - `scripts/hooks/openspec-guard.sh` (`.claude/settings.json` の PreToolUse フック) が、APPROVED を足していないブランチでの `cmd/`・`internal/` の `.go` の書き換えを止める。設計を main に取り込み済みなら、ブランチ名を `<変更>-…` (例: `local-self-review-1-1`) にすれば止まらない。不具合の修正はブランチ名を `fix-<Issue 番号>` にすれば止まらない。`/mutation` の一時の worktree (ブランチ `mut-<branch>`) とマージの途中 (ぶつかったところの解決) も止まらない。
  - `cmd/`・`internal/` の `.go` は Edit / Write で書き換える。sed -i・リダイレクト・tee・python の書き込みなど、シェルでの書き換えは `scripts/hooks/no-shell-go-edit.sh` (Bash の PreToolUse フック) が止める。新しいファイルは Write、名前の変更は `git mv`、たくさんの箇所を同じように直すときは Edit の `replace_all` を使う。`gofmt -w`・`git mv`・リポジトリの外 (スクラッチパッドなど) への書き込みは通る。
  - 設計のレビューは 1 回にする。直したあとの確認は、high と medium の箇所だけを 1 人に見てもらう。
- **信用できない入力を扱う変更は、レビューにセキュリティの観点を入れる。** agent (MCP・CLI) からの入力、ファイル・パス、外の URL、GitHub から来た文字列 (PR の本文・コメント・差分・ファイル名) を扱う変更が対象。大きさの上限、書き手の詐称、シンボリックリンク、端末の制御文字、GitHub (api.github.com) 以外へトークンを送らないことを見る。
- **リリースの前に、全体のセキュリティレビューを 1 回する** (名前を付けないサブエージェント)。
- **本物の GitHub に書き込まない。** テストは `httptest` の偽サーバー (`internal/testsupport/fakegithub`) を使う。ふだんのトークン (`gh auth token`)・`~/.config/yugao` には、テストから触らない。本物で確かめる必要があるときは、リーダーがユーザーに確かめてから、確認用のリポジトリだけで行う。
- **利用者のリポジトリの store (`<git の共通ディレクトリ>/yugao/yugao.db`、ふつうは `.git/yugao/yugao.db`) を、作業中のブランチのビルドで開かない。** スキーマが進んで、元に戻せなくなる。yugao のリポジトリの中で `yugao review …` を動かしても、このリポジトリの `.git/yugao/` ができる。動かして確かめるときは、一時ディレクトリに作ったリポジトリ (テストは `internal/testsupport/gitfixture`) の中で動かし、`XDG_CONFIG_HOME` も一時ディレクトリに向ける。
- **マイグレーション** は `internal/store/schema.go` の末尾に足す。既にある項目は書き換えない。並行するブランチで番号がぶつかるので、取り込む順番はリーダーが決める。
- **GitHub から来た文字列は termsafe を通す。** 主な通り道: store の driver ラッパー (`termsafe_driver.go`)、JSON 列をデコードする場所 (`termsafe.Unmarshal`)、CLI の writer (`termsafe.Writer`)、エラーメッセージ (`internal/github` の `clip`)。新しく表示やエラーメッセージに出すときも通す。
- **人に見せる文は、日本語と英語の組で書く** (`internal/i18n`、#46)。組はパッケージの変数 (`var tFoo = i18n.New("…", "…")`) で書き、文を足し合わせて作らない。表示の文で分岐しない (値・sentinel・型で比べる)。エラーは `i18n.Errorf` で組と引数を持ち、表示する入り口が `i18n.Message(l, err)` で文にする。件数を持つ文は `NewN`・`ErrorfN`。GitHub から来た文字列は termsafe を通してから組に渡す。移し終えたパッケージは `internal/archtest/texts_test.go` の `noJapanesePackages` に入り、組の外に日本語を書けない。言語で変えないもの (JSON のキーと種類の値、コマンド・フラグ・道具の名前、GitHub に送る印) は組にしない。テストの言語は `testguard` が `YUGAO_LANG=ja` に固定する。英語で確かめるテストは `i18n.SetDefaultForTests` を使う (プロセスで 1 つの既定を変えるので、並列のパッケージでは `archtest` の `serialTests` に入れる)。エラーの文だけを見るなら、既定を変えずに `i18n.Message(i18n.En, err)` で比べる。
- **新しいパッケージには `testguard` を入れる** (`func TestMain(m *testing.M) { testguard.Main(m) }`。`internal/archtest/guard_test.go` が確かめる)。
- **ユーザーに判断を押し付けない。** GitHub への反映の状態があいまいなとき (送れたか分からない、など) は、GitHub を見て自動で照合する。確かめられなければ保留にして、次に確かめ直す。ユーザーに聞くのは、どうしても決められないときだけ。
- **git**
  - commit や push は、頼まれたときだけ。
  - `git add -A` は使わない。ほかの人の未コミットのファイルを巻き込むので、ファイルを指定する。
  - 並行して作業するときは `.worktrees/<branch>` に worktree を切る。
  - worktree に `node_modules` のリンクを置かない。openspec は PATH に入っているので、worktree の中でもそのまま `npm run -s spec:validate` が動く。未追跡のリンクが残ると、`scripts/land.sh merge` が「未コミットの変更がある」として止まる。
  - `git checkout -- .` や `reset --hard` は、自分専用の worktree の中でだけ使う。
- 依存を足すときは、理由をコミットメッセージに書く。
- **エージェントの署名**: `git log`・PR・Issue (コメント含む) で書き込み元が分かるよう、Claude Code は system-reminder 指定の `Co-Authored-By` (`LAND_TRAILERS` 含む) と `🤖 Generated with [Claude Code](https://claude.com/claude-code)` を必ず付ける (Gemini 側は `Co-Authored-By: Gemini (Antigravity) <noreply@google.com>` と `🤖 Generated with Gemini (Antigravity)` を使う)。セッション URL は載せない。
  - PR の本文と Issue (コメント含む) は日本語で書く。コミットのメッセージと PR のタイトルは英語でよい。
- 個人の情報 (名前・メールアドレス) をファイル・Issue・PR に書かない。
- 使う人向けの文書は、日本語版 (README.ja.md・docs/*.md) が原本で、英語版 (README.md・docs/en/) はその翻訳。日本語版を変えたら、同じブランチで英語版も直す。設計の文書 (docs/requirements.md・docs/design/・openspec/) は日本語だけ。

## チームで作業するとき

進め方の決まり (名前付きのチームメイトは 1 Issue につき実装担当だけ、テストとレビューはサブエージェント、など) は `~/.claude/CLAUDE.md` にある。ここには yugao に固有のことだけを書く。

- 役割ごとの決まりは `.claude/agents/` にある (`yugao-coder` / `yugao-tester` / `yugao-reviewer`)。汎用の `coder` などより、こちらを使う。
- テストとレビューの両方を呼ぶのは、`store` / マイグレーション / GitHub への書き込み / セキュリティ / 複数層の変更に絞る。
- 全パッケージの `go test -race ./...` は、PR を出す直前の 1 回だけにする (`scripts/land.sh pr` が push の前に回す。`merge` は build と vet だけ)。PR に入れるブランチは先にすべて `merge` してから、`pr` を 1 回流す。実装担当とテスト担当は、変えたパッケージだけを回す。
- 同じ文書 (docs/*.md など) を書き換える作業を並行させない。並行するなら、文書は片方のブランチにまとめる。

- `/land`: ブランチを取り込み、確認して PR を作る。`scripts/land.sh status` で worktree・origin との差・開いている PR と CI を 1 回で見る
- `/issue`: Issue を作る
- `/mutation`: テストの強さを確かめる
