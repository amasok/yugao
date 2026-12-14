# 設計 (道具・出力・テスト): `mcp-repos`

設定・鍵・開き方・守りは design.md。ここは MCP の道具ごとの形、出力の例、エラーの文、テスト。

## 1. 道具と `repo` の引数

`[mcp] repos` が起動のときに空でなければ (design.md 4 章)、次をすべて足す。空なら道具も引数も今とちょうど同じ。

| 道具 | `repo` を渡したとき | `repo` を省いたとき (ホームあり) | 省いたとき (ホームなし) | 段 |
|---|---|---|---|---|
| `list_repos` (新) | 引数なし | 許したもの | 許したもの | a |
| `get_review`・`list_threads`・`get_diff` | そのリポジトリの変更 | 今と同じ | `ErrRepoRequired` | a |
| `get_status` | そのリポジトリだけ (`mode: "repo"`) | 今と同じ | 許したすべて (`mode: "folder"`) | a |
| `get_approval`・`list_approvals` | そのリポジトリ (`list_approvals` はリポジトリの中の `approval list --json` と同じ形) | 今と同じ | `ErrRepoRequired` | a |
| `start_review`・`add_comment`・`reply`・`mark_addressed`・`request_review`・`update_description`・`draft_reply`・`propose_reviewers`・`sync_reviews` | そのリポジトリの store に書く (`sync_reviews` は GitHub を読んで書く) | 今と同じ | `ErrRepoRequired` | b |
| `wait_for_review` | そのリポジトリの store を待つ | 今と同じ | `ErrRepoRequired` | b |
| prompt `ask_review` | 引数 `repo` を足し、そのリポジトリの変更について聞く | 今と同じ | `ErrRepoRequired` | b |

- 入力の型は、どれも埋め込みの `RepoArg{ Repo string \`json:"repo,omitempty"\` }` を持つ (説明: 「利用者が許したリポジトリの owner/name (list_repos で見る)。省くとサーバーを起動したリポジトリ」)。`repos` が空のときは、`addTool` が作る入力の schema から `repo` を消す (`ListApprovalsInput` は今の「引数なし」に戻る)。go-sdk の `jsonschema.For` が埋め込みを平らにしないときは、各入力の型に欄を直に書く (段 a で確かめる)。
- `change` の意味は変えない (そのリポジトリの中の変更の id・ブランチの名前・`pr:<番号>`)。`change` を省いて `repo` を渡したときの「今のブランチ」は、そのリポジトリの登録の `path` の作業ツリーの今のブランチ。
- `start_review` の `head` を省いて `repo` を渡したときも同じ (登録の `path` の作業ツリーの今のブランチ)。`pr` を渡したときの読む先の確かめ (#50) は、開いたリポジトリの登録で行う。
- 書き手は今と同じ `agent:mcp:<クライアントの名前>`。どのリポジトリでも同じ。
- サーバーの instructions に、`repos` が空でないときだけ次の 1 段を足す: 「`repo` (owner/name) を渡すと、利用者が許したほかのリポジトリを扱えます。許したものは list_repos で見ます。同じ変更には、いつも同じ `repo` を渡してください。」

## 2. 出力

### 2.1 `list_repos`

```json
{"schema_version":1,"repos":[
  {"scope":"acme/api"},
  {"scope":"acme/infra","bare":true},
  {"scope":"acme/web","missing":true}
]}
```

- 並びは `ScopeKey` の順。`repos` の中で使えるもの (design.md 2 章) だけ。ホームは `repos` に書いてあるときだけ出す。
- 型は `readmodel.MCPRepos`・`MCPRepo{Scope string; Missing, Bare bool}`。`scope` は登録の `github` から作る (spec `repo-scope`)。書き込みの回数に数えず、store も git も読まない (登録を読むだけ)。
- CLI の対になるもの: `yugao repos list --json` (登録の全体。`cmd/yugao/parity_test.go` に「MCP は許したものだけ」の `why` を書く)。

### 2.2 `get_status` をリポジトリの外で `repo` なしに呼ぶ

```json
{"schema_version":1,"mode":"folder","read_at":"…","note":"…","totals":{…},
 "repos":[
  {"name":"api","scope":"acme/api","status":"ok","rows":[…],"read_at":"…"},
  {"name":"infra","scope":"acme/infra","status":"ok","bare":true,"rows":[],"read_at":"…"},
  {"name":"web","scope":"acme/web","status":"missing","rows":[],"read_at":"…"}]}
```

- リポジトリの外の `yugao status --json` と同じ組み立て (`registryAdapter`) を、使える `scope` だけに絞った登録 (`allowedRegistry`) で動かす。`reviews`・`planned`・`author` も同じ (design.md 5 章の上限)。
- `repos[].scope` (新しいキー、`omitempty`): 登録の `owner/name` が `Scopes().ByKey` にあるときだけ。CLI の `status --json` (外も中も) にも同じく付く。`schema_version` は 1 のまま (キーを足すだけ。消さない・名前を変えない)。リポジトリの中の `mode: "repo"` の行は、`registeredRepo` で決まるときだけ付く。

### 2.3 そのほか

- `repo` を渡した道具の結果の形は、そのリポジトリで起動した `yugao mcp` の同じ道具と同じ (`read_at` のほか)。結果に `repo` を足さない。

## 3. エラーの文 (i18n の組、`internal/mcpserver/text.go`・`internal/wire/text.go`)

| sentinel | 日本語 | 英語 |
|---|---|---|
| `ErrRepoArg` | repo は owner/name の形で渡してください | Pass repo as owner/name |
| `ErrRepoNotAllowed` | このリポジトリは MCP で使えません。使えるものは list_repos で見られます (許すのは利用者です) | This repository is not available over MCP. See list_repos for the ones that are (the user allows them) |
| `ErrRepoMissing` | このリポジトリは手元にありません。取ってくるのは利用者です | This repository is not on this machine. The user fetches it |
| `ErrRepoBare` | bare の形で登録したリポジトリは、MCP の repo では扱えません。worktree の中で yugao mcp を起動してください | A repository registered in bare form cannot be used with repo. Start yugao mcp in one of its worktrees |
| `ErrRepoRequired` | repo を渡してください (このサーバーはリポジトリの外で起動しています。list_repos で選べます) | Pass repo (this server runs outside a repository; see list_repos) |
| `ErrRepoOldStore` | このリポジトリのデータは古い版の yugao のものです。利用者が TUI で開いて移すまで使えません | This repository's data is from an older yugao. It can be used after the user opens it in the TUI and migrates it |
| `ErrRepoNewStore` | このリポジトリのデータは新しい版の yugao のものです | This repository's data is from a newer yugao |
| `ErrRepoTooMany` | 開いたリポジトリが多すぎます。サーバーを起動し直してください | Too many repositories are open. Restart the server |

- エージェントの入力 (`repo` の値) とパスは、どの文にも入れない。store・git のエラーは今の `toolError` (termsafe) を通る。

## 4. テスト

リポジトリは一時ディレクトリの `gitfixture`、`XDG_CONFIG_HOME`・state・ホームは `testenv`。GitHub は `fakegithub`。

- **今と同じ** (`mcpserver/repos_off_test.go`): `repos` が空 (と `[mcp]` が無い) とき、`tools/list` の名前と各入力の schema が今の golden とちょうど同じ。`repo` を渡すと引数のエラーで、store に何も書かない。
- **扱える** (`wire/mcp_repos_test.go`・`mcpserver/repos_test.go`): `acme/api` と `acme/web` を登録し `repos` に書いて、`acme/api` の中で起動。`repo: "acme/web"` の `start_review`・`add_comment` が `web/.git/yugao/yugao.db` に書かれ、`api` の store は変わらない。`ACME/Web` でも同じ。store の無い `web` では store が作られる。
- **断る**: `repos` に無い・登録が無い・重なった (`acme/api` と `ACME/api`)・`owner/name` の無い登録の名前を渡すと、同じ文で断り、そのリポジトリの store が作られず (`.git/yugao` が無いまま)、git も動かない (偽の `PATH` の git の記録)。`list_repos` にも出ない。形の違う値 (`../x`・`acme/*`・257 バイト・制御文字入り) は `ErrRepoArg` で、文に値が出ない。
- **外で起動**: リポジトリの外で `repos` ありで起動 → `get_status` (repo なし) が `mode: "folder"` で許したものだけ。ほかの道具は `ErrRepoRequired`。`repos` なしでは起動を断る。
- **設定の守り**: (1) 0666 の `config.toml`、(2) 登録したリポジトリの中のファイルへのリンクの `config.toml`、(3) `XDG_STATE_HOME` を許したリポジトリの中に向けた、(4) `*` を含む、(5) 101 件、のそれぞれで、`repo` は `ErrRepoNotAllowed`・`list_repos` は空で、標準エラーに 1 行 (パスなし) が 1 回だけ出る。
- **読み直す** (質問 7): 起動のあと `repos` から `acme/web` を外すと、次の呼び出しで断る。登録の `path` をほかのリポジトリに書き換えると、新しく開き直し、前の store には書かない。
- **store の版**: 古い版の store (`storefile` の古いもの) → `ErrRepoOldStore` で、写しも移行もしない (`user_version` が変わらない)。新しい版 → `ErrRepoNewStore`。view を足した store → 断る。
- **付け替え**: 許したリポジトリの `.git` をほかのリポジトリへのリンク・gitfile にすると、開かずに断る (`ErrOtherCommonDir`・`ErrForeignGitDir`)。
- **上限**: `acme/api` と `acme/web` に 300 回ずつ書いたあとの 601 回目がどちらでも断られる。`wait_for_review` を 2 つのリポジトリに 2 つずつ待たせた 5 つ目が断られる。`get_diff` の `cursor` をほかの `repo` で使うと `errBadCursor`。
- **GitHub の読み**: 2 つのリポジトリで `get_status {reviews: true}`・`sync_reviews` を呼ぶと、`agent-sync.json` の数が合算され、31 回目が断られる。外の `get_status {reviews: true}` は 1 回 100 リポジトリまで。
- **見せない**: どの道具の結果・エラーにも、ホーム・登録の `path`・共通ディレクトリが出ない (結果の JSON を一時ディレクトリの名前で探す)。
- **書き手**: `repo` を渡した `reply` の書き手が `agent:mcp:<名前>`。
- **parity**: `cmd/yugao/parity_test.go` に `list_repos` の行。`archtest/agentface_test.go` に、mcpserver が持つ面の型 (`mcpserver.Face`) が今の面だけを持つこと。
