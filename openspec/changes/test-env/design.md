# 設計: 環境を外から渡して、テストを並列に走らせる (#121)

本番の振る舞いは変えない。変えるのは、環境を「どこから読むか」と、テストの分け方だけ。

## 0. 方針

1. **環境を読むのは `internal/env` だけ**。ほかのパッケージは、渡された `env.Env` から読む。`env.OS()` (プロセスの環境) を作るのは入り口だけ (2 章)。例外 (テストごとに変えないもので、今のまま): `os.TempDir` (`TMPDIR`)・`os.Getwd` (`PWD`)、`net/http` のプロキシ (`internal/github/client.go:145`、プロセスで 1 回読む)、termenv・lipgloss (`TERM`・`NO_COLOR` など)、`xdg` の `user.Current`。
2. **context に入れない**。引数か、構造体の項目で渡す。
3. **子プロセスの環境とコマンドの場所も、渡された `Env` から**。今の絞り込みは、元が `os.Environ()` から `e.Environ()` に変わるだけで、同じ関数を通す。
4. **本番は `env.OS()` を渡すので、振る舞いは今と同じ**。テストだけが `env.Map` を渡す。
5. **段ごとに、まず仕組みと本番のコード (テストは `env.OS()` を渡して今のまま動く)、次にパッケージごとにテストを移して `t.Parallel` を付ける**。

## 1. `internal/env` (新)

```go
package env

// Env は環境変数の読み口。
type Env interface {
	Lookup(name string) (string, bool)
	Environ() []string // "K=V" の並び。子プロセスの cmd.Env の元
}

func OS() Env                        // os.LookupEnv と os.Environ。呼ぶたびにプロセスの今の値を読む (写さない)
func Map(m map[string]string) Env    // m を写して持つ (あとから m を変えても変わらない)
func Get(e Env, name string) string  // 無ければ ""
func Home(e Env) (string, error)     // os.UserHomeDir と同じ決まりで e から (unix は HOME、windows は USERPROFILE)
func LookPath(e Env, name string) (string, error) // 1.1
func Getter(e Env) func(string) string // i18n.Detect に渡す形

// Command は exec.CommandContext の代わり。LookPath(e, name) で引き、c.Env = e.Environ() を入れて返す。
// 環境を絞る呼び出し側 (gitrepo・ghq・agentask) は、返った c.Env を絞ったものに差し替える。
func Command(ctx context.Context, e Env, name string, args ...string) (*exec.Cmd, error)
```

- `Lookup` だけでは子プロセスの環境を組めないので `Environ` も持つ (9 章の 1)。
- `OS()` が写さないのは、段 1・2 で `env.OS()` を渡すテストが、後から呼ぶ `t.Setenv` を今のまま読めるようにするため。
- 子プロセスは必ず `env.Command` で作る (6 章の 2)。`cmd.Env` の入れ忘れ (`nil` だとプロセスの環境が子に行く) と、プロセスの `PATH` での引き直しを、作る所を 1 つにして防ぐ。
- 層は `common` (標準ライブラリだけ)。`archtest` の表で、`common` のうち `internal/xdg` は `internal/env` を import してよい、とする。`testsupport` の層の `testenv` も同じ (7 章)。
- `testguard` を入れる。

### 1.1 `LookPath`

`exec.LookPath` はプロセスの `PATH` しか見ないので、同じ決まりを `e` の `PATH` で行う。

- 名前に区切り (`/`、windows は `\` も) があれば、そのパスを確かめるだけで、**そのまま返す** (相対なら相対のまま)。`exec` は相対のパスを `cmd.Dir` から読むので、`agentask` (`cmd.Dir` は空の一時のフォルダ) の `bin/agent` は今と同じく起動したフォルダのものを動かさない。絶対にしない。
- `PATH` を `filepath.SplitList` で分けて順に探す。空の要素と相対の要素で見つかったら、`exec.LookPath` と同じく `exec.ErrDot` を包んだエラーで止める (カレントフォルダのものを動かさない。飛ばして先を探すこともしない)。
- unix: 普通のファイルで、実行の権限があるもの。windows: `e` の `PATHEXT` (無ければ `.com;.exe;.bat;.cmd`) の拡張子を足して探す。
- 見つからなければ `exec.ErrNotFound` を包んだエラー (今の呼び出し側の `errors.Is` がそのまま効く)。
- `PATH` の (絶対の) 要素で見つけたものは、その絶対パスを返す。

## 2. `Env` をどこで作り、どう渡すか

| 場所 | 渡し方 |
|---|---|
| `cmd/yugao` | `main` で `e := env.OS()` を 1 回だけ作る。`newRoot(out, errOut)` → `newRootEnv(out, errOut, e)` (今の `getenv` の引数を `Env` に)。コマンドを作る関数に `e` を渡し、`wire` には `wire.WithEnv(e)` を付ける。`decideLang(e)` は `config.Load(e)` と `i18n.Detect(env.Getter(e), …)` |
| `internal/wire` | `options.env` (`WithEnv(e)`)。今 `wire.go`・`status.go`・`cross.go` などで `var o options` から組んでいる所を `newOptions(opts)` 1 つにまとめ、`WithEnv` が無ければそこで `env.OS()`。`Open`・`OpenMCP`・`OpenStatus`・`OpenCross`・`OpenWeb`・`OpenApproval` と、`CrossServices` の `OpenPlanned`・`OpenMine` などは `options.env` から下へ渡す。`OpenApproval(ctx, dir)` には `opts ...Option` を足す |
| `internal/xdg` | 関数の引数: `ConfigDir(e)`・`StateDir(e)`・`DataDir(e)`・`CacheDir(e)`・`ConfigFile(e)`・`OwnDirs(e)` と `*Home(e)`。テストの中の守り (`guard`・`userDirs`) は今のまま、プロセスの本物の環境を読む (`env.OS()`。ここは表の例外) |
| `internal/config` | `Load(e)`・`ConfigDir(e)` など、`xdg` に合わせて引数 |
| `internal/settings` | `AgentConfig.ExpandedCommand(home)`・`ExpandedExchangeDir(home)`: ホームを引数で受ける (`settings` は型の層なので `env` を import しない) |
| `internal/workspace` | `NewRegistry(dir, home)` (`Registry` が `home` を持ち `isHome` に使う)。`ValidEntryWorktrees(s, home)`、`RepoWorktrees(dir, place, home, configDir)` (`xdg.ConfigDir()` を呼ばずに受ける) |
| `internal/privfile` | `OpenDirAs(dir, own, called, home)`: ホームの下・`~/Library` の検査に使う |
| `internal/ghq` | `Roots(ctx, e)`。`lookPath` の変数は `func(env.Env, string)` に。`runIn` の `c.Env = env(e)` (今の `strippedEnv` を通す)。`GHQ_ROOT` とホームも `e` から |
| `internal/gitrepo` | 3 章 |
| `internal/github` | `GHToken(ctx, e)` (`gh auth token` を動かす)。`runner` と `execRun` に `e`。`execRun` は `env.Command(ctx, e, "gh", …)` (今は `cmd.Env` が `nil` でプロセスの環境をそのまま渡している。`e.Environ()` で同じものになる) |
| `internal/ghsync` | `Env` を持たない。既定の `ghClient` (`sender.go:60`、`Sender` と `importer.go:52` の `Importer` が使う) を消し、client が無ければエラーを返す。`wire` が `WithClient(func(ctx) { github.GHToken(ctx, o.env) … })` を `Sender` と `Importer` の両方に必ず渡す (今の `options.client` があればそちら) |
| `internal/browser` | `Open(e, url)`・`OpenLoopback(e, url)`。`start` の変数は `func(env.Env, string) error`。`DISPLAY`・`WAYLAND_DISPLAY` と `open`・`xdg-open` の場所を `e` から。`cmd.Env = e.Environ()` |
| `internal/agentask` | `NewCommand(argv, timeout, e)` (`command` が `e` を持つ。unix 以外の `command_other.go` も同じ形)。`env.LookPath(e, name)`、`cmd.Env = env(e.Environ(), dir)` (今の `dropEnv`・`hasCredentialURL`・`PWD` の扱いはそのまま) |
| `internal/tui` | `CrossOptions.Home` を必ず渡す。`cross.go` の `os.UserHomeDir()` の代わりの読みを消す (空ならホームなしとして扱う)。`Options.OpenURL`・`WebKeys` の `OpenURL` の既定 (`browser.Open`・`OpenLoopback`、`tui.go:191`・`webkeys.go:137`) をやめ、`cmd/yugao` が `e` を閉じ込めた関数を渡す (`nil` なら開かずに、開けないと出す)。`tui` は `browser` を import しなくなり、環境を読まない |
| `cmd/yugao/web.go` | `openLoopback` は `func(u string) error { return browser.OpenLoopback(e, u) }` |
| `cmd/yugao/tui.go` | `runCross` の `Home: env.Home(e)`、`homeShort(p, home)`、`editorCommand(configured, e)` (`VISUAL`・`EDITOR` を `e` から)、`editorRunner(configured, e)` は `env.LookPath(e, args[0])` の絶対パスと `cmd.Env = e.Environ()` で `tea.ExecProcess` |

- 環境を持つ構造体の項目にするのは、長く生きて何度も子プロセスを動かすもの (`gitrepo.Repo`・`agentask` の `command`・`ghsync`)。一度読むだけのもの (`xdg`・`config`・`ghq.Roots`・`browser`) は関数の引数。
- `wire` は `cmd/yugao` から必ず `WithEnv` を受ける。既定の `env.OS()` は、`WithEnv` を付けないテストと、`cmd/yugao` の外から呼ばれる場合の守り。

## 3. 子プロセス

### 3.1 `internal/gitrepo`

- `Repo` に `env env.Env` を足す。`Open(ctx, e, dir)`。`Locate(ctx, e, dir)`・`TopLevel(ctx, e, dir)`・`WorkTreeSetting(ctx, e, gitDir)`・`RepoName(ctx, e, dir)` と、中の `PushURL`・`LsRemote`・`Push`・`SetUpstream` も `e` を受ける (`Repo` のメソッドは `r.env` を渡す)。
- 中の関数: `run(ctx, e, dir, …)`・`runC`・`runWith`・`exec1`・`git(ctx, e, dir, …)`・`netGit(ctx, e, dir, …)`・`ffRun.cmd` (`ffRun` が `env` を持つ)。子は `env.Command(ctx, e, "git", …)` で作り、`c.Env` を下の絞ったものに差し替える。
- 環境の組み立て: `env()` → `gitEnv(e)` は `e.Environ()` から `keep` で絞り、今と同じ 4 つを足す。`netEnv()` → `netEnv(e)` も同じ `droppedEnv` と `GIT_TRACE*` の外し方。足す値 (`GIT_TERMINAL_PROMPT=0` など) と並びは変えない (同じ名前は後のものが勝つ、を保つ)。
- git の場所: 呼ぶたびに `env.Command` の中の `LookPath`。見つからないときは今の `exec.CommandContext` が `Run` で返すのと同じ `exec.ErrNotFound` を包んだエラーにし、上の `Error` の作り方も同じにする。
- `netGit` の一時のフォルダと `GIT_CEILING_DIRECTORIES` は今のまま (`os.MkdirTemp` は `TMPDIR` をプロセスから読む。proposal の「やらないこと」)。
- テスト用の `RedirectForTests`・`RedirectRepoForTests`・`localRemotes` は変えない (4 章で使い方だけ直す)。

### 3.2 ほかの子プロセス

| 子 | 場所 | 環境 | 場所の引き方 |
|---|---|---|---|
| ghq・git (root) | `internal/ghq/root.go` `runIn` | `env(e)` (今の `strippedEnv`) に差し替え | `lookPath(e, "ghq")`・`env.Command` |
| gh | `internal/github/gh.go` `execRun` | `e.Environ()` (今と同じく全部) | `env.Command` |
| エージェント | `internal/agentask/command_unix.go` `Ask` | `env(e.Environ(), dir)` (`dropEnv` そのまま) に差し替え | `env.Command` (区切りのある名前は相対のまま、1.1) |
| ブラウザ | `internal/browser/browser.go` `start` | `e.Environ()` | `env.Command` (`open` / `xdg-open`) |
| エディター | `cmd/yugao/tui.go` `editorRunner` | `e.Environ()` | `env.Command` (返った `*exec.Cmd` を `tea.ExecProcess` に) |
| git (テスト) | `gitfixture`・`testguard` | 今のまま (テストを支えるパッケージは表の例外) | 今のまま |

- `ghq get` (ghq-anywhere の段 6、`internal/ghq/get.go`) は、この変更の段 1 のあとなら初めから `e` で書く。先に入ったら、段 1 で同じ形に直す。

### 3.3 守りを壊さないこと

- 絞り込みの関数 (`keep`・`droppedEnv`・`dropEnv`・`hasCredentialURL`) は名前も中身も変えない。入れるものが `os.Environ()` から `e.Environ()` に変わるだけ。
- 今のこれらのテスト (`t.Setenv("GIT_DIR", …)` や `t.Setenv(k, "secretvalue")` のもの) は、段 1・2 では `env.OS()` を渡して今のまま通す。加えて、`env.Map` で同じ値を渡すテストを 1 つずつ足す (渡された `Env` から本当に読み、プロセスの環境を読んでいないことを確かめる。直す前のコードでは落ちる)。
- `testguard` は変えない。`env.OS()` を渡すテスト (3 つのパッケージの外) は、今までどおりプロセスの環境が一時のフォルダを向いていることに守られる。`xdg` の `guard` は、テストの中で本物のフォルダを返さない守りとして、`Env` が何であっても動く。
- `LookPath` が相対の `PATH` の要素で止まること、区切りのある名前を絶対にしないこと (1.1) は、リポジトリの中の `./git`・`bin/agent` を動かさないための守り。テストで確かめる (5 章)。

## 4. 環境の外でテスト同士が共有しているもの

design-tests.md にまとめた (共有しているものの表と分け方、wire の今の `serialTests` の 1 つずつの決め方)。要点: 環境と XDG の下のファイルは `testenv` で分ける。プロセスで 1 つのもの (`i18n.SetDefault`・`app.ApplyHookForTests`・`t.Chdir`) と時間・ロックに頼るものは直列に残し、archtest の表 (6 章の 4) にわけを書く。`gitrepo.RedirectForTests` は `RedirectRepoForTests` に替える。

## 5. 確かめ方

- 段ごとに、変えたパッケージで `go test -race -count=3 -shuffle=on ./internal/<pkg>` と、CI (4 vCPU) より詰まった `go test -race -count=3 -shuffle=on -cpu 2 ./internal/<pkg>`。並べ替えても、3 回続けても、CPU が少なくても落ちないこと。
- 段 1・2: 本番が `env.OS()` で今と同じに動くこと。`env.LookPath` のテスト (相対の要素・空の要素・実行できないファイル・`/` を含む名前・見つからない)、子の環境の絞り込みを `env.Map` で確かめるテスト (3.3)。`go test -race ./...` を段の PR の前に 1 回。
- 時間 (手元): 段の前と後で `go test -count=1 -json ./internal/<pkg> | jq -r 'select(.Action=="pass" and .Test==null) | "\(.Package) \(.Elapsed)"'`。`-race` ありとなしの両方。
- 見込み (段 3 の前): `/usr/bin/time -p go test -count=1 ./internal/tui` の `user+sys` と `real` の比を測る。比が 4 より十分大きくなければ、4 vCPU では並列にしても縮まない。その時はリーダーに相談する。
- 時間 (CI): 段の PR の CI と、段 1 の前の main の CI を比べる。CI の時間はぶれるので、前と後をそれぞれ 3 回 (`gh run rerun`) 回して中央値で比べる。`gh run view <run> --json jobs --jq '.jobs[] | select(.name|test("ubuntu")) | .steps[] | select(.name|test("go test")) | "\(.startedAt) \(.completedAt)"'` で段の時間、`gh run view <run> --log | grep -E 'ok\s+github.com/amasok/yugao/internal/(tui|wire|webui)'` でパッケージごとの時間。数字を PR の本文に書く。
- 終わり (段 6): CI のテストの段が 2 分 50 秒以下 (今の半分)。届かなければ、どのパッケージが残っているかを PR に書いてリーダーに相談する。CI の `-timeout 25m` は、macOS の週 1 回の数字を見て下げる (段 6 で決める)。

## 6. `internal/archtest`

`internal/archtest/env_test.go` (新)。本番のファイル (`_test.go` と `internal/testsupport`・`internal/testguard` を除く) を `go/ast` で読む。

1. `os.Getenv`・`os.LookupEnv`・`os.Environ`・`os.ExpandEnv`・`os.UserHomeDir`・`os.Setenv`・`os.Unsetenv`・`exec.LookPath` を呼ぶのは `internal/env` だけ。
2. `exec.Command`・`exec.CommandContext` を呼ぶのは `internal/env` だけ (ほかは `env.Command`)。
3. `env.OS()` を呼ぶのは表の場所だけ: `cmd/yugao/main.go` (`main`)、`internal/wire` (`newOptions`)、`internal/xdg` (テストの守り)。
4. 並列にしたパッケージの表 `parallelPackages` (段 3 で `internal/webui`、段 4 で `internal/wire`、段 5 で `internal/tui`)。その `_test.go` では `t.Setenv`・`os.Setenv`・`os.Chdir` を使わず、トップの `func TestX(t *testing.T)` は最初の文で `t.Parallel()` を呼ぶ。例外は表 `serialTests` (パッケージ・テストの名前・わけ。4 章の「直列に残す」もの)。`TestMain` とベンチは対象外。
   - 本体 (closure・`t.Run` の中を含む) が `i18n.SetDefault`・`withLang`・`app.ApplyHookForTests`・`gitrepo.RedirectForTests`・`t.Chdir` を呼ぶテストは、`serialTests` に入っていなければならない。表にあるテストは `t.Parallel()` を呼ばない。
   - fixture の helper の外から `wire.Open*` を呼ぶときは `wire.WithEnv` を付ける (付け忘れると既定の `env.OS()` を通して XDG を共有する)。`parallelPackages` のテストで、`wire.Open*` の呼び出しに `WithEnv` が無いものを断る。

段 1 で 1〜3 の表を作り、まだ移していない場所 (`internal/gitrepo`) は「段 2 で消す」の印つきで表に入れる。`internal/testsupport`・`internal/testguard` は 1・2 の対象外。段 2 の終わりで、1・2 の例外は `internal/env` だけになる。

## 7. テストの環境 (`internal/testsupport/testenv`、新)

```go
func Vars(tb testing.TB) map[string]string // テストごとの値。テストが足し引きしてから env.Map に
func New(tb testing.TB) env.Env            // env.Map(Vars(tb))
```

- `HOME`・`XDG_CONFIG_HOME`・`XDG_DATA_HOME`・`XDG_CACHE_HOME`・`XDG_STATE_HOME`: `tb.TempDir()` の下の別々のフォルダ (0700)。
- `PATH`・`TMPDIR`: プロセスのもの (git と偽のコマンドを見つけるため)。偽の `ghq`・`gh` を使うテストは `PATH` を自分で組む。
- `YUGAO_LANG=ja`、`gitfixture` の git の値 (`GIT_CONFIG_GLOBAL=/dev/null`・`GIT_CONFIG_NOSYSTEM=1`・書き手と時刻)。
- ほかは入れない (手元の `GH_TOKEN` などがテストに入らない)。
- 層は `testsupport`。`internal/env` を import してよい (表の例外)。`gitfixture` に値を取り出す `Vars()` を足し、`testenv` はそれを使う (同じ値を 2 か所に書かない)。

## 8. 段階 (1 段で 1 PR)

| 段 | 中身 | 主なファイル | 順 |
|---|---|---|---|
| 1 | `internal/env`・`testenv`。`gitrepo` 以外の本番の読み口を `Env` に。`wire.WithEnv`、`cmd/yugao` で 1 回作る。archtest の 1〜3 (gitrepo は例外の表) | `internal/env`・`xdg`・`config`・`settings`・`workspace`・`privfile`・`ghq`・`github/gh.go`・`ghsync`・`browser`・`agentask`・`wire`・`tui/cross.go`・`cmd/yugao`・`archtest` | ghq-anywhere の段 6 より前 |
| 2 | `gitrepo` を `Env` に。archtest の例外を消す | `internal/gitrepo/*.go`・`internal/wire` (呼び出し)・`archtest` | 段 1 のあと |
| 3 | `internal/webui` のテストを並列に。archtest の 4 | `internal/webui/*_test.go`・`archtest` | 段 2 のあと。ghq-anywhere と別のファイル |
| 4 | `internal/wire` のテストを並列に (`serialTests`・`workspaceMu`・`parallel(t)` を整理) | `internal/wire/*_test.go` | 段 3 のあと。ghq-anywhere の段 6・8 の wire のテストとは行が違うだけ |
| 5 | `internal/tui` の `cross*_test.go` 以外を並列に | `internal/tui/*_test.go` (cross を除く) | 段 3 のあと。ghq-anywhere の段 7・8 と別のファイル |
| 6 | `internal/tui` の `cross*_test.go` を並列に。CI の `-timeout` を見直し、時間を記録 | `internal/tui/cross*_test.go`・`.github/workflows/ci.yml` | ghq-anywhere の段 8 のあと |

- 段 1 は `cmd/yugao/tui.go`・`internal/wire` を触るが、直す行は ghq-anywhere の段 5〜8 と離れている。ghq-anywhere の段 6 (`internal/ghq/get.go`) より先に入れると、`get.go` を初めから `Env` で書ける。
- 段 4・5 のあとに ghq-anywhere で足すテストは、archtest の 4 で初めから `t.Parallel()` と `testenv` で書く。段 6 の前の `cross*_test.go` は `parallelPackages` の例外 (ファイルの名前で) にしておき、段 6 で外す。
- 文書: 段 1 で CLAUDE.md のパッケージの表に `internal/env` と `testenv` を足し、`xdg`・`gitrepo` の行に「環境は `Env` から」と書く。使う人向けの文書は変えない。

## 9. 決めること

選択肢のうち A がおすすめ。

1. **`Env` の形**: A `Lookup` と `Environ` の 2 つ (子の環境も同じものから組む) / B `Lookup` だけで、子の環境は別の引数で渡す (渡し忘れるとプロセスの環境が子に行く)。
2. **渡し方**: A `wire` は `Option` (`WithEnv`、無ければ `env.OS()`)、下のパッケージは引数か構造体の項目 (2 章の表) / B すべての関数の引数で必須 (`wire` の `Open*` の形も変わる)。
3. **テストの環境**: A 小さな map (`testenv`、`PATH` と一時のフォルダと git の値だけ) / B `os.Environ()` を写して上書き (手元の `GH_TOKEN` などがテストに入る)。
4. **並列の書き方**: A 各テストの頭に `t.Parallel()` を書き、archtest で確かめる / B 今の wire の `parallel(t)` (fixture の中で呼ぶ) を広げる (どのテストが並列か読みにくい)。
5. **プロセスで 1 つのもの** (`i18n.SetDefault`・sync のフック・`t.Chdir`): A 直列に残し、archtest の例外の表に書く / B 言語やフックも引数で渡すように本番を変える (この Issue の外に広がる)。
6. **段の順**: A 8 章のとおり (仕組み → gitrepo → webui → wire → tui の cross 以外 → tui の cross) / B 仕組みのあと tui から (速くなるのが早いが、ghq-anywhere の段 7・8 とぶつかる)。
