# 動いている TUI の版と様子を読み、書きかけが無ければ閉じる (`tui-quit`)

振る舞いを足す変更。Issue #308・#309 に応える。store・設定・承認の仕組みは変えない。

## なぜ

レーンごとに TUI を開いたままにすると、新しい版を入れても、開いている TUI は古い版のまま動く。外の道具で古い TUI を見つけて開き直したいが、今は次の 2 つができない。

- 版と、書きかけがあるかを、画面を動かさずに読むこと。今は `tui open` を送って `opened` か `held` かで見分けるしかなく、画面が移るか印が残る。
- 書きかけが無いときだけ閉じること。今は確かめてから SIGTERM を送るので、間に打った字を失うことがある。

## 何を変えるか

1. `yugao tui open --list --json` の `tuis[]` に `version` と `activity` (`idle`・`writing`・`busy`) を足す。
2. `yugao tui quit [--lane <レーン> | --to <pid>] [--json]` を足す。書きかけも途中の作業も無く、最後の操作から 2 秒たっていれば `q` と同じに終わらせ、プロセスが終わるのを待って返る。そうでなければ何もしない。
3. 前の版と混ざっても今できることが壊れないよう、ソケットの今の `info`・`open` の形は変えず、新しい `op` を 2 つ (`status`・`quit`) 足す。

## やらないこと

- `--force`、MCP の道具、閉じたあとの再起動。
- 前の版の TUI を閉じること (頼みを知らないので閉じられない。`old_tui` と答える)。
- `yugao tui open` の移る・覚えるだけの決まりと答えを変えること。
- `--list` の表 (`--json` なし) に列を足すこと。

## 影響

- `internal/tui`・`internal/tuiopen`・`internal/readmodel`・`cmd/yugao`
- `quit` という名前の変更は、`yugao tui quit` では開けなくなり、`yugao tui <owner/name>:quit` と書く (`open` と同じ)。
- 文書 `docs/tui.md`・`docs/cli.md`・`docs/mcp.md` と英語版、`CLAUDE.md`
