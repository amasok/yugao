# ユーザーの発言と対応案の受け入れを出来事に出す (`user-message-event`)

振る舞いを変える変更。Issue #263 に応える。

## なぜ

外の見回り (hub) が「どれかの変更でユーザーが話した」を知る口が無い。`list_messages` の `wait_sec` と `yugao agent messages --wait` は 1 つの変更だけを待ち、CLI はリポジトリの中でしか動かない。変更の数だけ読み直すか、作業フォルダを探して回ることになる。`@` の頼みごとは `agent_request` の行で拾えるので、発言も同じ道で拾えるようにする。

agent-watch (#241) では「発言を出来事にする」案を見送った。自分の変更だけを待つエージェントには `wait_sec` で足りたため。今回は変更をまたいで見回る側の使い方で、`wait_sec` では足りない。

## 何を変えるか

1. ユーザーが会話に書く (`say`) と、同じ Tx で出来事 `user_message` を 1 行書く。`yugao events --jsonl` と MCP の `list_events` に、発言の id (`message`) 付きで出る。本文は出さない (design.md 1・2 章)。
2. ユーザーがスレッドの対応案を受け入れる (直して受け入れるのも) と、同じ Tx で `plan_accepted` を 1 行書く。`message` は受け入れの記録の id。案の本文は出さない (design.md 1・2・3.1 章)。
3. レーンの付いた TUI (`yugao tui --lane`) から書くか受け入れたとき、変更のレーンが空ならそのレーンを付ける。`@` の頼みごとと同じ決まり (design.md 2.3)。
4. 行から本文を読む手順を文書に書く (design.md 3 章)。

## やらないこと

- 行に本文・スレッドの id・行の位置を出すこと。
- エージェントの発言を出来事にすること。
- 返信案の受け入れと、案を捨てたことを出来事にすること。
- リポジトリの外から動く `yugao agent messages` (design.md の Q1)。

## 影響

- `internal/domain/review`・`internal/store` (マイグレーション 1 つ、28 の見込み)・`internal/app`・`internal/readmodel`。`internal/tui` はレーンを渡すだけで、画面は変わらない。
- 文書: `docs/cli.md`・`docs/mcp.md`・`docs/usecases.md` と `docs/en/`、`list_events` と `yugao events` の説明文。
- 並行の変更: `pr-followup` の段 4 も表 `events` を作り直す (design.md 4 章)。
