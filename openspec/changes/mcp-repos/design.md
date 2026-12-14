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
- 読んだファイルの実体のパス (リンクをたどった先) を `Config.ReadFrom string` (`toml:"-"`) に持つ。6 章の「登録したリポジトリの中にあるか」に使う。
- 登録に無い・重なっている名前は、断らずにその名前だけ使わない (2 章)。それを知らせるのは標準エラーだけ (8 章)。

## 2. 鍵と照らし合わせ

- `repo` に渡すのは `owner/name` だけ (質問 1 の A)。比べるのは `workspace.ScopeKey` (小文字)。登録の鍵 `Entry.Key()` (パス) は受けない・出さない。
- 「使える」リポジトリ = `[mcp] repos` にあり、かつ全体の登録の `Entries.Scopes().ByKey` にあるもの。`Duplicated` にあるもの・`owner/name` の無い登録・登録が無い名前は使えない。
- 照らす順 (`wire.MCPRepos.Lookup`。何かを開く・読む前に全部を終える):
  1. 形: 256 バイトまで、`ValidRepoGitHub`。違えば引数のエラー (`ErrRepoArg`)。入力の値を文に入れない。
  2. `config.toml` と登録を読み直す (質問 7 の B。登録は `CachedBook`、`config.toml` も Lstat の印 (サイズ・時刻・inode) が変わったときだけ読み直す)。6 章の守りに当たれば、`repos` は空と同じ。
  3. サーバーのリポジトリ (ホーム) の `scope` と同じなら、ホームの面を返す (`repos` に書いていなくてよい。ホームはもう見えているため)。ホームの `scope` は今の `registeredRepo.RegisteredRepo` で決める。
  4. 使えないなら `ErrRepoNotAllowed`。「`repos` に無い」「登録が無い」「重なっている」「`repos` が空になった」を同じ文で返す (許していないリポジトリがあるかを見せないため。質問 8)。
  5. 登録に `path` が無い (`missing`) なら `ErrRepoMissing`、bare の形 (`FindRepo` の形 1・2・3) なら `ErrRepoBare` (質問 3 の A)。これらは `list_repos` に出るので、分けて返してよい。
  6. 3 章で開く (開いたものは使い回す)。

## 3. 許したリポジトリの開き方

- `wire.Open(ctx, entry.Path, WithEnv(e), WithCommon(found.Common), withAgent, WithExistingOrNew())` で、`OpenMCP` と同じ組み立て (`Publish` なし、承認の鍵を読まない、`agent-sync.json` で数える) にする。`found` は `workspace.FindRepo(entry.Path)` の結果。`WithCommon` は今の「git が見つけた共通ディレクトリが確かめたものと違えば `ErrOtherCommonDir`」に使う。作業ツリーの確かめ (`checkOwnTree`) も今の `Open` のまま通る。
- store (質問 2 の C、新しい `WithExistingOrNew`):
  1. `store.OpenExisting` (作らない・移さない・view と trigger と WAL でないものを断る)。
  2. `ErrNoData` なら `store.OpenNew` (`Mkdir`・`O_EXCL`)。
  3. `OpenNew` が `ErrNotNew` (その間にほかのプロセスが作った) なら、1 をもう 1 回だけ。
  4. 版が違う (`*VersionError`) なら `ErrRepoOldStore` (古い) か `ErrRepoNewStore` (新しい) で断る。移すのは利用者が TUI で確かめたときだけ (ADR 0111 の 5)。
- ホームは今のまま (`store.OpenInRepo`。起動したリポジトリでは今までどおり移す)。
- 開いた `*wire.Services` は `MCPRepos` が共通ディレクトリの実体のパスを鍵に持ち、サーバーが止まるまで使い回す (`Close` で全部閉じる)。呼び出しのたびに、登録から見つけた共通ディレクトリと持っているものを `os.Stat` + `os.SameFile` で比べ、違えば (登録の `path` が変わった) 新しく開く。開いたものの数は 128 まで、超えたら `ErrRepoTooMany` (「サーバーを起動し直してください」)。開くのは鍵ごとのロックの中で 1 回だけ。
- 開いた store に書くのはその変更の道具だけで、ほかのリポジトリの store には書かない (受け入れ条件「それぞれのストアに書かれる」)。

## 4. 起動のしかた

| 起動した場所 | `repos` (起動のとき) | 振る舞い |
|---|---|---|
| リポジトリの中 | 空 | 今と同じ。道具 16 個、`repo` も `list_repos` も無い |
| リポジトリの中 | 空でない | ホームあり。道具 17 個 (`list_repos`)、全部に `repo` (省けばホーム) |
| リポジトリの外 | 空 | 今と同じく起動を断る |
| リポジトリの外 | 空でない | ホームなし。`get_status` は `repo` を省くと許したすべて (`mode: "folder"`)、ほかは `repo` が要る (`ErrRepoRequired`) |

- 「リポジトリの外」は `wire.Locate` が `Cross` を返したとき。bare の中など、今 `OpenMCP` が断る場所は今のまま断る。
- 道具の一覧と引数の形は、起動のときの `repos` が空かどうかで決める (MCP の道具の一覧は起動のあとに変えない)。起動のあとに空から足したときは起動し直しが要る (docs に書く)。起動のあとに空にしたときは、`repo` を渡すと `ErrRepoNotAllowed` (2 章の 4)。
- `repos` が空のときの道具の入力の形は、今とちょうど同じにする (`repo` の欄を schema から消す。go-sdk の schema は `additionalProperties: false` なので、渡せば引数のエラーになる)。

## 5. 上限 (質問 5 の A)

- 書き込み 600 回/時 (`Server.writes`)、`wait_for_review` 4・`get_diff` 2 (`Server.busy`) は、今と同じくサーバーに 1 つで、どのリポジトリへの呼び出しも同じ数から取る。
- GitHub の読み (1 時間 30 回) は今の `agent-sync.json` (state のフォルダ、すべてのリポジトリとプロセスで合算) のまま。`get_status {reviews: true}` をリポジトリの外で呼ぶと、今の `status --reviews` と同じく 1 回 100 リポジトリまで (超えた数は `reviews.more_repos`) を GraphQL の問い合わせごとに数える (`countedReviews`)。60 秒の間隔 (`others-read.json`) も同じ。
- `get_diff` の `cursor` は、作った変更のリポジトリの `scope` も鍵の要約 (`diffKey`) に入れ、ほかの `repo` で使うと `errBadCursor`。

## 6. 設定とファイルの守り (質問 6 の A)

sandbox は作業ツリーと `.git` を書ける (ADR 0100 の 7)。dotfiles をリポジトリで持ち、`config.toml` をそこへのリンクにしていると、そのリポジトリを sandbox に見せたとき、同じ uid のまま `repos` を書き足せる。yugao は「登録したリポジトリの中か」だけは見分けられるので、次のときは `repos` を空と同じにする (`MCPRepos` が呼び出しのたびに確かめる。登録と `config.toml` の印が変わらなければ前の答えを使う):

1. `config.toml` の実体 (`Config.ReadFrom`) が、登録のどれかの `path` の作業ツリーか共通ディレクトリの中にある (`safefile.Under`。リンクを解いて比べる。登録の数は 1,000 まで)。
2. 設定のフォルダ (`approval.key` などの置き場所) か state のフォルダ (`agent-sync.json`・`others-read.json`) が、許したリポジトリのどれか (とホーム) の作業ツリーか共通ディレクトリの中にある。今の `approvalkey` の `inside` (ファイルごとの確かめ) はそのまま残し、これは「許すかどうか」の前の確かめとして足す。
3. ホームがあるとき、ホームの作業ツリーか共通ディレクトリの中に 1 がある (今の `[agent] command` は見ていないが、`repos` だけはこれも見る)。

断ったときは標準エラーに 1 行 (8 章) を出し、エージェントへの結果には「許していない」と同じ文だけを返す。

## 7. git と store の中身

- 許したリポジトリでは、そこで `yugao mcp` を起動したときと同じく git を動かす (`gitrepo` の今の環境: `GIT_DIR` などを外し、読む git は `GIT_NO_LAZY_FETCH=1`・`GIT_ALLOW_PROTOCOL=none`、フックを動かさない)。利用者が `repos` に書くことは、「そのリポジトリでも `yugao mcp` を起動してよい」と同じ意味になる (ADR 0115 に書く)。許していない登録では、今までどおり MCP から git を動かさない。
- store の中身・`.git/config`・`repo_meta` は今までどおり信用しない。ほかの人の PR を読む先は、開いたリポジトリの登録の `owner/name` (`registeredRepo`) と比べる今の決まり (#50) がそのまま効く。開くときに登録の `path` から `WithCommon` で共通ディレクトリを固定するので、`.git` の付け替えでほかのリポジトリの store を読ませられない。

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
  - 開いた store は 128 まで使い回す (3 章)。
