# 見直しで要らなくなった行の案を、エージェントが取り下げられるようにする (`withdraw-proposals`)

振る舞いを変える変更。Issue #316 の 1 と 2 に応える。store の移行が 1 つある (34 の見込み)。GitHub に送る前の守りは変えない。

## なぜ

ほかの人の PR のレビューをエージェントに頼み、PR が更新されたあとにもう一度頼むと、前の版に付けた行のコメントの案が、直って要らなくなっていても受け入れ待ちのまま残る。エージェントは要らないと分かっていても捨てられないので、人が 1 件ずつ確かめて `x` を押している。

## 何を変えるか

1. PR が更新されたあとの見直しでだけ、エージェントが、自分が前に置いた行のコメントの案を理由つきで取り下げられる。MCP は `draft_reply` の `discard`・`reason`、CLI は `yugao thread draft-reply --discard`。
2. 取り下げた案は消さず、agent タブに畳んで残す。元の文と理由を読め、`u` で受け入れ待ちに戻せる。戻せるのは人だけで、戻した案をエージェントはもう取り下げられない。
3. `take_request` の結果で、取り下げられる案があることをエージェントに知らせる。
4. 概要と、レビューを送る確認の画面に、取り下げた案の件数を出す。PR が更新されても、次にレビューの送り出しを承認するまで残る。

## やらないこと

- 人が受け入れた案・直した案・人の下書きへの「取り下げの提案」(Issue の 3。別の Issue)。そのための列や状態も入れない。
- GitHub のスレッドへの返信案・レビュー全体のコメント・対応案・レビューの種類の案・自分の PR の案の取り下げ。
- エージェントが戻すこと・別の書き手の案を取り下げること。まとめて取り下げる・まとめて戻す操作。
- Web と Chrome の拡張に、取り下げた案の一覧や戻す操作を足すこと。
- 案が要らなくなったかを yugao が判断すること。

## 影響

- `internal/domain/actor`・`internal/domain/review`・`internal/store` (移行 34)・`internal/app`・`internal/readmodel`・`internal/mcpserver`・`internal/cli`・`internal/tui`
- ADR 0121 (新)、ADR 0101・0104 に注記、`docs/tui.md`・`docs/mcp.md`・`docs/cli.md`・`docs/agents.md`・`docs/usecases.md` と英語版、`docs/design/aggregates.md`・`glossary.md`
