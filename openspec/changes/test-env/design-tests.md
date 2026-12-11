# 設計: テスト同士が環境の外で共有しているもの (#121)

design.md の 4 章の中身。`internal/tui`・`internal/wire`・`internal/webui` の `*_test.go` を grep した (2026-12-11 の main)。

## 1. 共有しているものと分け方

パッケージの変数への代入はテストの中に無い。

| 共有しているもの | 場所 | 分け方 |
|---|---|---|
| 環境 (`XDG_CONFIG_HOME` 46・`XDG_STATE_HOME` 52・`PATH` 10・`GHQ_ROOT` 7・`HOME` 5・`GIT_*` 16・`YUGAO_LANG` 2) | `t.Setenv` 約 140 行 | `testenv.New(t)` (7 章) を `wire.WithEnv`・`tui.CrossOptions.Home` などで渡す |
| git の環境 (`gitfixture.Env` が `t.Setenv` する) | tui 17・wire 24・webui 1 ファイル | 各パッケージの `TestMain` (と wire の今の `storefile_test.go`) で `gitfixture.ProcessEnv()`。`testenv` も同じ値を持つ |
| XDG の下の決まった名前のファイル (`folders.toml`・`repos.toml`・`approval.key`・`web-credentials.json`・`agent-sync.json`・`others-read.json`・`config.toml`) | wire `status_test.go:103`・`cross_test.go:26`・`enter_attack_test.go:220` (`removeReposTOML`)、`web_test.go:33`、`web_keys_test.go:28`、tui `cross_planned_test.go:191` ほか | 場所は環境で決まるので、テストごとの XDG で分かれる。wire の `workspaceMu` と `workspaceTest` を消す |
| 言語の既定 (`i18n.SetDefault`、プロセスで 1 つ。atomic なので `-race` では見つからない) | 変える所: tui `lang_test.go:18` (`withLang`)・`lang_attack_test.go:16`、wire `text_test.go:20` (`withLang`)・`mine_start_attack_test.go:600`・`pending_body_lang_attack_test.go:21`、webui `lang_test.go:17` (`withLang`)。呼ぶテスト: webui `lang_attack_test.go:10`、wire `text_attack_test.go:16` (`TestAttackReasonFixedAtCreation`) と今の `serialTests` の `TestEnglish*`、tui `cross_sections_attack_test.go:292`・`cross_registry_attack_test.go:106`・`cross_registry_test.go:332`・`cross_team_test.go:336`・`cross_team_subsection_attack_test.go:700`・`cross_mine_attack_test.go:71`・`cross_sections_test.go:240` ほか `withLang` を呼ぶもの | 直列に残す (design.md 6 章の 4 の表)。`go test` は直列のテストが終わるまで並列のテストを走らせない。表は段ごとに `grep -n 'withLang\|SetDefault'` で作り、archtest が漏れを見つける (design.md 6 章の 4) |
| sync のフック (`app.ApplyHookForTests`、プロセスで 1 つ) | wire `pending_gone_line_test.go:37`・`cross_test.go:127` | 直列に残す |
| URL ごとの付け替え (`gitrepo.RedirectForTests`、プロセスで 1 つ) | tui `publish_test.go:48` | `RedirectRepoForTests` (リポジトリごと) に替える |
| リポジトリごとの付け替え (`RedirectRepoForTests`) | wire 10 か所・webui `fixture_test.go:89` | そのまま (リポジトリごとなので並列でよい) |
| カレントフォルダ (`t.Chdir`) | wire `owntree_attack2_test.go:254` | 直列に残す (`t.Chdir` は並列のテストで使えない) |
| 一時のフォルダ | wire `owntree_attack2_test.go:90` (`os.MkdirTemp("/tmp", "ys")`)、`enter_locate_attack_test.go:121` (`os.TempDir()` を読む) | そのまま (名前は毎回違う・読むだけ) |
| store の送り出しのロック (`store.sendMus`・`webMus`) | `internal/store/sendlock.go:36,52` | そのまま (パスごと) |
| glamour の型 (`mdrender.stylesOnce`) | `internal/mdrender/draw.go:36` | そのまま (1 回作って読むだけ) |
| 移行済みの store の写し (`storefile.Copy`) | wire `storefile_test.go` | そのまま (元はプロセスで 1 回作り、テストごとに写す) |
| 時計 | tui `Options.Now`・`tuiMoveClock` | そのまま (値ごと。パッケージの変数の差し替えは無い) |
| 同時に走る数 (`running`、4) | wire `storefile_test.go:116` | 段 4 で測って決める (design.md 5 章) |
| 時間に頼るもの (`time.Sleep`・ミリ秒のタイマー・`busy_timeout`) | tui 56・65・5、wire 16・17・9、webui 3・17・0 | 並列で CPU が詰まると遅れて落ちうる。各段で `-cpu 2` の回 (design.md 5 章) で確かめ、落ちたものは待ち方を「条件が来るまで待つ」(tui の `waitFor` の形) に直す。直せなければ直列の表に、わけを書いて残す |

## 2. wire の今の `serialTests`

wire の今の `serialTests` は、段 4 で 1 つずつ次のように決め、残すものはわけを archtest の表に書く。

| テスト | 直列のわけ (grep) | 段 4 |
|---|---|---|
| `TestLocate` | `PATH` | `Env` で分けて外す |
| `TestTooManyTrailersKeepLinks` | `GIT_AUTHOR_DATE`・`GIT_COMMITTER_DATE` | `Env` で分けて外す (gitfixture の時刻は `testenv` の値) |
| `TestAttackRevokedFileContent`・`TestAttackRevokedFileUnreadable`・`TestAttackKey` | `XDG_CONFIG_HOME` (と `Chmod`) | `Env` で分けて外す (`Chmod` は自分の一時のフォルダだけ) |
| `TestAttackHeldAfterPushRunsChange` | `GIT_CONFIG_GLOBAL` (と `Chmod`) | `Env` で分けて外す |
| `TestAttackGitEnvironment`・`TestGitDirInEnvironment` | `GIT_DIR` ほか | `Env` で分けて外す |
| `TestAttackMigrateBusy` | `busy_timeout` とロックの時間 | 残す (時間) |
| `TestCrossSyncChecksTheRepositoryInTheWrite`・`TestPendingStackedDuringSyncStays` | `app.ApplyHookForTests` | 残す |
| `TestEnglish*` (9 つ) | `i18n.SetDefault` | 残す |
| `TestAttackEnterErrorHasNoAbsolutePath`・`TestAttackEnterSwapped`・`TestEnterErrorWords`・`TestSyncNoKeyFromMCP`・`TestOpenWeb` | 本体の grep では分からない (helper の中) | 段 4 で helper を読んで決める。分からなければ残す |

