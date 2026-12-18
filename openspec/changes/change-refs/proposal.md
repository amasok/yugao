# 変更に外の参照 (`prj`・`asagao`) を付ける (`change-refs`)

振る舞いを足す変更。Issue #216 に応える (ラベルの形は案 A でキーを `prj`・`asagao` に、付け方は案 A + B。Issue のコメントで質問者と合意済み)。

## なぜ

- hub の見回りは、yugao の出来事を prj ごとに振り分ける。今の手がかりはリポジトリ・PR の番号・変更の 3 つだけ。
- PR に結ばれていない変更では PR の番号が出ず、振り分けられない。これがいちばん困っていること。
- 1 つのリポジトリに複数の prj が乗ると、リポジトリでは振り分けられない。
- prj ごとの作業は asagao のローカルのプロジェクトで管理しており、yugao の変更から asagao のタスクを指す道がない。

## 何を変えるか

1. **変更の参照**: 変更 (`changes` の 1 行) に、キーが決まった値を 2 つまで持たせる。各キー 1 つまで。
   - `prj`: 英小文字・数字・`.`・`_`・`-`、1〜64 字、先頭は英小文字か数字。
   - `asagao`: asagao のタスク。Asana のタスクの gid (数字 1〜20 桁) か、asagao のローカルのタスク `desk:<英小文字・数字の 1〜32 字>`。
   - 形だけを確かめ、asagao にあるかは確かめない。形に合わないものは断る (切ったり直したりしない)。
2. **付ける口** (TUI・CLI・MCP でそろえる):
   - MCP: 新しい道具 `set_change_refs` (`change`・`prj`・`asagao`)。
   - CLI: `yugao review refs [<change>] [--prj <値>] [--asagao <値>]` (空の値で外す)。
   - TUI: 変更の概要に参照を出し、`R` で直す (Ctrl+s を使わない)。
3. **人の値を守る**: 人が TUI で付けたキーの値は、エージェント (MCP・CLI) からは変えられない。人が外したキーは「人が空にした」状態として残り、エージェントからは付けられない。付け直すのは人 (TUI) だけ。
4. **出す所**:
   - `yugao events` / `list_events` の行に `prj`・`asagao` (無ければ出さない)。表 `events` は変えず、読んだ時点の変更の値を出す。
   - `get_status`・`status --json` の変更の行。
   - `get_review`・`review show` (と、同じ型を返す変更の一覧)。だれが付けたか (`prj_by`・`asagao_by`) も出す。
   - 頼みごと (`wait_for_request`・`take_request`・`yugao agent list|wait|take`) には別に付けず、その変更の値を出す。
5. **store**: `changes` に列を 4 つ足すマイグレーション 1 つ (22 番の見込み)。形は CHECK でも確かめる。

## やらないこと

- PR の本文の `Refs:` などから値を読むこと。PR の本文はほかの人も書ける文で、yugao は他者の文から値を作らない。
- asagao・Asana に問い合わせて、タスクがあるか確かめること。Asana の URL を作ること (hub が asagao から引く)。
- 自由なキーや、3 つ目のキー。頼みごとに別の値を持たせること。
- 出来事を書いた時点の値を残すこと (`events` の表は変えない)。付け直すと、前の行も新しい値で出る。
- 付けた・外したことを出来事にすること。
- ダッシュボードの行や絞り込みに参照を出すこと。
- yugao web (承認の画面) で付けること。
- store のファイルを直接書き換えることへの守り (参照は振り分けの手がかりで、送り出しや承認には使わない)。

## 影響

- 仕様: 新しい `change-refs`。`event-feed` に、行に参照を出す決まりを足す。`agent-interface` の道具の一覧 (26 → 27)。
- store: マイグレーション 1 つ (`changes` に `prj`・`prj_by`・`asagao`・`asagao_by`)。`hub-feed` (#214・#215) はマイグレーションを持たない。
- MCP: 道具 `set_change_refs` を 1 つ足す (書き込みの回数に数える)。`--tool-prefix` の名前の一覧と golden。
- CLI: `yugao review refs`。`review show --json`・`status --json`・`events --jsonl` に欄が増える (消す・名前を変える欄はない)。
- TUI: 概要の 1 行と `R` の入力欄。
- 文書: `docs/cli.md`・`docs/mcp.md`・`docs/tui.md`・`docs/agents.md` と英語版、`CLAUDE.md` の道具の数。
