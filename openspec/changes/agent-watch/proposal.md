# 変更ごとにエージェントを置いて、会話と頼みごとを見張らせる (`agent-watch`)

振る舞いを変える変更。Issue #241〜#246・#250 に応える。7 つとも同じ依頼者で、「prj (変更) ごとにエージェントを 1 つ置き、hub がそのエージェントに『この change の会話と頼みごとを見張って』と頼む」使い方から来ている。

## なぜ

- **#241**: TUI の agent タブの `i` で書いた発言 (`say`) では、`wait_for_request`・`wait_for_review` のどちらも返らない。エージェントは `list_messages` を `after` 付きで何度も読むしかない。
- **#242**: `wait_for_request` はリポジトリ全体の `queued` を待つ。ほかの変更の頼みごとが `queued` のまま残っていると、自分の変更だけを見張りたいエージェントは待たずにすぐ返り続ける (空回り)。また、受け取った頼みごとを「自分の担当ではない」と戻す口が無い (`withdraw` は終わりとして見える)。
- **#243**: 頼みごとは PR のある変更にしか積めない (`ErrRequestNoPR`)。「PR を出す」承認を待っている自分の変更に「説明を直して」「コミットを分けて」と頼む口が無い。
- **#244**: 待っているエージェントは何も記録しないので、人は誰かが見張っているか (どのレーン・変更か) が分からない。見張りの無いレーンに話しかけても返事が来ない理由が見えない。
- **#245**: `yugao tui open` で変更を開くとき、agent タブを指定できない。hub から開いてすぐ話したいときに 1 キー要る。
- **#246**: エージェントの返事に未読の印が無く、ほかの画面にいると気づけない。人が最後に書いたあと返事がまだ無いことも分からない。

## 何を変えるか

1. **会話の発言を待つ** (design.md 2 章、#241): 新しい道具は足さず、`list_messages` に `wait_sec` (0〜600) を足す。`wait_sec` が 0 より大きいと、`after` (省けば呼んだ時点の最後の発言) より後に**ユーザーの**発言 (`say` と、`@` の頼みごとが会話に残す発言) が来るまで待つ。答えに `status` (`said`・`timeout`) と次に渡す `cursor` を足す。CLI は `yugao agent messages --wait <秒>`。`@` の頼みごとも会話の発言になるので、この 1 つで「話しかけられた」と「頼まれた」の両方を待てる。
2. **頼みごとを変更とレーンで絞って待つ** (design.md 3 章、#242): `wait_for_request` に `change` と `lane` (どちらも任意) を足す。指定したら、それに合う `queued` だけで返る。CLI は `yugao agent wait [<change>] [--lane <レーン>]`。レーンの付いた TUI (`yugao tui --lane`) で人が頼んだときは、変更のレーンが空ならその TUI のレーンを付ける (承認待ちと同じ決まり)。
3. **受け取った頼みごとを戻す** (design.md 4 章、#242): `finish_request` の `result` に `release` を足す。頼みごとは `queued` に戻り、ほかのエージェントが受け取れる。`note` (なぜ戻すか) が要り、TUI に「戻された」と出す。その頼みごとに結んだ下書き・提案があるときは断る。CLI は `yugao agent finish --result release`。
4. **一言で頼む `ask`** (design.md 5 章、#243): 頼みごとの種類 `ask` を足す。スレッドを取らず、一言 (1 バイト〜2 KiB、空は断る) だけ。PR の前の変更を含む、開いたどの変更にも頼める。TUI は `@` の画面に `a 一言で頼む` を足し、PR の前の自分の変更では `a` だけを出す。`wait_for_request`・`take_request`・`finish_request` で今の種類と同じく扱う。
5. **見張りの記録と表示** (design-status.md 10 章、#244): 待つ呼び出し (`wait_for_request`・`wait_for_review`・`list_messages` の `wait_sec` と同じ CLI) が、書き手・レーン・変更・待ち始めと期限を、state のフォルダの `agent-watch.json` に残す (読む道具は store に書かないため、`agent-seen.json` と同じ置き場所)。agent タブの見出しに「見張り中: <名前> (lane・N 秒前から)」/「見張っているエージェントはいません」、ダッシュボードの上の行に見張っているレーンを出す。エージェント (hub) は `get_status` の `watchers: true` (`watch` の組) と CLI `yugao status --watchers` で読む。
6. **未読と返事待ち** (design-status.md 11 章、#246): 変更ごとの既読の時刻を store に持ち、エージェントの発言の未読の数と「返事待ち」(最後の発言が人) を、ダッシュボードの行と agent タブの見出しに出す。agent タブが出ている間に読んだところまで既読にする。開いている agent タブは今もほかのプロセスの書き込みで描き直しているので、テストで固定する。
7. **`tui open` のタブ** (design-status.md 12 章、#245): `yugao tui open <target> --tab agent` と `open_in_tui` の `tab: "agent"`。確認の画面 (`--approval`)・4 承認待ち・`web: true` とは一緒に使えない。
8. **store** (design.md 6 章): マイグレーション 26 の 1 つで、`agent_requests.kind` と `events.request_kind` の CHECK に `ask` を足し (表の作り直し)、`events` に `lane` の列を足し、既読の表 `message_reads` を作る。`review-layout` のマイグレーションは 26 の後に別に取る。
9. **出来事のレーン** (design.md 14 章、#250): `events` の行に、書いたときの変更のレーン (`lane`) を持たせ、`yugao events --jsonl`・`list_events` に出す。hub は行のレーンで起こす作業場を決められる。
10. **文書**: `docs/mcp.md`・`docs/agents.md`・`docs/cli.md`・`docs/tui.md`・`docs/usecases.md` (見張りの例) と英語版。

## やらないこと

- 新しい MCP の道具。`list_messages`・`wait_for_request`・`finish_request`・`open_in_tui` の引数と値を足すだけで、#240 (`mcp-tool-groups`) の組と道具の数は変えない (design.md 1 章)。
- 会話の発言を出来事 (`list_events`) に出すこと (#241 の案 B)。`list_events` は既定で出さない組 (`watch`) にあり、出来事の表のマイグレーションが要るため (design.md 2.1)。
- `release` で出来事を出すこと。戻した頼みごとは `queued` に戻り、待っているエージェントの `wait_for_request` がそのまま拾う (design.md 4.3)。
- エージェントが頼みごとを作ること。`ask` を含め、頼めるのは人 (`user:*`) だけ。
- CLI から人が頼むこと (今も TUI だけ)。
- 見張りの記録を store に書くこと、それで受け取りや承認を変えること (表示だけ)。
- 既読・未読をエージェントの道具に出すこと (人の読んだ印)。

## 影響

- `internal/approvalkey` (`agentwatch.go`)、`internal/tuiopen` (`Place.Tab`)、`cmd/yugao/tui_open.go` (`--tab`)、`internal/domain/actor` (`OpReadConversation`)、`internal/domain/review` (`RequestAsk`・`NewRequest`・`FinishRelease`・`CheckRelease`)、`internal/app` (`Query.Messages` の待ち・`WaitRequests` の絞り・`Review.Finish` の戻す・`Review.Request` のレーン)、`internal/store` (マイグレーション 26・`ReleaseRequest`・既読・横断の読みの数)、`internal/readmodel` (`Messages.Status`・`Cursor`)、`internal/mcpserver` (入力と説明)、`internal/cli` (`status --watchers`・`agent messages --wait`・`agent wait [<change>] --lane`・`agent finish --result release`)、`internal/tui` (`@` の画面・4 承認待ちの行)、`cmd/yugao/parity_test.go` (行の文)。
- 既存の呼び方は変わらない (`wait_sec`・`change`・`lane` を省けば今と同じ)。
- #240 の段 1 が先に入る前提で、説明の字数は design.md 1.2 の範囲に収める。`open_in_tui` の `tab` は #240 の段 2 (`web: true`) の後。
