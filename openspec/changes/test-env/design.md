# 設計: 環境を外から渡して、テストを並列に走らせる (#121)

本番の振る舞いは変えない。変えるのは、環境を「どこから読むか」と、テストの分け方だけ。例外は段 2b (design-process.md 3.4) の git の環境の決まりで、子の git に渡す環境が今より狭くなる (外す変数が増えるだけ。足すものは変えない)。

## 0. 方針

1. **環境を読むのは `internal/env` だけ**。ほかのパッケージは、渡された `env.Env` から読む。`env.OS()` (プロセスの環境) を作るのは入り口だけ (2 章)。例外 (テストごとに変えないもので、今のまま): `os.TempDir` (`TMPDIR`)・`os.Getwd` (`PWD`)、`net/http` のプロキシ (`internal/github/client.go:145`、プロセスで 1 回読む)、termenv・lipgloss (`TERM`・`NO_COLOR` など)、`xdg` の `user.Current`。
2. **context に入れない**。引数か、構造体の項目で渡す。
3. **子プロセスの環境とコマンドの場所も、渡された `Env` から**。段 1・2 では、今の絞り込みは元が `os.Environ()` から `e.Environ()` に変わるだけで、同じ関数を通す。段 2b で git の絞り込み 3 つを 1 つの決まりにする (design-process.md 3.4)。
6. **テストが差し替えるプロセスで 1 つの状態 (パッケージの変数・言語の既定・フック) は、持ち主の構造体の項目か引数にする** (4 章)。新しい層・パッケージ・仕組み (偽の時計など) は足さない。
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
| `internal/wire` | `options.env` (`WithEnv(e)`)。今 `wire.go`・`status.go`・`cross.go` などで `var o options` から組んでいる所を `newOptions(opts)` 1 つにまとめ、`WithEnv` が無ければそこで `env.OS()`。ホームも `newOptions` で 1 回だけ決める (`o.home`、2.1)。`Open`・`OpenMCP`・`OpenStatus`・`OpenCross`・`OpenWeb`・`OpenApproval` と、`CrossServices` の `OpenPlanned`・`OpenMine` などは `options.env` から下へ渡す。`OpenApproval(ctx, dir)` には `opts ...Option` を足す |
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
| `cmd/yugao/tui.go` | `runCross` の `Home: cs.Home` (`wire` が決めたもの、2.1)、`homeShort(p, home)`、`editorCommand(configured, e)` (`VISUAL`・`EDITOR` を `e` から)、`editorRunner(configured, e)` は `env.LookPath(e, args[0])` の絶対パスと `cmd.Env = e.Environ()` で `tea.ExecProcess` |

- 環境を持つ構造体の項目にするのは、長く生きて何度も子プロセスを動かすもの (`gitrepo.Repo`・`agentask` の `command`・`ghsync`)。一度読むだけのもの (`xdg`・`config`・`ghq.Roots`・`browser`) は関数の引数。
- `wire` は `cmd/yugao` から必ず `WithEnv` を受ける。既定の `env.OS()` は、`WithEnv` を付けないテストと、`cmd/yugao` の外から呼ばれる場合の守り。

### 2.1 ホームを 1 回だけ決める

今は `home, _ := os.UserHomeDir()` でエラーを捨てて `""` を使う所が 6 つある: `internal/settings/settings.go:82,99`、`internal/wire/approval.go:61` (`RepoApproval`)、`internal/wire/wire.go:249` (`Publish.WithHome`)、`internal/tui/cross.go:195`、`cmd/yugao/tui.go:162`。どれも `""` を「ホームなし」として扱っている (設定の `~/` を広げない、`~` で縮めない)。

- `wire.newOptions` が `env.Home(o.env)` を 1 回だけ呼び、`o.home` に入れる。エラーのときは `""` (今と同じく「ホームなし」)。エラーを `""` にするのはここ 1 か所だけで、コメントにそう書く。
- 6 か所は `o.home` (か、そこから渡された値) を受ける: `settings` は引数 (`ExpandedCommand(home)`・`ExpandedExchangeDir(home)`)、`RepoApproval(repo, home)`、`Publish.WithHome(o.home)`、`CrossServices.Home` (新しい項目) を `cmd/yugao/tui.go` が `tui.CrossOptions.Home` に渡す。`tui/cross.go` は自分で読まない (`""` ならホームなし)。
- エラーを見て分けている所 (`workspace/registry.go:140`・`privfile/dir.go:61,96`・`xdg`・`ghq/root.go:90`) は、`home == ""` を今のエラーの枝に入れる (振る舞いは同じ)。`xdg`・`ghq` は `env.Home(e)` を自分で呼んでエラーを見る (今のまま)。
- テスト: `HOME` の無い `env.Map` を `wire.WithEnv` に渡すと、6 か所すべてが「ホームなし」で動くこと (プロセスの `HOME` があっても読まない)。

## 3. 子プロセス

design-process.md にまとめた (3.1 `gitrepo`、3.2 ほかの子プロセス、3.3 守りを壊さないこと、3.4 git の環境の決まり)。

## 4. 環境の外でテスト同士が共有しているもの

design-tests.md にまとめた (共有しているものの表と分け方、wire の今の `serialTests` の 1 つずつの決め方)。要点: 環境と XDG の下のファイルは `testenv` で分ける。`t.Chdir` と時間・ロックに頼るものは直列に残し、archtest の表 (6 章の 4) にわけを書く。`gitrepo.RedirectForTests` は `RedirectRepoForTests` に替える。パッケージの変数・言語の既定・sync のフック・`gitfixture.Env` は design-tests.md 3〜6 章。

## 5. 確かめ方

- 段ごとに、変えたパッケージで `go test -race -count=3 -shuffle=on ./internal/<pkg>` と、CI (4 vCPU) より詰まった `go test -race -count=3 -shuffle=on -cpu 2 ./internal/<pkg>`。並べ替えても、3 回続けても、CPU が少なくても落ちないこと。
- 段 1・2: 本番が `env.OS()` で今と同じに動くこと。`env.LookPath` のテスト (相対の要素・空の要素・実行できないファイル・`/` を含む名前・見つからない)、子の環境の絞り込みを `env.Map` で確かめるテスト (design-process.md 3.3)。`go test -race ./...` を段の PR の前に 1 回。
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
   - 本体 (closure・`t.Run` の中を含む) が `i18n.SetDefaultForTests`・`gitrepo.RedirectForTests`・`t.Chdir` を呼ぶテストは、`serialTests` に入っていなければならない。表にあるテストは `t.Parallel()` を呼ばない。`withLang` という名前の関数を `_test.go` で作ることを断る (design-tests.md 4 章)。
   - fixture の helper の外から `wire.Open*` を呼ぶときは `wire.WithEnv` を付ける (付け忘れると既定の `env.OS()` を通して XDG を共有する)。`parallelPackages` のテストで、`wire.Open*` の呼び出しに `WithEnv` が無いものを断る。

5. git の環境 (段 2b、design-process.md 3.4): `"GIT_` で始まる文字列を書いてよいファイルの表と、`internal/gitrepo`・`internal/ghq` の `*exec.Cmd` の `Env` に入れる値が `Environ(…)` の呼び出しであること。
6. パッケージの変数の表 `packageVars` (段 3、design-tests.md 3 章)。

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
| 1 | `internal/env`・`testenv`。`gitrepo` 以外の本番の読み口を `Env` に。`wire.WithEnv`、`cmd/yugao` で 1 回作る。ホームを `wire` で 1 回決める (2.1)。`ghq.lookPath`・`rootTimeout`・`github.runGH`・`browser.start` を消す (design-tests.md 3 章)。archtest の 1〜3 (gitrepo は例外の表) | `internal/env`・`xdg`・`config`・`settings`・`workspace`・`privfile`・`ghq`・`github/gh.go`・`ghsync`・`browser`・`agentask`・`wire`・`tui/cross.go`・`cmd/yugao`・`archtest` | ghq-anywhere の段 6 より前 |
| 2 | `gitrepo` を `Env` に。`localRemotes` を消す (design-tests.md 3 章)。archtest の例外を消す | `internal/gitrepo/*.go`・`internal/wire` (呼び出し)・`archtest` | 段 1 のあと |
| 2b | git の環境の決まりを 1 つに (design-process.md 3.4)。`gitrepo` の `env`・`netEnv` と `ghq` の `env` を `gitrepo.Environ` に。archtest の 5。セキュリティのレビューを入れる | `internal/gitrepo/environ.go` (新)・`gitrepo.go`・`push.go`・`fastforward.go`・`internal/ghq/root.go`・`archtest` | 段 2 のあと。ghq-anywhere の `ghq get` より前なら、`get.go` は初めから `Net` で書く |
| 3 | テストの道具: `i18n.SetDefaultForTests` で 14 の `withLang` を替える (design-tests.md 4 章)、`gitfixture` を使うパッケージの `TestMain` で `ProcessEnv` (design-tests.md 6 章)、archtest の 6 (`packageVars`)。`internal/webui` のテストを並列に。archtest の 4 | `internal/i18n`・14 のパッケージの `*_test.go` (`withLang` と `TestMain` だけ)・`internal/testsupport/gitfixture`・`internal/webui/*_test.go`・`archtest` | 段 2b のあと。ghq-anywhere と別のファイル |
| 4 | `internal/wire` のテストを並列に (`serialTests`・`workspaceMu`・`parallel(t)` を整理)。sync のフックを `Sync` の項目に (design-tests.md 5 章) | `internal/app/sync.go`・`internal/wire/*.go`・`internal/wire/*_test.go` | 段 3 のあと。ghq-anywhere の段 6・8 の wire のテストとは行が違うだけ |
| 5 | `internal/tui` の `cross*_test.go` 以外を並列に | `internal/tui/*_test.go` (cross を除く) | 段 3 のあと。ghq-anywhere の段 7・8 と別のファイル |
| 6 | `internal/tui` の `cross*_test.go` を並列に。CI の `-timeout` を見直し、時間を記録 | `internal/tui/cross*_test.go`・`.github/workflows/ci.yml` | ghq-anywhere の段 8 のあと |
| 7 | (9 章の 12 が A のとき) 3 つのパッケージの外のパッケージの変数を項目に (design-tests.md 3 章)、`app` の待つ長さを項目に、それらのパッケージのうち時間のかかるものを並列に | `internal/app`・`approvalkey`・`workspace`・`store`・`privfile` とその `*_test.go`・`archtest` | 段 6 のあと |

- 段 1 は `cmd/yugao/tui.go`・`internal/wire` を触るが、直す行は ghq-anywhere の段 5〜8 と離れている。ghq-anywhere の段 6 (`internal/ghq/get.go`) より先に入れると、`get.go` を初めから `Env` で書ける。
- 段 2b は本番の振る舞いが変わる (狭くなる) ただ 1 つの段なので、段 2 と分けて 1 つの PR にする。
- 段 3 は 14 のパッケージのテストを触るが、`withLang` の中身と `TestMain` の 1 行だけで、ほかの段と行がぶつからない。
- 段 4・5 のあとに ghq-anywhere で足すテストは、archtest の 4 で初めから `t.Parallel()` と `testenv` で書く。段 6 の前の `cross*_test.go` は `parallelPackages` の例外 (ファイルの名前で) にしておき、段 6 で外す。
- 文書: 段 1 で CLAUDE.md のパッケージの表に `internal/env` と `testenv` を足し、`xdg`・`gitrepo` の行に「環境は `Env` から」と書く。段 2b で `gitrepo` の行に「git の環境は `Environ` の 1 か所」と書く。使う人向けの文書は変えない。

## 9. 決めること

1〜6 は決めた (2026-12-11、すべて A)。7 以降は、C4・C5 (全体の見直しの報告) を足したことで新しく決めること。選択肢のうち A がおすすめ。

1. **`Env` の形**: 決めた: A (`Lookup` と `Environ` の 2 つ)。
2. **渡し方**: 決めた: A (`wire` は `WithEnv`、下は引数か構造体の項目)。
3. **テストの環境**: 決めた: A (小さな map の `testenv`)。
4. **並列の書き方**: 決めた: A (各テストの頭に `t.Parallel()`、archtest で確かめる)。
5. **プロセスで 1 つのもの**: 決めた: A (直列に残し、archtest の例外の表に書く)。ただし 7・8 で、sync のフックと言語の扱いを決め直す。`t.Chdir` は A のまま直列。
6. **段の順**: 決めた: A (仕組み → gitrepo → webui → wire → tui の cross 以外 → tui の cross)。段 2b・7 はこの順の間とあとに足すだけで、順は変えない (13)。
7. **sync のフック** (5 の A を変える): A `Sync` の項目にして並列にする (design-tests.md 5 章。本番の `ApplyHookForTests` が消え、直列のテストが 2 つ減る) / B 5 の A のとおり、プロセスで 1 つのまま直列に残す。
8. **言語の既定** (5 の A を広げる): A 本番の 272 か所はそのまま。テストは `i18n.SetDefaultForTests` 1 つにまとめ (14 の写しを消す)、エラーだけを見るテストは `i18n.Message(i18n.En, err)` で比べて並列に、ほかは直列 (design-tests.md 4 章) / B 言語をユースケースの項目 (`wire` の Option) で渡し、`Default()` を読むのを `Error()` だけにする (15 のパッケージ・約 66 ファイルの本番が変わる。この Issue の外に広がる)。
9. **待つ時間** (C4 の時計。12 が A のとき段 7 で効く): A 待つ長さを構造体の項目にし、テストは短い値を入れる。タイマーは本物のまま (design-tests.md 3 章) / B `Clock` に `After`・`NewTicker` を足し、偽の時計で進める (新しい仕組みが要り、待つ所すべてを書き直す)。
10. **git の環境をまとめるときの中身** (C5): A 1 つの表にまとめ、外す変数をそろえる (design-process.md 3.4。`Read`・`Ghq` は外すものが増える。`Net` は ssh と askpass の 3 つだけ残す) / B 置き場所だけ 1 つにして、今の 3 通りの外す変数をそのまま残す (振る舞いは変わらないが、ずれも残る)。
11. **git の環境の決まりの置き場所**: A `gitrepo.Environ` (git を知っているパッケージ)。`ghq` が `gitrepo` を import する (archtest の `adapterImports` に 1 行) / B `internal/env` に `GitEnviron` を置く (`common` の層に git の知識が入る)。
12. **3 つのパッケージの外のパッケージの変数** (`writeKey`・`currentUID`・`statPath`・`lstatPath`・`openHook`・`stillHook`・`worktreesBudget`・`betweenLookAndOpen`、`app` の `waitPoll`・`plannedRepoWait`): A 段 7 で項目か引数に替え、テストの時間を測って長いパッケージを並列にする / B 替えずに残し、段 3 の `packageVars` の表 (わけつき) に入れて、新しく増やすことだけを断る。段 7 は作らない (これらは失敗を差し込むための口で、守りのコードの形を広げるほどの効き目が見えない。並列は要るとき別の Issue)。**B をすすめる** (この項だけ B)。
13. **段の分け方**: A 段 2b (git の環境) を段 2 と分けて 1 つの PR にし、テストの道具 (`SetDefaultForTests`・`ProcessEnv`) は段 3 に入れる (8 章) / B 段 2 に git の環境を入れ、テストの道具も段 2 に入れる (段 2 が大きくなり、振る舞いの変わる所が埋もれる)。
14. **ホームのエラー** (C15): A `wire.newOptions` で 1 回だけ決め、エラーは今と同じく「ホームなし」(2.1) / B ホームが分からなければ起動を止める (今は起動できる環境で止まるようになる)。
