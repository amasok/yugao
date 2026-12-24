# agent が答え終えたら番を戻し、agent の番でも確かめて進めるようにする (`turn-return`)

振る舞いを変える変更。Issue #254 に応える。store の形 (スキーマ) と、GitHub に送る前の守りは変えない。

## なぜ

PR を出す前の自分の変更で、`s` で渡したあと agent が会話で答えるだけで `request_review` を呼ばないと、番が agent のまま残る。その間は次のようになる。

- `P` (PR を出す確認の画面) と `s` (渡す) が使えず、`T` で取り戻す手間がかかる
- Web の承認・承認待ちの一覧・`yugao status` で、あなたの番として出ない
- `wait_for_review` が、答えるものが無いのにすぐ `your_turn` で返る

## 何を変えるか

1. PR を出す前の自分の変更では、agent の返事待ちのスレッドが無くなったら、自動であなたの番に戻す。会話で答えただけでも「答えた」と数える。
2. 自動で戻ったあとに来た `request_review` は、そのラウンドのまとめとして 1 回だけ受ける。
3. agent の番のときに TUI で `P`・`s`・`S` を押したら、断る代わりに「取り戻して進めますか」と y/N で確かめて進める。`S` は PR を出したあとの返信と、ほかの人の PR のレビューの両方。

## やらないこと

- ほかの人の PR と、PR を出したあとの変更で、番を自動で戻すこと。番と `s` の今の決まりを残す。
- 番とラウンドをやめること。スレッドの状態の決め方を変えること。
- `M` (merge) の確認の画面を、取り戻して開くこと。今までどおり理由を出す。
- Web・CLI・MCP に、取り戻す・渡す口を足すこと (ADR 0101・0112 のまま。design.md 6 章)。
- agent が「これから直します」と答えただけなのか、直し終えたのかを見分けること。

## 影響

- `internal/domain/review`・`internal/app`・`internal/readmodel`・`internal/tui`・`internal/cli`・`internal/mcpserver` (説明の文だけ)
- 文書 `docs/workflow.md`・`docs/tui.md`・`docs/cli.md`・`docs/mcp.md`・`docs/agents.md`・`docs/troubleshooting.md` と英語版、`docs/design/aggregates.md`、ADR 0104
