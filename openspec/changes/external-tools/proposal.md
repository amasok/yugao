# 外のツールとつなぐ道: 出来事の JSONL・TUI を指して開く・PR を写す (`external-tools`)

振る舞いを足す変更。Issue #197 に応える (案 A・B・C と、確かめた 4 点は質問者と合意済み)。#196 (`openspec/changes/tui-redesign/`) のあとに入れる。前提にするのは、その段階 7b・8 (ダッシュボード)・10 (agent に頼む) と design-agent.md・design-dashboard.md に書いてあること。それらを重ねて設計しない。

## なぜ

- **新着を外から知る道がない。** 今は `status --json`・`thread list --needs-agent --json`・`approval list --json` で今の状態を読み、前回との差を呼ぶ側で取るしかない。「送った・却下した」は履歴として残らず、状態が消えたことから推し量る。
- **見回りを続けて行で出す道がない。** `status --reviews` を一定の間隔で呼ぶ形はあるが、前回より後のものだけを出すことはできない。
- **TUI を特定の画面で開けない。** `yugao tui` は引数を取らず、開く画面は起動したフォルダで決まる。
- **TUI で見ている PR を外へ渡す道が細い。** #196 の段階 10 で頼みごと (`@`) が入るが、それを外で待つ道は `yugao agent wait` だけで、出来事のファイルを tail して待つ形とつながらない。PR を指す文字列をほかのツールに貼るにも、手で打つしかない。

## 何を変えるか

1. **`yugao events` (案 A)**: store に起きた出来事を JSONL で出す。
   - `yugao events --jsonl`: 今のカーソルを 1 行だけ出して終わる (過去の分は出さない)。
   - `yugao events --since <カーソル> --jsonl`: そのカーソルより後の出来事を出して終わる。
   - `yugao events [--since <カーソル>] --follow --jsonl`: 出し続ける (Ctrl-C・プロセスを止める・出力先が閉じるまで)。
   - `--follow --reviews` を付けると、GitHub の新着 (`review_requested`・`pr_opened`・`my_pr_activity`) も既定 5 分の間隔で見回る (エージェントの GitHub の読みの上限を食い尽くさないよう、登録の数によっては間隔を延ばす。design.md の決めること 5)。詳細は design-reviews.md。上限に当たると `kind: "wait"` の行を出して待つ。
   - store の出来事: `thread_handed`・`approval_queued`・`approval_sent`・`approval_rejected`・`approval_failed`・`agent_request`。store に新しい表 `events` を足し、その操作と同じ Tx で 1 行書く。
   - カーソルは時刻ではない。store ごとの通し番号を組にした、中を読まない前提の文字列。
   - 本文は出さない。`summary` は yugao が決めた文だけで作り、外から来た文字列を入れない。`my_pr_activity` は件数だけ。
2. **MCP の `list_events`**: 1 の store の出来事を、同じ形とカーソルで読む。`wait_sec` で、出来事が来るまで待てる。GitHub の見回り (`--reviews`) は MCP には出さない (design.md 4 章)。
3. **`yugao tui <どこ>` (案 B)**: `<change>`・`acme/api:<change>`・`acme/api#42`・`--approvals` で、開いたときの画面を選ぶ。ダッシュボード (#196 の 7b・8) の上に、行の `enter` と同じものを積む。`H` でダッシュボードに戻れる。見つからなければ、ダッシュボードを開いてその旨を 1 行出す。
4. **頼みごとを出来事に (案 C)**: #196 の段階 10 の `app.Request` で、`agent_request` の出来事を同じ Tx で書く。
5. **PR を写すキー `y` / `Y` (案 C)**: ダッシュボードの PR の行と、レビューの画面で、`y` は `acme/api#42`、`Y` は PR の URL を、端末のクリップボード (OSC 52) に写す。
6. **文書**: `docs/cli.md`・`docs/mcp.md`・`docs/tui.md`・`docs/agents.md`・`docs/usecases.md` とその英語版。

## やらないこと

- GitHub の出来事を store に残すこと。`--reviews` の行は、`--follow` のプロセスのメモリの中で前回と比べて作る。カーソルも付けない (design.md 3.4)。
- 人の読む形の出力。今は `--jsonl` だけにする。
- 出来事の中身 (コメントの本文・下書き・頼みごとの一言・agent の申告・承認の鍵や URL・手元のパス) を出すこと。
- 「今 TUI で開いている画面」をファイルなどに書き出すこと。TUI を 2 つ開いたとき、どちらの画面か決まらないため。
- `yugao` (コマンドなし) に引数を足すこと。指して開くのは `yugao tui <どこ>` だけ。
- GitHub への問い合わせの回数・間隔・上限を変えること。`--reviews` は今の `status --reviews` と同じ読みと上限の中で動く。
- 出来事の種類を、今いるもの (上の 6 つと GitHub の 3 つ) より増やすこと。

## 影響

- 仕様: 新しい `event-feed`。`agent-interface` の道具の一覧 (#196 の 25 に `list_events` を足して 26)。`review-dashboard` (#196 で入る) に、指して開く・写すキーを足す。
- store: マイグレーション 1 つ (`events`・`event_meta`)。番号は #196 の 4 つのあと。
- CLI: `yugao events`、`yugao tui` の引数と `--approvals`。
- MCP: 道具 `list_events` を 1 つ足す。`--tool-prefix` の名前の一覧と golden も直す。
- GitHub の読み: `status --reviews` の自分の PR の検索に、レビューとコメントの数を足す (問い合わせの回数は変わらない)。
