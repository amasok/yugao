# タスク

設計のレビューと、利用者の確認 (`APPROVED`) のあとに実装する。1 段で 1 PR。本番の振る舞い・設定・store の形は変えない (段 2b の git の環境を狭くすることだけが例外)。マイグレーションは足さない。段 1・2 では、3 つのパッケージの外のテストは `env.OS()` を渡して今の `t.Setenv` のまま通す。確かめ方は design-tests.md 7 章 (`-shuffle=on` と `-cpu 2` の回を含む)。共有しているものの表は design-tests.md。

## 1. 仕組みと、gitrepo 以外の本番の読み口 (PR 1)
- [x] 1.1 `internal/env` (新、`testguard`): `Env`・`OS`・`Map`・`Get`・`Home`・`LookPath`・`Getter`・`Command` (design.md 1 章)。`internal/archtest/rules_test.go` に `common` で足し、`deps_test.go` で `internal/xdg` と `testsupport` の `testenv` からの import を許す
- [x] 1.2 `internal/testsupport/testenv` (新): `Vars`・`New` (design.md 7 章)。`internal/testsupport/gitfixture/gitfixture.go`: `Vars()` (今の `gitEnv` を写して返す)
- [x] 1.3 `internal/xdg/xdg.go`: `ConfigHome`・`DataHome`・`CacheHome`・`StateHome`・`StateDir`・`ConfigDir`・`DataDir`・`CacheDir`・`ConfigFile`・`OwnDirs`・`base` に `e`。`userDirs` は `env.OS()` のまま。`internal/config/config.go`: `Load`・`ConfigDir`・`DataDir`・`CacheDir`・`FilePath` に `e`
- [x] 1.4 `internal/settings/settings.go`: `ExpandedCommand(home)`・`ExpandedExchangeDir(home)`。`internal/workspace/registry.go`: `NewRegistry(dir, home)`・`isHome`・`ValidEntryWorktrees(s, home)`。`worktrees.go`: `RepoWorktrees` と `absPlace` (202 行) に `home`・`configDir`。`internal/privfile/dir.go`: `OpenDirAs` と `inLibrary` に `home`
- [x] 1.5 `internal/ghq/root.go`: `Roots(ctx, e)` (中で `roots(ctx, e, 5*time.Second)`)・`fallback`・`runIn` (`env.Command` と `c.Env = env(e)`)。`lookPath`・`rootTimeout` の変数を消す (design-tests.md 3 章)。`internal/github/gh.go`: `GHToken(ctx, e)`・`execRun` (`env.Command`)。`runGH` の変数を消し、`gh_test.go` は偽の `gh` を置いた `PATH` を渡す。`internal/ghsync/sender.go`・`importer.go`: 既定の `ghClient` を消し、client が無ければエラー
- [x] 1.6 `internal/browser/browser.go`: `Open(e, url)`・`OpenLoopback(e, url)`・`start(e, url)` (変数をやめて関数に。テストは偽の `open`・`xdg-open` を置いた `PATH` と `DISPLAY` を渡す)。`internal/agentask/command_unix.go`・`command_other.go`: `NewCommand(argv, timeout, e)`、`Ask` の `env.Command` と `cmd.Env = env(e.Environ(), dir)`
- [x] 1.7 `internal/wire`: `options.env`・`WithEnv`・`newOptions` (`wire.go`・`status.go`・`cross.go` ほかの `var o options` を置き換え)、`xdg.*`・`config.Load`・`ghq.Roots`・`workspace.NewRegistry`・`privfile.OpenDirAs`・`agentask.NewCommand` の呼び出し、`ghsync` の `Sender`・`Importer` に `WithClient(… github.GHToken(ctx, o.env) …)` を必ず渡す、`approval.go` の `OpenApproval(ctx, dir, opts...)`、`agent.go` の `Asker(cfg, opts...)`・`enter.go` の `Locate(ctx, dir, opts...)`、`o.newClient()` を `Sender`・`Importer` を作る 5 か所に (design.md 2 章の ghsync の行)・`RepoApproval(repo, home)`・`approvalSettings`。ホーム (design.md 2.1): `newOptions` で `o.home` を 1 回だけ決め、`wire.go:249` (`Publish.WithHome`)・`approval.go:61`・`settings` の展開に渡す。`CrossServices.Home` を足す
- [x] 1.8 `internal/tui`: `cross.go:195` の読みを消す (`""` ならホームなし。`Home` を渡していない cross のテストは testguard の `HOME` を `Home` に渡す)、`tui.go:191`・`webkeys.go:137` の既定の `browser` をやめる。`cmd/yugao/main.go`: `main` で `env.OS()`、`newRoot`・`newRootEnv(out, errOut, e)`・`decideLang(e)`、`config.Load` (`main.go:107` の `sendModeSetting`・`:154`、`tui.go:53`、`web.go:58`) に `e`、`wire` の呼び出しに `WithEnv(e)`。`cmd/yugao/tui.go`: `runCross` の `Home: cs.Home` (`tui.go:162` の読みを消す)、`homeShort`、`editorCommand`・`editorRunner` (`env.Command` の `*exec.Cmd` を `tea.ExecProcess` に)、`OpenURL`。`cmd/yugao/web.go`: `openLoopback` (`func(env.Env, string) error` の変数のまま、design-tests.md 3 章)
- [x] 1.9 `internal/archtest/env_test.go` (新): design.md 6 章の 1〜3 (`exec.Command`・`exec.CommandContext` は `internal/env` だけ)。`internal/gitrepo` を「段 2 で消す」の例外に
- [x] 1.10a 署名が変わる関数を呼ぶほかのパッケージのテストを直す: `internal/mcpserver` (`status_test.go`・`registered_attack_test.go` ほか)、`internal/testguard/testguard_test.go`、`cmd/yugao`・`internal/github`・`internal/agentask`・`internal/workspace`・`internal/config`・`internal/xdg`・`internal/ghq`・`internal/browser`・`internal/privfile` のテスト (`env.OS()` を渡して今の `t.Setenv` のまま)
- [x] 1.10 テスト: `env.LookPath` (相対・空の要素で見つけたら `exec.ErrDot`、実行できないファイル、`/` を含む名前は相対のまま返す、見つからないと `exec.ErrNotFound`)、`env.Command` が `Env` を入れること、`agentask` の `bin/agent` (区切りのある相対の名前) がプロセスのカレントフォルダのものを動かさないこと、`env.Map` が写しであること、`env.Home`。`env.Map` で渡した値から読むこと: `xdg` (XDG とホーム)、`ghq.Roots` (`GHQ_ROOT`・`PATH` の偽の ghq)、`agentask` (`dropEnv` が `e` の秘密を外す、`PATH` の `.` の要素で見つけたら `exec.ErrDot` で止める)、`browser` (`DISPLAY` が無い、`PATH` の偽の `xdg-open` が URL を受ける)、`gh` (`PATH` の偽の gh)。プロセスの環境に違う値を置いても `e` の値が勝つこと。ホーム: `HOME` の無い `env.Map` を `WithEnv` に渡すと、2.1 の 6 か所が「ホームなし」で動くこと
- [x] 1.11 文書: CLAUDE.md のパッケージの表に `internal/env`・`testsupport/testenv` を足し、`xdg` の行に「環境は `Env` から」

## 2. gitrepo を Env に (PR 2)
- [x] 2.1 `internal/gitrepo/repo.go`: `Repo.env`、`Open(ctx, e, dir)`。`gitrepo.go`: `env` → `gitEnv(e)`、`run`・`runC`・`runWith`・`exec1`・`git`・`TopLevel`・`WorkTreeSetting`・`RepoName` に `e`、`env.Command(ctx, e, "git", …)` と `c.Env = gitEnv(e)`
- [x] 2.2 `internal/gitrepo/push.go`: `localRemotes` を消し (本番で読む所は `push.go:187,214,421`・`fastforward.go:582`・`pullfetch.go:44` の 5 か所)、`push_test.go`・`publish_test.go`・`pushruns_attack_test.go` は `RedirectRepoForTests` を使う (design-tests.md 3 章)。`netEnv(e)`・`netGit(ctx, e, …)` (`env.Command` と `c.Env = netEnv(e)…`)・`PushURL`・`LsRemote`・`Push`・`SetUpstream`。`fastforward.go`: `ffRun.env`・`ffRun.cmd`。`pullfetch.go`・`locate.go` (`Locate(ctx, e, dir)`)・`log.go`・`diff.go`・`file.go`・`publish.go`・`pushruns.go`・`taskfile.go` の呼び出し
- [x] 2.3 `internal/wire`: `wire.go`・`approval.go`・`status.go`・`enter.go`・`registered.go`・`planned_start.go`・`mine_start.go` の `gitrepo.Open`・`Locate`・`TopLevel`・`WorkTreeSetting` に `o.env`。呼び出しの変わるテスト: `internal/wire/mine_start_attack_test.go`、`internal/ghsync` の 3 ファイル、`internal/archtest/publish_test.go`
- [x] 2.4 `internal/archtest/env_test.go`: `internal/gitrepo` の例外 (6 章の 1・2) を消す
- [x] 2.5 テスト: gitrepo の今のテストは `env.OS()` を渡す。`env.Map` で `GIT_DIR`・`GIT_CONFIG_COUNT`/`KEY`/`VALUE`・`GIT_EXTERNAL_DIFF`・`GIT_SSH_COMMAND` を渡しても外されること、`GIT_TRACE*` を `netEnv` が外すこと、`PATH` が `e` のものであること (偽の git を置いた `PATH` を渡すと、それが動く。プロセスの `PATH` の偽の git は動かない)、`PATH` に `.` があってもリポジトリの中の `git` を動かさないこと

## 2b. git の環境の決まりを 1 つに (PR 2b、design-process.md 3.4)
- [x] 2b.1 `internal/gitrepo/environ.go` (新): `Policy` (`Read`・`Net`・`Ghq`)・`dropped`・`netKeeps`・`Environ(e, p, extra...)`・`gitCmd(ctx, e, p, extra, args...)`。`exec1`・`netGit`・`ffRun.cmd` は `gitCmd` を通す
- [x] 2b.2 `internal/gitrepo/gitrepo.go`: `strippedEnv`・`env`・`keep` を消し `Environ(e, Read)`。`runC` は `Environ(e, Read, "LC_ALL=C", "LANGUAGE=")`。`publish.go`: `redirecting()` を `redirecting(dir)` にし、`push.go:214,421`・`fastforward.go` はそれを見て `GIT_ALLOW_PROTOCOL=https:ssh:file` を `extra` で渡す (design-process.md 3.4)。`push.go`: `droppedEnv`・`netEnv` を消し `Environ(e, Net, …)` (`netGit` の `GIT_CEILING_DIRECTORIES` は `extra`)。`fastforward.go:419` の `ffRun.cmd` は `Environ(e, Net, GIT_CEILING_DIRECTORIES…, GIT_NO_LAZY_FETCH=1, GIT_OPTIONAL_LOCKS=0, …)` (並びは今と同じ)
- [x] 2b.3 `internal/ghq/root.go`: `strippedEnv`・`env`・`keep` を消し `gitrepo.Environ(e, gitrepo.Ghq)`。`internal/archtest/rules_test.go` の `adapterImports` に `"internal/ghq": {"internal/gitrepo"}`
- [x] 2b.4 `internal/archtest/env_test.go`: design.md 6 章の 5 (`"GIT_` の文字列を書いてよいファイルの表、`gitrepo` で `env.Command` を呼ぶのは `gitCmd` だけ・`ghq` では `runIn` だけ、`e.Environ()` を呼ぶのは `Environ` だけ)
- [x] 2b.5 テスト: Policy ごとの表のテスト (design-process.md 3.4 の確かめ方。`runC` の回と、別のリポジトリの付け替えで `redirecting(dir)` が true にならない回を含む。外さなければならない最小の組をテストにも書く)。今の `gitrepo`・`ghq` の環境のテストが通ること。直す前のコードでは `Read` の `GIT_EXEC_PATH`・`Ghq` の `GIT_SSH_COMMAND` の回が落ちること
- [x] 2b.6 CLAUDE.md の `gitrepo` の行に「git の環境は `Environ` の 1 か所」。PR の本文に、新たに外す変数の一覧 (design-process.md 3.4)。レビューにセキュリティの観点を入れる

## 3. テストの道具と、webui のテストを並列に (PR 3)
- [x] 3.a `internal/i18n`: `SetDefaultForTests(tb, l)` (design-tests.md 4 章)。14 のパッケージの `withLang` を消して `i18n.SetDefaultForTests` に (`cmd/yugao/lang_test.go`・`internal/{app,wire,ghsync,workspace,gitrepo,readmodel,store}/text_test.go`・`internal/{tui,cli,webui,mcpserver}/lang_test.go`・`internal/domain/{outbox,review}/text_test.go`)。archtest: `SetDefaultForTests` を呼ぶのは `_test.go` だけ、`withLang` を作らない
- [x] 3.b `internal/testsupport/gitfixture/gitfixture.go`: `Env` の `t.Setenv` の枝を消し、`ProcessEnv` が無ければ `tb.Fatal` (design-tests.md 6 章)。`gitfixture` を使う `cmd/yugao`・`internal/{ghsync,gitrepo,mcpserver,tui,webui,wire,workspace}` の `TestMain` で `ProcessEnv` (無いパッケージは `TestMain` を足す)
  - `archtest/guard_test.go` が `TestMain` の最初の文を `testguard` に決めているので、`TestMain` のファイルの `init` で呼ぶ (`wire` は今までどおりパッケージの変数の初期化)
- [x] 3.c `internal/archtest/env_test.go`: design.md 6 章の 6 (`packageVars`、design-tests.md 3 章の表で残る変数とわけ。新しい関数・`time.Duration` のパッケージの変数を断る)
- [x] 3.1 `internal/webui/testmain_test.go`: `gitfixture.ProcessEnv()`。`fixture_test.go`: `wire.WithEnv(testenv.New(t))`
- [x] 3.2 `internal/webui/*_test.go`: 各テストの頭に `t.Parallel()`。`lang_test.go`・`lang_attack_test.go` (`i18n.SetDefaultForTests`・`YUGAO_LANG`) は、エラーの文だけを見るものは `i18n.Message(i18n.En, err)` にして並列に、ほかは直列のまま。`YUGAO_LANG` は `testenv` の値で
  - webui の言語のテストは既定を見ないもの (`TestRegistrarKeepsTheLanguage`) だけで、並列にした。`withLang` を確かめるだけの `lang_attack_test.go` は消した (`i18n` の `TestSetDefaultForTestsPutsBackTheOneBefore` が同じことを確かめる)。webui の直列のテストは無い
  - `-cpu 2` で落ちた、短い待ちに頼るテスト (`TestIdlePutOffByGets`・`TestAttackIdle*`・`TestRegistrationTimesOut`・`TestAttackRegisterTimeoutAfterKey`) の待つ長さを延ばし、止まったサーバーへの要求を `refusedReq` で受ける
- [x] 3.3 `internal/archtest/env_test.go`: design.md 6 章の 4 (`parallelPackages`・`serialTests`) を作り、`internal/webui` を入れる
- [x] 3.0 見込み: `internal/tui` の `user+sys` と `real` の比を測り、PR に書く (design-tests.md 7 章)
  - 手元 (10 コア): `real 308.9`・`user 78.8`・`sys 93.1`、比 0.56。待ちが多く CPU を使っていないので、並列で縮む余地は大きい (CPU の量 172 秒を 4 vCPU で割ると約 43 秒)
- [x] 3.4 確かめ: `go test -race -count=3 -shuffle=on ./internal/webui` と `-cpu 2` の回、時間の前後 (design-tests.md 7 章)
  - 3 回・並べ替え・`-cpu 2` とも通る。手元の時間 (2 回): `-race` なし 147・162 秒 → 91・92 秒、`-race` あり 205・198 秒 → 126・126 秒

## 4. wire のテストを並列に (PR 4)
- [x] 4.0 sync のフック (design-tests.md 5 章): `internal/app/sync.go` の `applyHook`・`ApplyHookForTests` を消し、`Sync.beforeApply` と `(*Sync).WithBeforeApplyForTests(f)`。`internal/wire`: `options.beforeApply` を `wire.go:233,251`・`cross.go:463,688` の `NewSync` に渡す。`withBeforeApply` (Option) は `wire` の `_test.go` に。`pending_gone_line_test.go:37`・`cross_test.go:127` を直す。直す前のコードでは、2 つを並列にすると互いのフックが動いて落ちること
  - `TestBeforeApplyIsTheServicesOwn` (`tenv_test.go`): フックを入れずに開いた Services の sync ではフックが動かない (前のプロセスで 1 つのフックでは動く)
- [x] 4.1 `internal/wire/*_test.go`: `t.Setenv` を `testenv.Vars` の足し引きと `WithEnv(env.Map(m))` に。`GIT_*` を変えるテスト (`TestAttackGitEnvironment`・`TestGitDirInEnvironment` など) は `m` に入れる
  - `tenv_test.go` の `tenv(t)`・`setVar`・`tget` (テストごとの `testenv.Vars`、サブテストは親の写し)。wire の中から呼ぶ `Open*`・`Locate`・`Asker` も `WithEnv` が要る (archtest)。`gitfixture.Repo.Date` で、コミットの時刻をそのリポジトリだけ変える (`TestTooManyTrailersKeepLinks`)
- [x] 4.2 `internal/wire/storefile_test.go`: `parallel(t)`・`parallelDone`・`workspaceMu`・`workspaceTest` を消し、`serialTests` は design-tests.md 2 章のとおり 1 つずつ決め、残すものをわけと一緒に archtest の表へ (`TestAttackReasonFixedAtCreation` も足す)。`TestEnglish*` はエラーの文だけを見るものを `i18n.Message` にして外す。`running` の数は、なし・4・8 を測って決める
  - 直列に残したもの: 時間 (`TestAttackMigrateBusy`・`TestGlobalRegistry1000EntriesPerformance`)、`t.Chdir` (`TestOwnTreeRelativeDir`)、言語の既定で作る文を見るもの 24。エラーの文だけを見る `TestEnglishLookupReviewerUnconfirmedIsAnError` は `i18n.Message(i18n.En, err)` にして並列に。`TestGitComesFromTheEnvInEveryEntry` はプロセスの PATH から git を外さず、`Env` の PATH の git (動くたびに印を書く) が動いたことで確かめる。ほかは `Env` で分けて並列に
  - `running` はなし (`go test` の `-parallel` の既定)。手元 (10 コア、`-race` なし): 既定 466 秒・4 で 568 秒・8 で 483 秒
- [x] 4.3 各テストの頭に `t.Parallel()`、`parallelPackages` に `internal/wire`
- [x] 4.4 確かめ: `go test -race -count=3 -shuffle=on ./internal/wire` と `-cpu 2` の回、時間の前後
  - 並べ替えの 3 回 (1 回ずつ) と `-cpu 2` の回とも通る。手元の時間 (10 コア): `-race` なし 714 秒 → 466 秒、`-race` あり 1097 秒 → 896〜995 秒。`sys` が `user` の 3 倍ほどあり (git の起動)、`-race` では縮みが小さい

## 5. tui のテストを並列に、cross 以外 (PR 5)
- [x] 5.1 `internal/tui/harness_test.go`: `TestMain` で `gitfixture.ProcessEnv()`。fixture (`newPubFixture` ほか) が `wire.WithEnv(testenv.New(t))` を付け、`XDG_STATE_HOME` の `t.Setenv` を消す
  - `ProcessEnv` は段 3 で入っていた。`fixture.env` (テストごとの `testenv.New(t)`) を、そのテストの `wire.Open*` すべて (`openEmpty`・`approvalOf`・`ffOptions`・`newRevFixture`・`OpenMCP` など) に渡す。`newCrossFolder` も `fixture.env` で `OpenCross` と入り口を開き、`XDG_CONFIG_HOME` の `t.Setenv` を消した (cross 以外のテストが使うため)
- [x] 5.2 `internal/tui/publish_test.go:48`: `gitrepo.RedirectForTests` を `RedirectRepoForTests` に
- [x] 5.3 各テスト (`cross*_test.go` を除く) の頭に `t.Parallel()`。`SetDefaultForTests` を呼ぶテスト (`lang_test.go`・`lang_attack_test.go` ほか) は、エラーの文だけを見るものを `i18n.Message` にして並列に、ほかは直列のまま。`parallelPackages` に `internal/tui` を入れ、`cross*_test.go` をファイルの名前で例外に
  - 例外のファイルは `archtest` の `serialFiles` (パッケージ・`filepath.Match` の形・わけ)。そのファイルの決まりは見ないが、ほかのテストが呼ぶ helper は今までどおりたどる
  - 直列に残したもの: 既定の言語に model が従わないことを見る `TestModelLanguage`・`TestModelKeepsItsLang` (エラーの文ではない)、プロセスで 1 つのものを測る `TestBigDiffDrawsFast` (`runtime.MemStats`)・`TestPreviewNoGoroutineGrowth` (`runtime.NumGoroutine`)、時間を測る `TestContinuousWrites`・`TestPreviewMakesSourcesNearTheScreenOnly`・`TestPreviewStaysResponsive`、cross の `pump` (1 つのコマンドを 300 ms で見捨てる) に頼る `TestAskAttackCrossLeaveStopsAsk`・`TestAskAttackCrossCloseStopsAsk`。tui のテストに `i18n.SetDefault` の直接の呼び出しは無かった
  - 並列で落ちたものの直し: `range_attack_test.go` の `toThread15` (ctrl+r の前に読んだ差分が残っている間に `]` `[` を押していた)、`TestFastForwardGuideOnScreen` (一時のパスの長さで折り返しの場所が変わる)、`TestSendReviewersRequestedAndTyped` (`j` を 20 ms ごとに 40 回 → 画面が変わるのを待って 1 行ずつ)
- [x] 5.4 確かめ: `go test -race -count=3 -shuffle=on ./internal/tui` と `-cpu 2` の回、時間の前後
  - 3 回・並べ替え・`-cpu 2` とも通る。手元の時間 (10 コア): `-race` なし 311 秒 → 118 秒、`-race` あり 555 秒 → 282 秒

## 6. tui の cross のテストを並列に、時間の記録 (PR 6、ghq-anywhere の段 8 のあと)
- [ ] 6.1 `internal/tui/cross*_test.go`: `XDG_CONFIG_HOME`・`HOME`・`PATH`・`GHQ_ROOT` の `t.Setenv` を `testenv.Vars` と `CrossOptions.Home`・`wire.WithEnv` に、各テストの頭に `t.Parallel()`。`SetDefaultForTests` を呼ぶ cross のテスト (エラーの文だけを見るものは `i18n.Message` にして並列に。ほか: `cross_sections_attack_test.go:292`・`cross_registry_attack_test.go:106`・`cross_registry_test.go:332`・`cross_team_test.go:336`・`cross_team_subsection_attack_test.go:700`・`cross_mine_attack_test.go:71`・`cross_sections_test.go:240` ほか) は直列の表へ
- [ ] 6.2 `internal/archtest/env_test.go`: `cross*_test.go` の例外 (`serialFiles`、段 5) を消す。`pump` に頼るので直列に残した `TestAskAttackCrossLeaveStopsAsk`・`TestAskAttackCrossCloseStopsAsk` も見直す
- [ ] 6.3 確かめ: `go test -race -count=3 -shuffle=on ./internal/tui`。CI のテストの段の時間を段 1 の前と比べて PR に書く (前後 3 回ずつの中央値、今の半分以下)。`.github/workflows/ci.yml` の `-timeout 25m` を、macOS の手動の回 (`gh workflow run CI`) の数字を見て決める

## 7. 3 つのパッケージの外のパッケージの変数 (PR 7、段 6 のあと。design.md 9 章の 12)
- [x] 7.1 `internal/app`: `waitPoll` (`wait.go:27`) を `Query.waitPoll` (`New` で `time.Second`)、`plannedRepoWait` (`planned.go:58`) を持ち主の構造体の項目に (`Cross.peekMax` と同じ形、design-tests.md 3 章)。`planned_reads_test.go` ほか、書き換えていたテストを項目に入れる形に直す
- [x] 7.2 守りのコードの変数を、持ち主の構造体の項目か関数の引数に (design-tests.md 3 章の段 7 の行): `internal/approvalkey` (`writeKey`・`currentUID`)・`internal/workspace` (`currentUID`・`statPath`・`lstatPath`・`openHook`・`worktreesBudget`)・`internal/store` (`openHook`・`stillHook`・`placeHook`・`migrateStepHook`・`backupHook`・`currentUID`)・`internal/privfile` (`betweenLookAndOpen`)・`internal/gitrepo`・`internal/ghq` (`currentUID`)。本番の値と振る舞いは変えない。守りのコードなので、レビューにセキュリティの観点を入れる
- [x] 7.3 `internal/archtest/env_test.go`: 7.1・7.2 で替えた変数を `packageVars` の表から消す (残るのは `openLoopback`・`webStarted`・`readBuildInfo`)。表から消した名前のパッケージの変数を作り直すと落ちること
- [x] 7.4 各パッケージのテストの時間を測り、長いものだけ `t.Parallel()` を付けて `parallelPackages` に入れる (どれを入れたかと時間を PR に書く)。手元 (-race なし): app 1.9 秒・approvalkey 8.8・workspace 38.6・store 17.5 (-race 147)・privfile 0.9・filelock 1.7・ghq 5.5・gitrepo 203。`internal/workspace` を並列に (38.6 → 11.7 秒、-race 43 → 13.4 秒)。store (`withMigrations` がパッケージの `migrations` を書き換え、多くのテストが使う) と gitrepo (23 ファイルが `t.Setenv`・`RedirectForTests` を使う) は残した
- [x] 7.5 確かめ: 変えたパッケージの `go test -race -count=3 -shuffle=on` と `-cpu 2` の回 (design-tests.md 7 章)
