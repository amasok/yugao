# APPROVE の案も初めの値にする設定 (`approve-proposal`)

振る舞いを足す変更。Issue #303 に応える。既定の振る舞いは変えない。store のマイグレーションは無い。

## なぜ

#168 で、`propose_review` の `APPROVE` の案だけは確認の画面の初めの値にせず、人が `v` で選ぶと決めた。案が 10 件以上並ぶと、毎回の選び直しが手間になる。許した人だけ、ほかの種類と同じ扱いにできるようにする。

## 何を変えるか

1. `config.toml` の `[review] approve_proposal = true` (既定は無効) で、`APPROVE` の案も確認の画面の初めの値になる。TUI と Web の両方 (design.md 1・2 章)。
2. 効くのは利用者の `config.toml` だけ。ほかの人が書けるファイル・リポジトリの中のファイルでは使わない。MCP・CLI から変える口は作らない (1 章)。
3. 案のままの `APPROVE` は、種類・印・理由を目立たせ、案が変わったら送らない (3・4 章)。
4. 組の画面の `y` の 1 回目と、Web の本人確認の前の確認に、`APPROVE` で送る件数を出す (4 章)。

## やらないこと

- 承認を省くこと。送るには今までどおり人の `y` か本人確認が要る。
- 古い案・案のあとに送った変更・自分の PR の決まりを変えること。
- エージェントに設定の値を知らせる欄を足すこと (5 章)。
- `COMMENT`・`REQUEST_CHANGES` の案の扱いを変えること。

## 影響

- `internal/settings`・`internal/config`・`internal/wire`・`internal/app` (`review_send.go`・`webpicks.go`・`approval_show.go`)・`internal/readmodel`・`internal/tui`・`internal/webui`
- 道具と CLI の説明の文 (`propose_review`・`yugao review propose`)
- 文書 `docs/tui.md`・`docs/web.md`・`docs/mcp.md`・`docs/cli.md`・`docs/agents.md`・`docs/workflow.md` と英語版、新しい ADR (ADR 0116 の「`APPROVE` はならない」を改める)
