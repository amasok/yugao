# 環境を外から渡して、テストを並列に走らせる

振る舞いを変えない変更。Issue #121 に応える。本番の振る舞い・設定・データの形は変えない。例外は、子の git に渡す環境を 1 つの決まりで狭くすること (下の 6)。

## なぜ

- CI のテストの段は約 5 分 40 秒かかる。ほとんどは `internal/tui` (221 秒、410 本)・`internal/wire` (151 秒、763 本)・`internal/webui` (57 秒、83 本) で、`t.Parallel` は wire の一部だけ (#121)。
- 並列にできないのは、約 140 のテストが `t.Setenv` で環境 (`XDG_CONFIG_HOME`・`XDG_STATE_HOME`・`HOME`・`PATH`・`GHQ_ROOT`・`GIT_*`) を差し替えるため。`t.Setenv` を使うテストは `t.Parallel` にできない。本番のコードが `os.Getenv`・`os.UserHomeDir`・`os.Environ`・`exec.LookPath` でプロセスの環境を直に読むので、テストはプロセスの環境を変えるしかない。
- macOS では `internal/wire` だけで 10 分を超えたことがあり、CI の上限を 25 分にしている。

## 何を変えるか

1. **`internal/env` (新)**: `Env` (`Lookup(name) (string, bool)` と `Environ() []string`)。本番は `env.OS()` (プロセスの環境)、テストは `env.Map(m)`。`env.Home`・`env.LookPath`・`env.Command` (渡された `HOME`・`PATH` で引く) も置く。
2. **本番のコードは渡された `Env` から読む**: `internal/xdg`・`internal/config`・`internal/settings`・`internal/workspace`・`internal/privfile`・`internal/browser`・`internal/github` (gh)・`internal/ghq`・`internal/agentask`・`internal/gitrepo`・`internal/tui` (ホーム)・`cmd/yugao`。`env.OS()` を作るのは `cmd/yugao` の入り口 1 か所と、`wire` の既定 (`WithEnv` を渡されないとき) だけ。
3. **子プロセス**: git・gh・ghq・エージェント・ブラウザ・エディターの `cmd.Env` を渡された `Env` から組み、コマンドの場所も渡された `PATH` で引く。段 1・2 では、今の絞り込み (gitrepo の `strippedEnv`・`droppedEnv`、ghq の `strippedEnv`、agentask の `dropEnv`) はそのまま (git の分は段 2b で 6 のとおりまとめる)。
4. **`internal/archtest`**: `internal/env` の外から `os.Getenv`・`os.LookupEnv`・`os.Environ`・`os.ExpandEnv`・`os.UserHomeDir`・`exec.LookPath`・`exec.Command` を呼ばない (子プロセスは `env.Command` で作り、`cmd.Env` を必ず入れる)。`env.OS()` を呼んでよいのは表の場所だけ。テストを並列にしたパッケージでは、`t.Setenv`・`t.Chdir` を使わず、各テストの頭で `t.Parallel()` を呼ぶ (直列に残すものは表で持つ)。
5. **テストを移す**: `internal/testsupport/testenv` (新) でテストごとの環境 (一時の `HOME`・XDG のフォルダ・git の設定) を作り、`wire.WithEnv` などで渡す。`internal/webui`・`internal/wire`・`internal/tui` のテストに `t.Parallel()` を付ける。環境の外で共有しているもの (i18n の既定の言語・sync のフック・URL ごとの付け替え・`t.Chdir`) は、分けるか直列に残す。
6. **git の環境の決まりを 1 つに** (全体の見直しの C5): 今 3 通りある git の環境の絞り込み (`gitrepo` の読む git とネットに出る git、`ghq`) を `gitrepo.Environ(e, policy)` の 1 つにし、外す変数の表を 1 か所に持つ。外す変数がそろうので、`GIT_EXEC_PATH`・`GIT_TRACE*` などを外していなかった所では、子の git に渡す環境が狭くなる。archtest で、ほかの所が git の環境を組まないことを確かめる。
7. **テストが共有している状態を減らす** (C4): sync のフックを `Sync` の項目に、テストの `withLang` 14 の写しを `i18n.SetDefaultForTests` 1 つに、`gitfixture.Env` の `t.Setenv` をやめて各 `TestMain` の `ProcessEnv` に、`ghq.lookPath`・`github.runGH`・`browser.start`・`gitrepo.localRemotes` を消して渡された `Env` か付け替えで済ませる。
8. **ホームを 1 回だけ決める** (C15): `home, _ := os.UserHomeDir()` でエラーを捨てる 6 か所をやめ、`wire` が 1 回だけ決めて渡す (分からなければ今と同じく「ホームなし」)。

## やらないこと

- 本番の振る舞い・設定ファイル・store の形を変えること。マイグレーション。
- 3 つのパッケージの外 (`cmd/yugao`・`internal/gitrepo`・`internal/xdg` など) のテストを並列にすること。それらは `env.OS()` を渡して今の `t.Setenv` のまま動くようにする。ただし、テストが差し替えるパッケージの変数は段 7 で項目に替え、時間の長いパッケージだけを並列にする (design.md 9 章の 12)。残りは要るなら別の Issue。
- 本番の `i18n.Default()` (272 か所) を言語の引数に替えること (design.md 9 章の 8。のちの課題)。
- 偽の時計 (`Clock` にタイマーを足す) を作ること (design.md 9 章の 9)。
- `os.TempDir` (`TMPDIR`) を `Env` から読むこと。テストごとに変える要がなく、一時のフォルダはプロセスで 1 つでよい。
- `testguard` を変えること。プロセスの環境を一時のフォルダに向ける守りは、`env.OS()` を使うテストの最後の守りとしてそのまま残す。
