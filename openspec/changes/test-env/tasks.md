# タスク

設計のレビューと、利用者の確認 (`APPROVED`) のあとに実装する。1 段で 1 PR。本番の振る舞い・設定・store の形は変えない。マイグレーションは足さない。段 1・2 では、3 つのパッケージの外のテストは `env.OS()` を渡して今の `t.Setenv` のまま通す。確かめ方は design.md 5 章。

## 1. 仕組みと、gitrepo 以外の本番の読み口 (PR 1)
- [ ] 1.1 `internal/env` (新、`testguard`): `Env`・`OS`・`Map`・`Get`・`Home`・`LookPath`・`Getter` (design.md 1 章)。`internal/archtest/rules_test.go` に `common` で足し、`deps_test.go` で `internal/xdg` と `testsupport` の `testenv` からの import を許す
- [ ] 1.2 `internal/testsupport/testenv` (新): `Vars`・`New` (design.md 7 章)。`internal/testsupport/gitfixture/gitfixture.go`: `Vars()` (今の `gitEnv` を写して返す)
- [ ] 1.3 `internal/xdg/xdg.go`: `ConfigHome`・`DataHome`・`CacheHome`・`StateHome`・`StateDir`・`ConfigDir`・`DataDir`・`CacheDir`・`ConfigFile`・`OwnDirs`・`base` に `e`。`userDirs` は `env.OS()` のまま。`internal/config/config.go`: `Load`・`ConfigDir`・`DataDir`・`CacheDir`・`FilePath` に `e`
- [ ] 1.4 `internal/settings/settings.go`: `ExpandedCommand(home)`・`ExpandedExchangeDir(home)`。`internal/workspace/registry.go`: `NewRegistry(dir, home)`・`isHome`・`ValidEntryWorktrees(s, home)`。`worktrees.go`: `RepoWorktrees` と `absPlace` (202 行) に `home`・`configDir`。`internal/privfile/dir.go`: `OpenDirAs` と `inLibrary` に `home`
- [ ] 1.5 `internal/ghq/root.go`: `Roots(ctx, e)`・`fallback`・`runIn`・`env(e)`・`lookPath`。`internal/github/gh.go`: `GHToken(ctx, e)`・`runner`・`execRun`。`internal/ghsync`: `WithEnv`、`sender.go` の `GHToken`
- [ ] 1.6 `internal/browser/browser.go`: `Open(e, url)`・`OpenLoopback(e, url)`・`start`。`internal/agentask/command_unix.go`・`command_other.go`: `NewCommand(argv, timeout, e)`、`Ask` の `env.LookPath` と `cmd.Env`
- [ ] 1.7 `internal/wire`: `options.env`・`WithEnv`・`newOptions` (`wire.go`・`status.go`・`cross.go` ほかの `var o options` を置き換え)、`xdg.*`・`config.Load`・`ghq.Roots`・`workspace.NewRegistry`・`privfile.OpenDirAs`・`agentask.NewCommand`・`ghsync.New` の呼び出し、`approval.go` の `OpenApproval(ctx, dir, opts...)`・`RepoApproval`・`approvalSettings`、`wire.go:249` のホーム
- [ ] 1.8 `internal/tui`: `cross.go:195` の読みを消す、`tui.go:191`・`webkeys.go:137` の既定の `browser` をやめる。`cmd/yugao/main.go`: `main` で `env.OS()`、`newRoot`・`newRootEnv(out, errOut, e)`・`decideLang(e)`、`wire` の呼び出しに `WithEnv(e)`。`cmd/yugao/tui.go`: `runCross` の `Home`、`homeShort`、`editorCommand`・`editorRunner`、`OpenURL`。`cmd/yugao/web.go`: `openLoopback`
- [ ] 1.9 `internal/archtest/env_test.go` (新): design.md 6 章の 1〜3。`internal/gitrepo` を「段 2 で消す」の例外に
- [ ] 1.10 テスト: `env.LookPath` (相対・空の要素を飛ばす、実行できないファイル、`/` を含む名前、見つからないと `exec.ErrNotFound`)、`env.Map` が写しであること、`env.Home`。`env.Map` で渡した値から読むこと: `xdg` (XDG とホーム)、`ghq.Roots` (`GHQ_ROOT`・`PATH` の偽の ghq)、`agentask` (`dropEnv` が `e` の秘密を外す、`PATH` の `.` を飛ばす)、`browser` (`DISPLAY` が無い)、`gh` (`PATH` の偽の gh)。プロセスの環境に違う値を置いても `e` の値が勝つこと
- [ ] 1.11 文書: CLAUDE.md のパッケージの表に `internal/env`・`testsupport/testenv` を足し、`xdg` の行に「環境は `Env` から」

## 2. gitrepo を Env に (PR 2)
- [ ] 2.1 `internal/gitrepo/repo.go`: `Repo.env`、`Open(ctx, e, dir)`。`gitrepo.go`: `env` → `gitEnv(e)`、`run`・`runC`・`runWith`・`exec1`・`git`・`TopLevel`・`WorkTreeSetting`・`RepoName` に `e`、`env.LookPath(e, "git")`
- [ ] 2.2 `internal/gitrepo/push.go`: `netEnv(e)`・`netGit(ctx, e, …)`・`PushURL`・`LsRemote`・`Push`・`SetUpstream`。`fastforward.go`: `ffRun.env`・`ffRun.cmd`。`pullfetch.go`・`locate.go` (`Locate(ctx, e, dir)`)・`log.go`・`diff.go`・`file.go`・`publish.go`・`pushruns.go`・`taskfile.go` の呼び出し
- [ ] 2.3 `internal/wire`: `wire.go`・`approval.go`・`status.go`・`enter.go`・`registered.go`・`planned_start.go`・`mine_start.go` の `gitrepo.Open`・`Locate`・`TopLevel`・`WorkTreeSetting` に `o.env`
- [ ] 2.4 `internal/archtest/env_test.go`: `internal/gitrepo` の例外を消す
- [ ] 2.5 テスト: gitrepo の今のテストは `env.OS()` を渡す。`env.Map` で `GIT_DIR`・`GIT_CONFIG_COUNT`/`KEY`/`VALUE`・`GIT_EXTERNAL_DIFF`・`GIT_SSH_COMMAND` を渡しても外されること、`GIT_TRACE*` を `netEnv` が外すこと、`PATH` が `e` のものであること (偽の git を置いた `PATH` を渡すと、それが動く。プロセスの `PATH` の偽の git は動かない)、`PATH` に `.` があってもリポジトリの中の `git` を動かさないこと

## 3. webui のテストを並列に (PR 3)
- [ ] 3.1 `internal/webui/testmain_test.go`: `gitfixture.ProcessEnv()`。`fixture_test.go`: `wire.WithEnv(testenv.New(t))`
- [ ] 3.2 `internal/webui/*_test.go`: 各テストの頭に `t.Parallel()`。`lang_test.go` (`i18n.SetDefault`・`YUGAO_LANG`) は直列のまま、`YUGAO_LANG` は `testenv` の値で
- [ ] 3.3 `internal/archtest/env_test.go`: design.md 6 章の 4 (`parallelPackages`・`serialTests`) を作り、`internal/webui` を入れる
- [ ] 3.4 確かめ: `go test -race -count=3 -shuffle=on ./internal/webui`、時間の前後 (design.md 5 章)

## 4. wire のテストを並列に (PR 4)
- [ ] 4.1 `internal/wire/*_test.go`: `t.Setenv` を `testenv.Vars` の足し引きと `WithEnv(env.Map(m))` に。`GIT_*` を変えるテスト (`TestAttackGitEnvironment`・`TestGitDirInEnvironment` など) は `m` に入れる
- [ ] 4.2 `internal/wire/storefile_test.go`: `parallel(t)`・`parallelDone`・`workspaceMu`・`workspaceTest` を消し、`serialTests` を archtest の表へ (i18n・`ApplyHookForTests`・`t.Chdir` のものだけ)。`running` の数は、なし・4・8 を測って決める
- [ ] 4.3 各テストの頭に `t.Parallel()`、`parallelPackages` に `internal/wire`
- [ ] 4.4 確かめ: `go test -race -count=3 -shuffle=on ./internal/wire`、時間の前後

## 5. tui のテストを並列に、cross 以外 (PR 5)
- [ ] 5.1 `internal/tui/harness_test.go`: `TestMain` で `gitfixture.ProcessEnv()`。fixture (`newPubFixture` ほか) が `wire.WithEnv(testenv.New(t))` を付け、`XDG_STATE_HOME` の `t.Setenv` を消す
- [ ] 5.2 `internal/tui/publish_test.go:48`: `gitrepo.RedirectForTests` を `RedirectRepoForTests` に
- [ ] 5.3 各テスト (`cross*_test.go` を除く) の頭に `t.Parallel()`。`lang_test.go`・`lang_attack_test.go` は直列のまま。`parallelPackages` に `internal/tui` を入れ、`cross*_test.go` をファイルの名前で例外に
- [ ] 5.4 確かめ: `go test -race -count=3 -shuffle=on ./internal/tui`、時間の前後

## 6. tui の cross のテストを並列に、時間の記録 (PR 6、ghq-anywhere の段 8 のあと)
- [ ] 6.1 `internal/tui/cross*_test.go`: `XDG_CONFIG_HOME`・`HOME`・`PATH`・`GHQ_ROOT` の `t.Setenv` を `testenv.Vars` と `CrossOptions.Home`・`wire.WithEnv` に、各テストの頭に `t.Parallel()`
- [ ] 6.2 `internal/archtest/env_test.go`: `cross*_test.go` の例外を消す
- [ ] 6.3 確かめ: `go test -race -count=3 -shuffle=on ./internal/tui`。CI のテストの段の時間を段 1 の前と比べて PR に書く (今の半分以下)。`.github/workflows/ci.yml` の `-timeout 25m` を、macOS の手動の回 (`gh workflow run CI`) の数字を見て決める
