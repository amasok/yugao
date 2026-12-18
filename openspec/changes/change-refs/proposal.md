# 変更に外の参照 (好きなキーと値) を付ける (`change-refs`)

振る舞いを足す変更。Issue #216 に応える。付け方は案 A + B (Issue のコメントで質問者と合意済み)。ラベルは、#216 の最初の案のとおり、好きなキーを付けられる形にする (`prj=prj-security`・`asana=<URL>` など。2026-12-18 にユーザーが決めた)。

前の設計 (キーを `prj`・`asagao` の 2 つに決め打ち) の段階 1・2・5 は main に入っているが、リリースも push もしていないので作り直す (tasks.md の段階 1・2)。

## なぜ

- hub の見回りは、yugao の出来事を prj ごとに振り分ける。今の手がかりはリポジトリ・PR の番号・変更の 3 つだけ。
- PR に結ばれていない変更では PR の番号が出ず、振り分けられない。これがいちばん困っていること。
- 1 つのリポジトリに複数の prj が乗ると、リポジトリでは振り分けられない。
- prj ごとの作業は asagao・Asana など人によって違う所で管理しており、yugao の変更から指す先 (キー) も人によって違う。yugao が決めたキーだけでは足りない。

## 何を変えるか

1. **変更の参照**: 変更 (`changes` の 1 行) に、キーと値の組を 8 つまで持たせる。キーごとに値は 1 つ。
   - キー: 英小文字で始まり、英小文字・数字・`_`・`-` の 1〜32 字 (`prj`・`asana`・`jira-key`)。
   - 値: 空白を含まない ASCII の印字できる字 (`!`〜`~`) の 1〜200 字。URL も入る。制御文字・改行・空白・ASCII の外の字 (双方向制御の字を含む) は入らない。
   - キーごとの特別な形 (asagao の gid など) は持たない。形だけを確かめ、指す先があるかは確かめない。形に合わないものは断る (切ったり直したりしない)。
2. **付ける口** (TUI・CLI・MCP でそろえる):
   - MCP: 新しい道具 `set_change_refs` (`change`・`refs: {キー: 値 | ""}`)。欄の無いキーは触らず、`""` は外す。
   - CLI: `yugao review refs [<change>] [--set <キー>=<値>]... [--unset <キー>]... [--json]`。
   - TUI: 変更の概要に参照を出し、`R` で行を足す・直す・外す (Ctrl+s を使わない)。
3. **人の値を守る** (キーごと): 人が TUI で付けたキーの値は、エージェント (MCP・CLI) からは変えられない。人が外したキーは「人が空にした」状態として残り、エージェントからは付けられない。付け直す・守りを解くのは人 (TUI) だけ。
4. **出す所**:
   - `yugao events` / `list_events` の store の行に `refs` (無ければ出さない)。表 `events` は変えず、読んだ時点の変更の値を出す。GitHub の行には出さない。
   - `get_status`・`status --json` の変更の行に `refs`。
   - `get_review`・`review show` (と、同じ型を返す変更の一覧) に `refs` と、だれが付けたか (`refs_by`)。
   - 頼みごと (`wait_for_request`・`take_request`・`yugao agent list|wait|take`) には別に付けず、その変更の `refs` を出す。
5. **store**: 新しい表 `change_refs` を作るマイグレーション 22 (main にある、`changes` に列を足す 22 を中身ごと置き換える)。形は CHECK でも確かめる。

## やらないこと

- PR の本文の `Refs:` などから値を読むこと。PR の本文はほかの人も書ける文で、yugao は他者の文から値を作らない。
- 値の指す先 (asagao・Asana・URL) に問い合わせること。URL を開くこと・リンクにすること。
- キーごとの形の決まり、決まったキーの一覧、キーの名前の付け替え。
- 頼みごとに別の値を持たせること。
- 出来事を書いた時点の値を残すこと (`events` の表は変えない)。付け直すと、前の行も新しい値で出る。
- 付けた・外したことを出来事にすること。
- ダッシュボードの行や絞り込みに参照を出すこと。
- yugao web (承認の画面) で付けること。
- store のファイルを直接書き換えることへの守り (参照は振り分けの手がかりで、送り出しや承認には使わない)。

## 影響

- 仕様: 新しい `change-refs`。`event-feed` に、行に参照を出す決まりを足す。`agent-interface` の道具の一覧 (26 → 27)。
- store: マイグレーション 22 を置き換える (表 `change_refs`)。`hub-feed` はマイグレーションを持たない。
- main のコード: 前の設計の `review.Refs` (2 つの欄)・`Tx.SetRefs`・`Review.SetRefs`・`ChangeSummary`/`CrossRow`/`Request` の `prj`・`asagao` 欄・TUI の参照の入力欄を作り直す。
- MCP: 道具 `set_change_refs` を 1 つ足す (書き込みの回数に数える)。`--tool-prefix` の名前の一覧と golden。
- CLI: `yugao review refs`。`review show --json`・`status --json`・`events --jsonl` に欄が増える (消す・名前を変える欄はない。リリース済みの欄には触らない)。
- TUI: 概要の 1 行と `R` の参照の画面。
- 文書: `docs/cli.md`・`docs/mcp.md`・`docs/tui.md`・`docs/agents.md` と英語版、`CLAUDE.md` の道具の数。
