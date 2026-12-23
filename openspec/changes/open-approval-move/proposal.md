# 「4 承認待ち」を見ているだけなら `--approval` で移る (`open-approval-move`)

振る舞いを変える変更。Issue #305 に応える。store・設定・承認の仕組みは変えない。

## なぜ

外の画面から `yugao tui open --approval` で承認を順に開いていく使い方では、TUI は「4 承認待ち」を出していることが多い。今はそこに届くと必ず覚えるだけ (`held`) になり、毎回 `ctrl+o` が要る。`held` のわけも答えに無いので、呼ぶ側は次に何をすればよいか案内できない。

## 何を変えるか

1. CLI からの `--approval` は、TUI が「4 承認待ち」の一覧を見ているだけなら、その確認画面へ移る。「見ているだけ」に当たらない場合は design.md 2 章に並べる。
2. 4 から移ったときは、戻った先も 4 にする (3 章)。
3. 組の画面を開いているときの `--approval` は、確認画面と同じく覚えるだけにする (2.3)。
4. 開くまでに読み直しを待つ間に人がキーを押したら、移らず印にする。確認画面の帯に、開いた先の名前を出す (3.1・3.2)。
5. `held` のとき、`--json` に `held_reason` を出す。値は `approval`・`unfinished`・`busy`・`recent_key`・`just_moved` の 5 つ (4 章)。

## やらないこと

- MCP の `open_in_tui` の動きを変えること。今までどおり移らず印を出し、`held_reason` も出さない (4.4)。
- 確認画面を開いているとき・書きかけのとき・最後のキーから 2 秒以内に移ること。
- 開いてから 1 秒 `y` を受けない守りなど、移ったあとの守りを変えること。
- `--approval` の無い開く先・`--approvals`・`--tab agent` の移り方を変えること (`held_reason` は出る)。
- `--json` なしの 1 行の文を変えること。

## 影響

- `internal/tui` (`remote.go`・`remote_keys.go`・`start.go`)・`internal/tuiopen` (`tuiopen.go`・`server.go`・`client.go`)・`internal/readmodel` (`tuitarget.go`)・`cmd/yugao` (`tui.go`・`tui_open.go`・`text_help.go`)
- 文書 `docs/tui.md`・`docs/cli.md`・`docs/mcp.md` と英語版
