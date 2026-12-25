# 版の古い store を、設定で自動で移す (`store-auto-migrate`)

振る舞いを足す変更。Issue #377 に応える。設定が無いときの動きは変えない。store のマイグレーションは無い。

## なぜ

store の形が変わる版に上げるたびに、登録したリポジトリを 1 つずつ `enter` → `y` で移している。忘れると、リポジトリの外からそのリポジトリを読むエージェント (`[mcp] repos`・`approval list` など) が止まったままになる。移行のある版が続いたので、許した人だけ自動にできるようにする。

## 何を変えるか

1. `config.toml` の `[store] migrate = "auto"` (既定は `"ask"`、今のまま) で、`yugao tui` を開いたときに、登録したリポジトリの版の古い store を続けて移す。store の確かめと写しは、今の `y` と同じ関数を通す。git は動かさない (design.md 2・3 章)。
2. 終わったら 1 行で知らせ、移せなかったものは「版が違います」の行のまま残して、わけを 1 つずつ出す (4 章)。
3. 設定が効くのは利用者の `config.toml` だけ。ほかの人が書けるファイル・リポジトリの中へのリンクでは使わない。MCP と CLI から設定を変える口は作らない (5 章)。
4. `yugao repos migrate --all [--json]` で、TUI を開かずに移せる (段 2、6 章)。

## やらないこと

- リリース版でないビルドで自動にすること。
- MCP から移すこと。`yugao mcp`・`yugao web`・読むだけの CLI が、設定を見て移すこと (今のまま、移さない)。
- 確かめや写しを省くこと。写しを作れなければ移さない。
- bare の形の登録を自動で移すこと (worktree を選ぶ必要があるため。design.md 9 章の 2)。
- 写しを消す・古い写しを片付けること。移行を元に戻すコマンド。
- リポジトリの中で開いたときの動き (今も、開いたときに写しを作って移す) を変えること。

## 影響

- `internal/settings`・`internal/config`・`internal/wire` (`enter.go`・設定の場所の確かめ)・`internal/store` (写しがあるかの読み)・`internal/tui` (横断の画面)・`cmd/yugao/tui.go`
- 段 2: `internal/cli/repos.go`・`internal/wire` (`OpenRepos` の面)・`cmd/yugao/main.go`
- 文書 `docs/tui.md`・`docs/install.md`・`docs/troubleshooting.md`・`docs/cli.md`・`docs/mcp.md` と英語版、ADR 0111 の改訂 (確かめずに移す例外と、そのとき git を動かさないこと)
