# 受け入れ済みの行の案に、エージェントが取り下げを提案できるようにする (`withdraw-accepted`)

振る舞いを変える変更。Issue #318 (#316 の要望の 3) に応える。store の移行が 1 つある (35)。GitHub に送るものを決めるのは、今までどおり人だけ。

## なぜ

ほかの人の PR が更新されて見直しを頼むと、エージェントは、人が受け入れてまだ送っていない行の案がもう要らないと分かっても、伝える決まった方法が無い (`draft_reply` の `discard` は断られる)。人が 1 件ずつ見比べて外すことになり、気づかずに送ると的外れなコメントが相手に届く。

## 何を変えるか

1. 見直しの中で、エージェントが `draft_reply` の `discard` を、自分が前の版に書いて人が受け入れた案に使うと、断らずに**取り下げの提案** (理由つき) として残す。下書きは変わらず、送るに入ったまま。CLI の `yugao thread draft-reply --discard` も同じ。
2. agent タブの段「取り下げの提案」で理由を読み、`w` でまとめて、`x` で 1 件だけ取り下げ、`u` で残す。取り下げた案は、今の「見直しで取り下げた」の段から戻せる。
3. 送る前の確認で、提案のある行に印と理由を出し、`w` でまとめて取り下げられる。提案のある行を入れたまま `y` を押すと、1 度だけ確かめる。
4. 画面が見せていない提案があれば、承認しても何も送らない。

## やらないこと

- 人が書いた・直した下書き、GitHub のスレッドへの返信、レビュー全体のコメント、対応案、自分の PR の案への提案。
- エージェントが下書きを消す・外す・送るの初めの選びを変えること。提案をエージェントが取り消す・書き直すこと。
- MCP の新しい道具。instructions の変更。
- Web・Chrome の拡張・CLI から提案に答えること (Web には印と件数だけを出す)。
- 組の画面で提案に答えること (件数を出すだけ)。
- 取り下げた案を、受け入れ済みの状態に戻すこと。

## 影響

- `internal/domain/actor`・`internal/domain/review`・`internal/store` (移行 35)・`internal/app`・`internal/readmodel`・`internal/mcpserver`・`internal/cli`・`internal/tui`・`internal/webui`
- ADR 0122 (新)、ADR 0101・0121 に注記、`docs/tui.md`・`docs/mcp.md`・`docs/cli.md`・`docs/agents.md`・`docs/usecases.md` と英語版、`docs/design/aggregates.md`・`glossary.md`
