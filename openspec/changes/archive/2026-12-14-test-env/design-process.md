# 設計: 子プロセスの環境 (#121)

design.md の 3 章の中身 (段 1・2・2b)。


## 3.1 `internal/gitrepo`

- `Repo` に `env env.Env` を足す。`Open(ctx, e, dir)`。`Locate(ctx, e, dir)`・`TopLevel(ctx, e, dir)`・`WorkTreeSetting(ctx, e, gitDir)`・`RepoName(ctx, e, dir)` と、中の `PushURL`・`LsRemote`・`Push`・`SetUpstream` も `e` を受ける (`Repo` のメソッドは `r.env` を渡す)。
- 中の関数: `run(ctx, e, dir, …)`・`runC`・`runWith`・`exec1`・`git(ctx, e, dir, …)`・`netGit(ctx, e, dir, …)`・`ffRun.cmd` (`ffRun` が `env` を持つ)。子は `env.Command(ctx, e, "git", …)` で作り、`c.Env` を下の絞ったものに差し替える。段 2b で、git を作る所を `gitCmd` 1 つにまとめる (3.4)。
- 環境の組み立て: `env()` → `gitEnv(e)` は `e.Environ()` から `keep` で絞り、今と同じ 4 つを足す。`netEnv()` → `netEnv(e)` も同じ `droppedEnv` と `GIT_TRACE*` の外し方。足す値 (`GIT_TERMINAL_PROMPT=0` など) と並びは変えない (同じ名前は後のものが勝つ、を保つ)。
- git の場所: 呼ぶたびに `env.Command` の中の `LookPath`。見つからないときは今の `exec.CommandContext` が `Run` で返すのと同じ `exec.ErrNotFound` を包んだエラーにし、上の `Error` の作り方も同じにする。
- `netGit` の一時のフォルダと `GIT_CEILING_DIRECTORIES` は今のまま (`os.MkdirTemp` は `TMPDIR` をプロセスから読む。proposal の「やらないこと」)。
- テスト用の `RedirectForTests`・`RedirectRepoForTests` は変えない。`localRemotes` は段 2 で消す (design-tests.md 3 章)。

## 3.2 ほかの子プロセス

| 子 | 場所 | 環境 | 場所の引き方 |
|---|---|---|---|
| ghq・git (root) | `internal/ghq/root.go` `runIn` | `env(e)` (今の `strippedEnv`) に差し替え。段 2b で `gitrepo.Environ(e, gitrepo.Ghq)` | `lookPath(e, "ghq")`・`env.Command` |
| gh | `internal/github/gh.go` `execRun` | `e.Environ()` (今と同じく全部) | `env.Command` |
| エージェント | `internal/agentask/command_unix.go` `Ask` | `env(e.Environ(), dir)` (`dropEnv` そのまま) に差し替え | `env.Command` (区切りのある名前は相対のまま、design.md 1.1) |
| ブラウザ | `internal/browser/browser.go` `start` | `e.Environ()` | `env.Command` (`open` / `xdg-open`) |
| エディター | `cmd/yugao/tui.go` `editorRunner` | `e.Environ()` | `env.Command` (返った `*exec.Cmd` を `tea.ExecProcess` に) |
| git (テスト) | `gitfixture`・`testguard` | 今のまま (テストを支えるパッケージは表の例外) | 今のまま |

- `ghq get` (ghq-anywhere の段 6、`internal/ghq/get.go`) は、この変更の段 1 のあとなら初めから `e` で書く。先に入ったら、段 1 で同じ形に直す。

## 3.3 守りを壊さないこと

- 段 1・2 では、絞り込みの関数 (`keep`・`droppedEnv`・`dropEnv`・`hasCredentialURL`) は名前も中身も変えない。入れるものが `os.Environ()` から `e.Environ()` に変わるだけ。git の分 (`keep`・`droppedEnv`、ghq の `keep`) は段 2b で 3.4 の 1 つにまとめる。`agentask` の `dropEnv`・`hasCredentialURL` は目的が違う (エージェントに資格情報を渡さない) ので、まとめずに残す。
- 今のこれらのテスト (`t.Setenv("GIT_DIR", …)` や `t.Setenv(k, "secretvalue")` のもの) は、段 1・2 では `env.OS()` を渡して今のまま通す。加えて、`env.Map` で同じ値を渡すテストを 1 つずつ足す (渡された `Env` から本当に読み、プロセスの環境を読んでいないことを確かめる。直す前のコードでは落ちる)。
- `testguard` は変えない。`env.OS()` を渡すテスト (3 つのパッケージの外) は、今までどおりプロセスの環境が一時のフォルダを向いていることに守られる。`xdg` の `guard` は、テストの中で本物のフォルダを返さない守りとして、`Env` が何であっても動く。
- `LookPath` が相対の `PATH` の要素で止まること、区切りのある名前を絶対にしないこと (design.md 1.1) は、リポジトリの中の `./git`・`bin/agent` を動かさないための守り。テストで確かめる (design-tests.md 7 章)。

## 3.4 git の環境の決まり (段 2b)

今、git に渡す環境の絞り込みが 3 つあり、外す変数が違う。

| 今の場所 | 使う所 | 外す | 外さない (ほかでは外す) |
|---|---|---|---|
| `gitrepo/gitrepo.go:47` `strippedEnv`・`env()` | 読むだけの git (`run`・`exec1`) | 場所の 7 つ・`GIT_CONFIG_PARAMETERS`/`COUNT`/`KEY_*`/`VALUE_*`・`GIT_EXTERNAL_DIFF`・`GIT_PAGER`・`GIT_EDITOR`・`GIT_SSH`・`GIT_SSH_COMMAND`・`GIT_ASKPASS` | `GIT_EXEC_PATH`・`GIT_CONFIG`・`GIT_TRACE*`・`GIT_PROTOCOL_FROM_USER` |
| `gitrepo/push.go:403` `droppedEnv`・`netEnv()` (と `fastforward.go:419`) | push・ls-remote・remote の設定・fast-forward の fetch | 場所の 7 つ・設定の 4 つ・`GIT_EXEC_PATH`・`GIT_CONFIG`・`GIT_TRACE*`・`GIT_PROTOCOL_FROM_USER`・`GIT_EDITOR`・`GIT_PAGER`・自分で入れるもの (`GIT_ALLOW_PROTOCOL`・`GIT_TERMINAL_PROMPT`・`LC_ALL`・`LANGUAGE`・`SSH_ASKPASS_REQUIRE`) | `GIT_EXTERNAL_DIFF`・`GIT_SSH`・`GIT_SSH_COMMAND`・`GIT_ASKPASS` |
| `ghq/root.go:35` `strippedEnv`・`env()` | `ghq root --all`・`git config --global ghq.root` | 場所の 7 つ・設定の 4 つ | `GIT_EXEC_PATH`・`GIT_CONFIG`・`GIT_TRACE*`・`GIT_EXTERNAL_DIFF`・`GIT_PAGER`・`GIT_EDITOR`・`GIT_SSH*`・`GIT_ASKPASS`・`GIT_PROTOCOL_FROM_USER` |

これを `internal/gitrepo/environ.go` (新しいファイル) の 1 つの決まりにする。

- **git を作る所は 1 つ**: `gitCmd(ctx, e, p Policy, extra []string, args ...string) (*exec.Cmd, error)` が `env.Command(ctx, e, "git", …)` と `c.Env = Environ(e, p, extra...)` をまとめて行う。`exec1` は `environ` の代わりに `(p, extra)` を受け、`netGit`・`ffRun.cmd` も `gitCmd` を通す。`ghq` の `runIn` は `ghq` と `git` を動かすので、`env.Command` のあと `c.Env = gitrepo.Environ(e, gitrepo.Ghq)` を入れる。

```go
type Policy int
const (
    Read Policy = iota // 読むだけの git
    Net                // ネットに出る git (push・ls-remote・fetch)
    Ghq                // ghq root と git config --global ghq.root
)

// Environ は e.Environ() から dropped (と、p が自分で入れる名前) を外し、p の足すものと extra を後ろに足す。
// 同じ名前は後のものが勝つ。
func Environ(e env.Env, p Policy, extra ...string) []string
```

- **外す変数の表 `dropped`** (どの Policy でも外す。ここ 1 か所だけ):
  - 別のリポジトリ・作業ツリー・index・object を指す: `GIT_DIR`・`GIT_COMMON_DIR`・`GIT_WORK_TREE`・`GIT_NAMESPACE`・`GIT_OBJECT_DIRECTORY`・`GIT_ALTERNATE_OBJECT_DIRECTORIES`・`GIT_INDEX_FILE`・`GIT_IMPLICIT_WORK_TREE`
  - 別の履歴を見せる・差分の形を変える (段 2b のレビューで足した): `GIT_GRAFT_FILE`・`GIT_SHALLOW_FILE` (git の `local_repo_env`)・`GIT_DIFF_OPTS` (差分の `--unified=3` に勝つ)
  - 設定を足す: `GIT_CONFIG`・`GIT_CONFIG_PARAMETERS`・`GIT_CONFIG_COUNT`、頭が `GIT_CONFIG_KEY_`・`GIT_CONFIG_VALUE_` のもの
  - 別のプログラムを動かす: `GIT_EXEC_PATH`・`GIT_EXTERNAL_DIFF`・`GIT_PAGER`・`GIT_EDITOR`
  - ファイルに書く: 頭が `GIT_TRACE` のもの
  - 使える protocol を変える: `GIT_PROTOCOL_FROM_USER`
- **`Net` だけが残すもの `netKeeps`**: `GIT_SSH`・`GIT_SSH_COMMAND`・`GIT_ASKPASS` (ssh の鍵や https の資格情報を利用者の設定で使うため。今の push と同じ)。`Read`・`Ghq` では外す。
- **Policy が足すもの** (今と同じ値・同じ並び。足す名前は、元の環境から先に外す):
  - `Read`: `GIT_TERMINAL_PROMPT=0`・`GIT_OPTIONAL_LOCKS=0`・`GIT_NO_LAZY_FETCH=1`・`GIT_ALLOW_PROTOCOL=none`
  - `Net`: `GIT_TERMINAL_PROMPT=0`・`GIT_ALLOW_PROTOCOL=https:ssh` (テストの付け替えのときは `:file` を足す。今と同じ)・`LC_ALL=C`・`SSH_ASKPASS_REQUIRE=never`。`LC_ALL=C` より強い `LANGUAGE` も外す
  - `Ghq`: `GIT_TERMINAL_PROMPT=0`
  - 呼ぶ所ごとの値は `extra` で渡す: `runC` (`gitrepo.go:114`、`Locate` が git のエラーの文を英語で見分ける) の `LC_ALL=C`・`LANGUAGE=`、`fastforward.go:419` の `GIT_CEILING_DIRECTORIES`・`GIT_NO_LAZY_FETCH=1`・`GIT_OPTIONAL_LOCKS=0`・`GIT_WORK_TREE`・`GIT_ALLOW_PROTOCOL=none` (この並び)、`netGit` の `GIT_CEILING_DIRECTORIES`。
  - テストの付け替えの `:file`: 今は `redirecting()` (`publish.go:175`) が、どのテストの付け替えでも 1 つあれば true になり、プロセス全体の `netEnv` (`push.go:421`) と `checkRemoteAliases` (`push.go:214`) を変える。並列のテストで互いに効かないように、`redirecting(dir)` (URL の付け替え `RedirectForTests` があるか、`dir` の本当のパスに `RedirectRepoForTests` があるか) にし、`netGit`・`ffRun` が true のときだけ `GIT_ALLOW_PROTOCOL=https:ssh:file` を `extra` で渡す。`Environ` は `e`・`p`・`extra` だけで決まる (パッケージの状態を読まない)。`RedirectForTests` を呼ぶテストは今までどおり直列 (design.md 6 章の 4)。
- 置き換え: `gitrepo` の `env()`・`keep`・`strippedEnv`・`netEnv()`・`droppedEnv` と、`ghq` の `env()`・`keep`・`strippedEnv` を消す。`ghq` は `gitrepo.Environ(e, gitrepo.Ghq)` を使う (`archtest` の `adapterImports` に `"internal/ghq": {"internal/gitrepo"}` を 1 行足す。新しいパッケージは作らない)。ghq-anywhere の `ghq get` は、この決まりの `dropped` を外す形にそろえるが、どの Policy にするか (端末で資格情報を入れられるよう足すものを持たない Policy を足すか) は ghq-anywhere の段 6 で決める (ghq-anywhere の design-github.md 4 章は「決めた変数を外すだけで、ほかは利用者のまま」としているので、`Net` をそのまま使うと決まりとぶつかる)。
- 振る舞いの変わり方 (狭くなるだけ): どの Policy でも `GIT_IMPLICIT_WORK_TREE`・`GIT_GRAFT_FILE`・`GIT_SHALLOW_FILE`・`GIT_DIFF_OPTS` を新たに外す。`Read` で `GIT_EXEC_PATH`・`GIT_CONFIG`・`GIT_TRACE*`・`GIT_PROTOCOL_FROM_USER` を新たに外す。`Net` で `GIT_EXTERNAL_DIFF` を新たに外す (push・ls-remote・fetch は diff を出さないので影響はない)。`Ghq` で `GIT_EXEC_PATH`・`GIT_CONFIG`・`GIT_TRACE*`・`GIT_EXTERNAL_DIFF`・`GIT_PAGER`・`GIT_EDITOR`・`GIT_SSH`・`GIT_SSH_COMMAND`・`GIT_ASKPASS`・`GIT_PROTOCOL_FROM_USER` を新たに外す (`ghq root` と `git config` はネットに出ない)。足すものは変えない。段 2b の PR の本文にこの一覧を書く。
- 確かめ方:
  - `gitrepo` の表のテスト: Policy ごとに、`dropped` と `netKeeps` のすべて (頭で決まるものは `GIT_TRACE_PACKET`・`GIT_CONFIG_KEY_0` のような例) と足すものの名前に値を入れた `env.Map` を渡し、`dropped` が無いこと、`netKeeps` が `Net` だけに残ること、足すものが最後にあること、関係のない変数 (`HOME`・`PATH`) が残ること。テストは、外さなければならない最小の組 (今の 3 つの和) を自分でも書き写して持ち、表から消すと落ちる。
  - `archtest` (design.md 6 章の 5): (a) 本番のコードで `"GIT_` で始まる文字列を書いてよいのは `internal/gitrepo/environ.go` と、呼ぶ所ごとの値を書く `gitrepo.go`・`fastforward.go`・`push.go` だけ。(b) `internal/gitrepo` の中で `env.Command` を呼んでよいのは `gitCmd` だけ、`internal/ghq` の中では `runIn` だけ。(c) `e.Environ()` (`Env` の `Environ` メソッド) を `internal/gitrepo`・`internal/ghq` で呼んでよいのは `environ.go` の `Environ` だけ。(b) と `runIn` の中に `gitrepo.Environ` の呼び出しがあることで、差し替え忘れ (`env.Command` が入れる全部の環境が子に行く) を捕まえる。
  - 表のテストに `runC` の回 (`LC_ALL=C`・`LANGUAGE=` が最後にある) と、`redirecting(dir)` が別のリポジトリの付け替えで true にならない回を足す。
- わざと外さない `GIT_*` (記録のため。狭くするかは別の Issue): `GIT_CONFIG_GLOBAL`・`GIT_CONFIG_SYSTEM`・`GIT_CONFIG_NOSYSTEM` (`gitfixture`・`testenv` が使う)、`GIT_SSL_*`・`GIT_HTTP_*`、`GIT_*_PATHSPEC`、`GIT_REPLACE_REF_BASE`・`GIT_NO_REPLACE_OBJECTS` (のちに、どの Policy も `GIT_NO_REPLACE_OBJECTS=1` と存在しえない `GIT_GRAFT_FILE` を足す決まりに変えた。ADR 0100 の「結果」の sbx の項)、`GIT_ATTR_SOURCE`、`GIT_SEQUENCE_EDITOR` (yugao は rebase をしない)、`GIT_PROXY_COMMAND` (この 2 つと git の自分のテスト用の `GIT_TEST_*` は、のちに #128 で外した)。
- セキュリティ: 段 2b のレビューには、セキュリティの観点 (外し漏れ・`Net` が残すもの) を入れる。
