# 設計: 1 つの `yugao mcp` で、設定で許した複数のリポジトリを扱う (`mcp-repos`)

Issue #170。質問 1〜8 はすべて推奨案 (1:A、2:C、3:A、4:A、5:A、6:A、7:B、8:はい)。鍵は #167 とそろえた `owner/name` (spec `repo-scope`)。道具ごとの形・出力の例・エラーの文・テストは design-mcp.md。ADR の案は `docs/design/adr/0115-mcp-allowed-repos.md`。

## 1. 設定 `[mcp] repos`

```toml
# $XDG_CONFIG_HOME/yugao/config.toml (sandbox から書けない場所)
[mcp]
repos = ["acme/api", "acme/web"]   # 既定は空 = 今のまま (起動したリポジトリだけ)
```

- 型: `settings.MCPConfig{ Repos []string }` (`toml:"mcp"`)。断ったわけは `Config.MCPReposRefused string` (`toml:"-"`、`AgentRefused` と同じ形)。
- 読み方 (`internal/config` の `LoadFile`。どれかに当たれば `Repos` を空にして `MCPReposRefused` に文を入れる。`config.toml` のほかの設定は使う):
  1. 101 件以上。
  2. 他人が書ける `config.toml` (`writableByOthers`、`[agent] command` と同じ倒し方)。
- 名前の形は `internal/wire` (`MCPRepos`) が確かめる (`config` は `workspace` を import しないため)。1 つでも `workspace.ValidRepoGitHub` を通らない名前 (`*`・`acme`・`acme/*`・空白入り・`.git` で終わる、など) があれば、一覧ごと使わない。まとめての指定は形で断る。
- 同じ名前 (`ScopeKey` で比べる) が 2 回あれば 1 つにまとめる (断らない)。
- 読んだファイルにたどり着くまでのリンクの道筋 (リンクそのものの場所・リンクだったフォルダ・最後の実体。6 章) を `Config.ReadChain []string` (`toml:"-"`) に持つ。6 章の「登録したリポジトリの中にあるか」に使う。
- 読み直したときに toml の解析か `validate` が失敗したら、`repos` は空と同じにし (断る側に倒す)、標準エラーに 1 回出す。
- 登録に無い・重なっている名前は、断らずにその名前だけ使わない (2 章)。それを知らせるのは標準エラーだけ (8 章)。

## 2. 鍵と照らし合わせ

- `repo` に渡すのは `owner/name` だけ (質問 1 の A)。比べるのは `workspace.ScopeKey` (小文字)。登録の鍵 `Entry.Key()` (パス) は受けない・出さない。
- 「使える」リポジトリ = `[mcp] repos` にあり、かつ全体の登録の `Entries.Scopes().ByKey` にあるもの。`Duplicated` にあるもの・`owner/name` の無い登録・登録が無い名前は使えない。
- 照らす順 (`wire.MCPRepos.Lookup`。何かを開く・読む前に全部を終える):
  1. 形: 256 バイトまで、`ValidRepoGitHub`。違えば引数のエラー (`ErrRepoArg`)。入力の値を文に入れない。
  2. `config.toml` と登録を読み直す (質問 7 の B)。`config.toml` は呼び出しのたびに読む (1 MiB まで。リンクの先を書き換えたときにも効かせるため、印で使い回さない)。登録は今の `CachedBook`。6 章の守りに当たれば、`repos` は空と同じ。
  3. サーバーのリポジトリ (ホーム) の `scope` と同じなら、ホームの面を返す (`repos` に書いていなくてよい。ホームはもう見えているため)。ホームの `scope` は今の `registeredRepo.RegisteredRepo` で決める。
  4. 使えないなら `ErrRepoNotAllowed`。「`repos` に無い」「登録が無い」「重なっている」「`repos` が空になった」を同じ文で返す (許していないリポジトリがあるかを見せないため。質問 8)。
  5. 登録に `path` が無い (`missing`) なら `ErrRepoMissing`、bare の形 (`FindRepo` の形 1・2・3) なら `ErrRepoBare` (質問 3 の A)。これらは `list_repos` に出るので、分けて返してよい。
  6. 3 章で開く (開いたものは使い回す)。開くときのエラー (store・git・パスの確かめ) は、決まった文の `ErrRepoUnavailable` (「このリポジトリは今使えません。利用者が TUI で開いて確かめてください」) に置き換えてエージェントに返し、わけは標準エラーにだけ出す (store の `PlaceError` や git のエラーはパスを含むため)。

## 3. 許したリポジトリの開き方

道具が要るものによって 3 つの開き方を使う。読む道具が store を作らないため (spec `approval-report`・`status-report` の「作らない・移さない」)。

| 道具 | 開き方 | git | store が無いとき |
|---|---|---|---|
| `get_status`・`list_approvals` | リポジトリの外の `status`・`approval list` と同じ: `FindRepo` の共通ディレクトリを `RepoStatus`・`RepoApprovalList` に渡し、store を読むだけで開く (`store.OpenReadOnly`) | 動かさない | 行が `nodata` (今の決まった文) |
| `get_review`・`list_threads`・`get_diff`・`get_approval`・`wait_for_review`・prompt | `Services` を `WithExistingOnly` で開く | 動かす | `ErrRepoNoData` (「このリポジトリにはまだ yugao の変更がありません。start_review で始めます」) |
| 書く道具 (`start_review` など)・`sync_reviews` | `Services` を `WithExistingOrNew` で開く | 動かす | 作る |

- `Services` は `wire.Open(ctx, entry.Path, WithEnv(e), WithCommonDir(found.Common), withAgent, <開き方>)` で、`OpenMCP` と同じ組み立て (`Publish` なし、承認の鍵を読まない、`agent-sync.json` で数える) にする。`found` は `workspace.FindRepo(entry.Path)` の結果。`WithCommonDir` は今の「git が見つけた共通ディレクトリが確かめたものと違えば `ErrOtherCommonDir`」に使う。作業ツリーの確かめ (`checkOwnTree`) も今の `Open` のまま通る。
- store の開き方 (質問 2 の C):
  - `WithExistingOnly`: `store.OpenExisting` だけ (作らない・移さない・view と trigger と WAL でないものを断る)。今の `noMigrate` と同じ。
  - `WithExistingOrNew` (新しい): `OpenExisting` → `ErrNoData` なら `store.OpenNew` (`Mkdir`・`O_EXCL`) → `ErrNotNew` (その間にほかのプロセスが作った) なら `OpenExisting` をもう 1 回だけ。
  - 版が違う (`*VersionError`) なら `ErrRepoOldStore` (古い) か `ErrRepoNewStore` (新しい) で断る。移すのは利用者が TUI で確かめたときだけ (ADR 0111 の 5)。
- ホームは今のまま (`store.OpenInRepo`。起動したリポジトリでは今までどおり移す)。
- 開いた `*wire.Services` は `MCPRepos` が `scope` ごとに 1 つだけ持ち、サーバーが止まるまで使い回す (`Close` で全部閉じる)。数は許したものの数 (100) とホームまでで、ほかに上限は要らない。呼び出しのたびに、登録から見つけた共通ディレクトリと持っているものを `os.Stat` + `os.SameFile` で比べ、違えば (登録の `path` が変わった、`.git` を作り直された) 新しく開いて同じ `scope` の席を入れ替える。前のものは、使っている呼び出し (最大 30 分の `wait_for_review` を含む) の数を数えておき、0 になったら閉じる。開くのは `scope` ごとのロックの中で 1 回だけ。
- 開いた store に書くのはその変更の道具だけで、ほかのリポジトリの store には書かない (受け入れ条件「それぞれのストアに書かれる」)。

## 4. 起動のしかた

| 起動した場所 | `repos` (起動のとき) | 振る舞い |
|---|---|---|
| リポジトリの中 | 空 | 今と同じ。道具 16 個、`repo` も `list_repos` も無い |
| リポジトリの中 | 空でない | ホームあり。道具 17 個 (`list_repos`)、全部に `repo` (省けばホーム) |
| リポジトリの外 | 空 | 今と同じく起動を断る |
| リポジトリの外 | 空でない | ホームなし。`get_status` は `repo` を省くと許したすべて (`mode: "folder"`)、ほかは `repo` が要る (`ErrRepoRequired`) |

- `repos` が空なら、場所を調べずに今の経路 (`wire.OpenMCP`) のままにする。
- `repos` が空でないときの「リポジトリの外」は、`gitrepo.Locate` が `Outside` (git が「リポジトリではない」と答えた) を返したときだけ。上のフォルダがリポジトリなら、直下にリポジトリがあっても今と同じくそのリポジトリをホームにする (`wire.Locate` の `Cross` は使わない)。bare の中など、今 `OpenMCP` が断る場所は今のまま断る。
- 起動のときの「`repos` が空か」は、1 章と 6 章の守りを通したあとの値で決める。
- 道具の一覧と引数の形は、起動のときの `repos` が空かどうかで決める (MCP の道具の一覧は起動のあとに変えない)。起動のあとに空から足したときは起動し直しが要る (docs に書く)。起動のあとに空にしたときは、`repo` を渡すと `ErrRepoNotAllowed` (2 章の 4)。
- `repos` が空のときの道具の入力の形は、今とちょうど同じにする (`repo` の欄を schema から消す。go-sdk の schema は `additionalProperties: false` なので、渡せば引数のエラーになる)。`Server.face` でも、`Repos` が無効なのに `repo` が空でなければ `ErrRepoArg` で断る (二重の守り)。

## 5. 上限 (質問 5 の A)

- 書き込み 600 回/時 (`Server.writes`)、`wait_for_review` 4・`get_diff` 2 (`Server.busy`) は、今と同じくサーバーに 1 つで、どのリポジトリへの呼び出しも同じ数から取る。
- GitHub の読み (1 時間 30 回) は今の `agent-sync.json` (state のフォルダ、すべてのリポジトリとプロセスで合算) のまま。`get_status {reviews: true}` をリポジトリの外で呼ぶと、今の `status --reviews` と同じく 1 回 100 リポジトリまで (超えた数は `reviews.more_repos`) を GraphQL の問い合わせごとに数える (`countedReviews`)。60 秒の間隔 (`others-read.json`) も同じ。
- `get_diff` の `cursor` は、作った変更のリポジトリの `scope` も鍵の要約 (`diffKey`) に入れ、ほかの `repo` で使うと `errBadCursor`。

## 6. 設定とファイルの守り (質問 6 の A)

sandbox は作業ツリーと `.git` を書ける (ADR 0100 の 7)。dotfiles をリポジトリで持ち、`config.toml` をそこへのリンクにしていると、そのリポジトリを sandbox に見せたとき、同じ uid のまま `repos` を書き足せる。yugao は「登録したリポジトリの中か」だけは見分けられるので、次のときは `repos` を空と同じにする (`MCPRepos` が呼び出しのたびに確かめる):

1. `config.toml` を読むまでの道筋 (`Config.ReadChain`) のどれかが、登録のどれかの「中」にある。
   - 道筋: `$XDG_CONFIG_HOME/yugao/config.toml` から、パスの各段を `Lstat`・`Readlink` で 1 段ずつ解き、通ったリンクそのものの場所 (ファイルのリンクとフォルダのリンク) と、最後の実体を並べたもの (40 段まで。超えれば断る)。最後だけを比べると、sandbox が dotfiles の中の `config.toml` を、登録していない書ける場所へのリンクに置き換えたときにすり抜けるため、途中の段も比べる。
   - 「中」: 登録の `path` の作業ツリー、その共通ディレクトリ、項目の `worktrees` と `[planned] worktrees` の場所 (どれもリンクを解いた実体で比べる。登録の数は 1,000 まで)。
   - 読んだファイル (`safefile.Read` が開いたもの) と、道筋の最後の実体が `os.SameFile` でなければ断る (確かめと読みのあいだの付け替え)。
2. 設定のフォルダ (`approval.key` などの置き場所) か state のフォルダ (`agent-sync.json`・`others-read.json`) が、許したリポジトリのどれか (とホーム) の作業ツリーか共通ディレクトリの中にある。今の `approvalkey` の `inside` (ファイルごとの確かめ) はそのまま残し、これは「許すかどうか」の前の確かめとして足す。
3. ホームがあるとき、ホームの作業ツリーか共通ディレクトリの中に 1 がある (今の `[agent] command` は見ていないが、`repos` だけはこれも見る)。

断ったときは標準エラーに 1 行 (8 章) を出し、エージェントへの結果には「許していない」と同じ文だけを返す。

見分けられないもの (docs/mcp.md に書く): 登録していないリポジトリ (dotfiles など) の中の `config.toml` を sandbox に見せている場合。許しは設定ごとで、sandbox ごとではない。同じ uid で書ける `config.toml` は、`[agent] command` などほかの設定でも今は守れていない (この変更では扱わず、別の Issue にする)。

## 7. git と store の中身

- 許したリポジトリでは、そこで `yugao mcp` を起動したときと同じく git を動かす (`gitrepo` の今の環境: `GIT_DIR` などを外し、読む git は `GIT_NO_LAZY_FETCH=1`・`GIT_ALLOW_PROTOCOL=none`、フックを動かさない)。利用者が `repos` に書くことは、「そのリポジトリでも `yugao mcp` を起動してよい」と同じ意味になる (ADR 0115 に書く)。許していない登録では、今までどおり MCP から git を動かさない。
- store の中身・`.git/config`・`repo_meta` は今までどおり信用しない。ほかの人の PR を読む先は、開いたリポジトリの登録の `owner/name` (`registeredRepo`) と比べる今の決まり (#50) がそのまま効く。開くときに登録の `path` から `WithCommonDir` で共通ディレクトリを固定するので、`.git` の付け替えでほかのリポジトリの store を読ませられない。

## 8. エージェントに見せる範囲と標準エラー (質問 8)

- 道具の説明に「`repo` で、利用者が許したリポジトリの中身 (コメント・差分・PR の題) を読める」と書く。
- `list_repos` は `scope`・`missing`・`bare` だけ。パス・登録の数・許していない登録があるか・`repos` に書いたのに使えない名前は返さない。
- 標準エラー (MCP のクライアントのログ) にだけ出すもの。起動のときと、中身が前と変わったときに 1 回ずつ (呼び出しのたびには出さない):

```
yugao mcp: [mcp] repos: 登録が無いので使いません: acme/old
yugao mcp: [mcp] repos: 登録が重なっているので使いません: acme/api
yugao mcp: [mcp] repos を使いません: config.toml が登録したリポジトリの中にあります
yugao mcp: [mcp] repos を使いません: config.toml をほかの人が書けます
yugao mcp: [mcp] repos を使いません: 名前の形が違います (2 つ目)
```

  パスは出さない (`config.toml` の場所は利用者が知っている)。名前は termsafe を通す。

## 9. ほかの変更とのぶつかり (設計中・未承認)

- **web-anywhere** (`open_approval_page`、ADR 0114 の番号を使う): 道具の名前はぶつからない。どちらかが後に入るときに、(1) 道具の数 (16/17 → 17/18)、(2) `open_approval_page` にも `repo` を足し、ホームでなく `repo` のリポジトリの `scope` で頼む、(3) spec の「MCP に承認と送り出しの道具を出さない」の「`list_approvals` はサーバーのリポジトリだけ」の文、を後から入る側が合わせる。ADR はこちらを 0115 にする (番号は取り込む順にリーダーが決め直してよい)。
- **pr-edit** (#166、`update_description` に `discard`、`get_approval` に `schema_version`): 引数の名前はぶつからない。`repo` は両方の道具に足す。後から入る側が spec の道具の欄を合わせる。
- どちらも `internal/mcpserver/tools.go` の入力の型と `ToolNames` を触るので、取り込むときに文の衝突が出る (中身はぶつからない)。

## 10. 決めたこと (Issue のコメント) とこの設計で決めた細かいこと

- 決めたこと: 1:A・2:C・3:A・4:A・5:A・6:A・7:B・8:はい。
- この設計で決めたこと (Issue に無かったもの):
  - `[mcp] repos` は 100 件まで。形の違う名前が 1 つでもあれば一覧ごと使わない (1 章)。
  - `repos` に無くても、ホームの `scope` は `repo` に渡せる (2 章の 3)。
  - 道具の形は起動のときに決め、空から足したときは起動し直す (4 章)。
  - `status` の `repos[]` に `scope` を足す (CLI と MCP。リポジトリの外の `get_status` の行から `repo` に渡す値が要るため。design-mcp.md 2 章)。
- 2 回目に聞いたこと (2026-12-15 Issue のコメント): 設定のリンク 1:A、空から足したら起動し直す 2:A、`status` の `scope` 3:A。
  - 読む道具は store を作らない。`get_status`・`list_approvals` は git も動かさない (3 章)。
  - 開くときのエラーは決まった文にし、わけは標準エラーにだけ出す (2 章の 6)。
