# 設計: テスト同士が環境の外で共有しているもの (#121)

design.md の 4 章の中身。`internal/tui`・`internal/wire`・`internal/webui` の `*_test.go` を grep した (2026-12-11 の main)。

## 1. 共有しているものと分け方

3 つのパッケージのテストの中に、パッケージの変数への代入は無い (sync のフックと URL の付け替えは関数を通す)。ほかのパッケージのパッケージの変数は design-tests.md 3 章。

| 共有しているもの | 場所 | 分け方 |
|---|---|---|
| 環境 (`XDG_CONFIG_HOME` 46・`XDG_STATE_HOME` 52・`PATH` 10・`GHQ_ROOT` 7・`HOME` 5・`GIT_*` 16・`YUGAO_LANG` 2) | `t.Setenv` 約 140 行 | `testenv.New(t)` (7 章) を `wire.WithEnv`・`tui.CrossOptions.Home` などで渡す |
| git の環境 (`gitfixture.Env` が `t.Setenv` する) | tui 17・wire 24・webui 1 ファイル | 段 3 で、`gitfixture` を使う 8 つのパッケージの `TestMain` すべてで `gitfixture.ProcessEnv()`。`Env` は `ProcessEnv` が無ければ `tb.Fatal` (design-tests.md 6 章)。`testenv` も同じ値を持つ |
| XDG の下の決まった名前のファイル (`folders.toml`・`repos.toml`・`approval.key`・`web-credentials.json`・`agent-sync.json`・`others-read.json`・`config.toml`) | wire `status_test.go:103`・`cross_test.go:26`・`enter_attack_test.go:220` (`removeReposTOML`)、`web_test.go:33`、`web_keys_test.go:28`、tui `cross_planned_test.go:191` ほか | 場所は環境で決まるので、テストごとの XDG で分かれる。wire の `workspaceMu` と `workspaceTest` を消す |
| 言語の既定 (`i18n.SetDefault`、プロセスで 1 つ。atomic なので `-race` では見つからない) | 変える所: tui `lang_test.go:18` (`withLang`)・`lang_attack_test.go:16`、wire `text_test.go:20` (`withLang`)・`mine_start_attack_test.go:600`・`pending_body_lang_attack_test.go:21`、webui `lang_test.go:17` (`withLang`)。呼ぶテスト: webui `lang_attack_test.go:10`、wire `text_attack_test.go:16` (`TestAttackReasonFixedAtCreation`) と今の `serialTests` の `TestEnglish*`、tui `cross_sections_attack_test.go:292`・`cross_registry_attack_test.go:106`・`cross_registry_test.go:332`・`cross_team_test.go:336`・`cross_team_subsection_attack_test.go:700`・`cross_mine_attack_test.go:71`・`cross_sections_test.go:240` ほか `withLang` を呼ぶもの | 段 3 で 14 の `withLang` を `i18n.SetDefaultForTests` に替える。エラーの文だけを見るテストは `i18n.Message(i18n.En, err)` で比べて並列に、`Default()` で作った文を見るテストは直列に残す (design-tests.md 4 章、6 章の 4 の表)。`go test` は直列のテストが終わるまで並列のテストを走らせない。表は段ごとに `grep -n 'SetDefaultForTests'` で作り、archtest が漏れを見つける |
| sync のフック (`app.ApplyHookForTests`、プロセスで 1 つ) | wire `pending_gone_line_test.go:37`・`cross_test.go:127` | 段 4 で `Sync` の項目に替え (design-tests.md 5 章)、並列にする |
| URL ごとの付け替え (`gitrepo.RedirectForTests`、プロセスで 1 つ) | tui `publish_test.go:48` | `RedirectRepoForTests` (リポジトリごと) に替える |
| リポジトリごとの付け替え (`RedirectRepoForTests`) | wire 10 か所・webui `fixture_test.go:89` | 付け替えの表はリポジトリごとだが、`redirecting()` (`gitrepo/publish.go:175`) はどれか 1 つあればプロセス全体で true になり、ほかのテストの `GIT_ALLOW_PROTOCOL` の `:file` と `checkRemoteAliases` を変える。段 2b で `redirecting(dir)` にする (design-process.md 3.4)。それまでは並列にしない (webui は段 3 で並列にするので、段 2b が先) |
| カレントフォルダ (`t.Chdir`) | wire `owntree_attack2_test.go:254` | 直列に残す (`t.Chdir` は並列のテストで使えない) |
| 一時のフォルダ | wire `owntree_attack2_test.go:90` (`os.MkdirTemp("/tmp", "ys")`)、`enter_locate_attack_test.go:121` (`os.TempDir()` を読む) | そのまま (名前は毎回違う・読むだけ) |
| store の送り出しのロック (`store.sendMus`・`webMus`) | `internal/store/sendlock.go:36,52` | そのまま (パスごと) |
| glamour の型 (`mdrender.stylesOnce`) | `internal/mdrender/draw.go:36` | そのまま (1 回作って読むだけ) |
| 移行済みの store の写し (`storefile.Copy`) | wire `storefile_test.go` | そのまま (元はプロセスで 1 回作り、テストごとに写す) |
| 時計 | tui `Options.Now`・`tuiMoveClock` | そのまま (値ごと。パッケージの変数の差し替えは無い) |
| 同時に走る数 (`running`、4) | wire `storefile_test.go:116` | 段 4 で測って決める (7 章) |
| 時間に頼るもの (`time.Sleep`・ミリ秒のタイマー・`busy_timeout`) | tui 56・65・5、wire 16・17・9、webui 3・17・0 | 並列で CPU が詰まると遅れて落ちうる。各段で `-cpu 2` の回 (7 章) で確かめ、落ちたものは待ち方を「条件が来るまで待つ」(tui の `waitFor` の形) に直す。直せなければ直列の表に、わけを書いて残す |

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
| `TestCrossSyncChecksTheRepositoryInTheWrite`・`TestPendingStackedDuringSyncStays` | `app.ApplyHookForTests` | `withBeforeApply` で外す (design-tests.md 5 章) |
| `TestEnglish*` (9 つ) | `i18n.SetDefault` | エラーの文だけを見るものは `i18n.Message` で外す。ほかは残す (design-tests.md 4 章) |
| `TestAttackEnterErrorHasNoAbsolutePath`・`TestAttackEnterSwapped`・`TestEnterErrorWords`・`TestSyncNoKeyFromMCP`・`TestOpenWeb` | 本体の grep では分からない (helper の中) | 段 4 で helper を読んで決める。分からなければ残す |

## 3. パッケージの変数

テストが差し替えるパッケージの変数 (今、差し替えるテストのファイルは約 30)。持ち主の構造体の項目か関数の引数に替え、テストはその値を渡す。

| 変数 | 場所 | 替え方 | 段 |
|---|---|---|---|
| `applyHook` (`ApplyHookForTests`) | `app/sync.go:568` | 5 章 | 4 |
| `lookPath` | `ghq/root.go:30` | 消す。`env.LookPath(e, "ghq")` で引き、テストは偽の `ghq` を置いた `PATH` を `env.Map` で渡す | 1 |
| `rootTimeout` | `ghq/root.go:27` | `Roots(ctx, e)` は中で `roots(ctx, e, 5*time.Second)` を呼ぶ。テストは `roots` に短い時間を渡す | 1 |
| `runGH` | `github/gh.go:41` | 消す。`execRun` は `env.Command(ctx, e, "gh", …)`。テストは偽の `gh` を置いた `PATH` を渡す | 1 |
| `start` | `browser/browser.go:51` | 消す。`start(e, url)` が `e` の `PATH` で `open`・`xdg-open` を引く。テストは偽のコマンドを置いた `PATH` と `DISPLAY` を渡し、偽のコマンドが書いたファイルで URL を確かめる | 1 |
| `localRemotes` | `gitrepo/push.go:41` | 消す。テストは `RedirectRepoForTests` (リポジトリごと。付け替えの間は `file` を許す) を使う | 2 |
| `waitPoll` | `app/wait.go:27` | A: `Query.waitPoll` (`New` で `time.Second`。`Cross.peekMax` と同じ形)。テストは項目を書き換える。B: 残す (`packageVars`) | design.md 9 章の 12 (A なら 7) |
| `plannedRepoWait` | `app/planned.go:58` | A: 持ち主の構造体の項目 (`peekMax` と同じ形)。B: 残す (`packageVars`) | design.md 9 章の 12 (A なら 7) |
| `writeKey` | `approvalkey/approvalkey.go:281` | design.md 9 章の 12 (A なら構造体の項目か関数の引数、B なら残す) | design.md 9 章の 12 (A なら 7) |
| `currentUID` | `workspace`・`approvalkey`・`gitrepo`・`store`・`ghq` の `owner_*.go` | design.md 9 章の 12 (A なら構造体の項目か関数の引数、B なら残す) | design.md 9 章の 12 (A なら 7) |
| `statPath`・`lstatPath`・`openHook`・`worktreesBudget` | `workspace/worktrees.go:43,454`・`scan.go:142` | design.md 9 章の 12 (A なら構造体の項目か関数の引数、B なら残す) | design.md 9 章の 12 (A なら 7) |
| `openHook`・`stillHook`・`placeHook`・`migrateStepHook`・`backupHook` | `store/existing.go:379,383,541`・`store/store.go:300` | design.md 9 章の 12 (A なら構造体の項目か関数の引数、B なら残す) | design.md 9 章の 12 (A なら 7) |
| `betweenLookAndOpen` | `privfile/dir.go:175` | design.md 9 章の 12 (A なら構造体の項目か関数の引数、B なら残す) | design.md 9 章の 12 (A なら 7) |
| `openLoopback` | `cmd/yugao/web.go:21` | 残す。`func(env.Env, string) error` の変数にし (既定は `browser.OpenLoopback`)、`web_attack_test.go:111,143` は今までどおり差し替える (やめると `env.OS()` で動く `cmd/yugao` のテストが本物の `open` を動かす) | 1 |
| `webStarted`・`readBuildInfo` | `cmd/yugao/web.go:24`・`main.go:39` | 残す (`packageVars`。`cmd/yugao` のテストは並列にしない) | — |

- 時計: `Clock` は `Now` だけで、待つ所 (`app/wait.go:51-53`・`cross.go:359,817`・`status.go:391`) は本物の `time.NewTimer`・`NewTicker` を使う。待つ長さは構造体の項目 (`peekMax`・`syncMax`・`waitPoll`・`plannedRepoWait`) にして、テストは短い値を入れる。偽の時計 (`Clock` に `After`・`NewTicker` を足す) は作らない (design.md 9 章の 9)。今テストが書き換える待つ長さは `waitPoll`・`plannedRepoWait` だけで、ほかはもう項目になっている。
- 段 3 で `archtest` に表 `packageVars` (今あるパッケージの変数で、テストが書き換えてよいもの、とわけ) を作り、本番のコードで関数の値や `time.Duration` のパッケージの変数を新しく作ることを断る。段が進むたびに表から消す。

## 4. 言語の既定 (`i18n.Default`)

- 本番は `i18n.Default()` を 272 か所 (15 のパッケージ、多くは `Error()` と、ユースケースが作る注意の文) で読む。`error` の `Error()` には言語を渡せないので、本番のコードは変えない (design.md 9 章の 8)。
- テストの `withLang` が 14 のパッケージに同じ形で写してある (`cmd/yugao`・`app`・`wire`・`ghsync`・`tui`・`workspace`・`cli`・`gitrepo`・`readmodel`・`webui`・`domain/outbox`・`domain/review`・`store`・`mcpserver`)。段 3 で `internal/i18n` に `SetDefaultForTests(tb, l)` (`testing.Testing()` でなければ panic。終わりに元へ戻す。`app.ApplyHookForTests` と同じ形) を足し、14 の `withLang` をそれに替える。`archtest` の「`SetDefault` を呼ぶのは `cmd/yugao/main.go` だけ」はそのまま、`SetDefaultForTests` を呼ぶのは `_test.go` だけ、を足す。直列の表の印は `SetDefaultForTests` の 1 つになる。
- エラーの文だけを確かめるテストは、言語を変えずに `i18n.Message(i18n.En, err)` で比べる形に直し、並列にする。`Default()` で作られた文 (注意・画面の文) を英語で確かめるテストは、直列に残す (`serialTests`、design.md 6 章の 4)。どちらにするかは、並列にする段 (3・4・5・6) でテストごとに決める。

## 5. sync のフック

- `app.applyHook` (プロセスで 1 つ) を `Sync` の項目 `beforeApply func()` にする。`(*Sync).WithBeforeApplyForTests(f) *Sync` (`testing.Testing()` でなければ panic) で入れる。`ApplyHookForTests` は消す。
- `wire` は `options.beforeApply` (本番では誰も入れない) を、作る `Sync` (`wire.go:233,251`・`cross.go:463,688`) にすべて渡す。入れる Option `withBeforeApply(f)` は `wire` の `_test.go` に置く (`wire` のテストは `package wire`)。
- これで `TestCrossSyncChecksTheRepositoryInTheWrite`・`TestPendingStackedDuringSyncStays` は並列にできる (design.md 9 章の 7)。

## 6. `gitfixture.Env`

- 今の `gitfixture.Env` は、`TestMain` が `gitfixture.ProcessEnv()` を呼んでいなければ `t.Setenv` を使う (`testsupport/gitfixture/gitfixture.go:57-74`)。呼んでいるのは `wire` だけ。
- 段 3 で、`gitfixture` を使うパッケージ (`cmd/yugao`・`ghsync`・`gitrepo`・`mcpserver`・`tui`・`webui`・`wire`・`workspace`) の `TestMain` すべてで `gitfixture.ProcessEnv()` を呼ぶ (`testguard.Main` の前)。`Env` は `ProcessEnv` が呼ばれていなければ `tb.Fatal` にし、`t.Setenv` の枝を消す。`testguard` は変えない。

## 7. 確かめ方 (design.md の 5 章)

- 段ごとに、変えたパッケージで `go test -race -count=3 -shuffle=on ./internal/<pkg>` と、CI (4 vCPU) より詰まった `go test -race -count=3 -shuffle=on -cpu 2 ./internal/<pkg>`。並べ替えても、3 回続けても、CPU が少なくても落ちないこと。
- 段 1・2: 本番が `env.OS()` で今と同じに動くこと。`env.LookPath` のテスト (相対の要素・空の要素・実行できないファイル・`/` を含む名前・見つからない)、子の環境の絞り込みを `env.Map` で確かめるテスト (design-process.md 3.3)。`go test -race ./...` を段の PR の前に 1 回。
- 時間 (手元): 段の前と後で `go test -count=1 -json ./internal/<pkg> | jq -r 'select(.Action=="pass" and .Test==null) | "\(.Package) \(.Elapsed)"'`。`-race` ありとなしの両方。
- 見込み (段 3 の前): `/usr/bin/time -p go test -count=1 ./internal/tui` の `user+sys` と `real` の比を測る。比が 4 より十分大きくなければ、4 vCPU では並列にしても縮まない。その時はリーダーに相談する。
- 時間 (CI): 段の PR の CI と、段 1 の前の main の CI を比べる。CI の時間はぶれるので、前と後をそれぞれ 3 回 (`gh run rerun`) 回して中央値で比べる。`gh run view <run> --json jobs --jq '.jobs[] | select(.name|test("ubuntu")) | .steps[] | select(.name|test("go test")) | "\(.startedAt) \(.completedAt)"'` で段の時間、`gh run view <run> --log | grep -E 'ok\s+github.com/amasok/yugao/internal/(tui|wire|webui)'` でパッケージごとの時間。数字を PR の本文に書く。
- 終わり (段 6): CI のテストの段が 2 分 50 秒以下 (今の半分)。届かなければ、どのパッケージが残っているかを PR に書いてリーダーに相談する。CI の `-timeout 25m` は、macOS の週 1 回の数字を見て下げる (段 6 で決める)。
