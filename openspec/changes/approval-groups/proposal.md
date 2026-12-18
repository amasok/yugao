# 承認の組と理由 (`approval-groups`)

振る舞いを足す変更。Issue #213 に応える。形は Issue のコメントで合意した推し案 (1-A・2-B・3-A・4-B) に、asagao #294 (v0.13.0) にそろえる 2 点の変更 (理由は 500 文字・20 行、外せない組 `group`) を足したもの。

## なぜ

- hub から見ると、エージェントの 1 つの作業から yugao の承認が何件か出る (1 つの依頼の中で 2 つの PR に返事を送る、など)。人には、どれが 1 つの作業か分からない。
- 理由 (意図) を付けられるのは `propose_review` の `reason` (レビューの確認の画面) だけ。`respond_pr`・`publish_pr` などには「なぜそうしたいか」を付ける口が無い。
- web では複数の画面を 1 回の Touch ID で承認できるが、どれを 1 組にするかは人が選ぶ。

## 何を変えるか

1. **組を作る口** (エージェントの側。MCP と CLI でそろえる):
   - MCP: 新しい道具 `group_approvals` (`items: [{change, kind, group?}]` 1〜10 件、`reason?`)。答えは組の id (`grp_…`) と各件の画面。
   - CLI: `yugao approval group --file -` (同じ形の JSON。`--json` で同じ答え)。
   - 組は 1 つのリポジトリ (1 つの store) の中だけ。全部書けるか、何も書かないか。1 件でも開かない画面があれば、何件目かとわけを返して何も書かない。
   - 組は、作ったときの各画面の中身の指紋 (store と git だけで作る、エージェントが置いた中身) に結ぶ。GitHub は読まない。1 つの変更から 1 件。あとで中身が変わった画面は組から外れ、単独で出る。
2. **理由**: 組に 1 つ、任意。500 文字・20 行まで、超えたら断る (切らない)。C0 (改行・タブを除く)・DEL・C1 と正しくない UTF-8 は断る。作ったあとは変えない。1 件の組にすれば、どの承認の種類にも理由を付けられる。
3. **外せない組** (`group`): 各件に任意の文字列 (1〜64 文字の英数字と `-` `_` `.`)。同じ `group` の件は、人が 1 件を外すと一緒に外れ、戻すと一緒に戻る。
4. **人の側** (TUI と web だけ。MCP・CLI は読むだけ):
   - 一覧 (TUI のダッシュボードの 4 承認待ち・web の一覧) で、組ごとに見出しを付けて並べる。見出しに書き手・件数・理由の 1 行目・送った数 (「送った 1/2」)。
   - 組の画面で、件を外す・戻す (TUI は `x`・`u`。Ctrl+s は使わない)、残りをまとめて承認する (TUI は `y`、web は passkey 1 回)、組を捨てる (TUI は `d`。承認していない件のエージェントの案も捨てる)。
   - まとめての承認は 1 つの store の Tx で全部入るか、何も入らないか。送るのは今のまま変更ごと。
   - 組の中で待っている画面は単独では承認できない (外せば単独で承認できる。asagao と同じ)。
   - 各画面 (TUI の確認の画面・web の画面・`approval show`) の上に、組の帯と理由の枠を出す。
5. **読む口**: `approval list --json`・`list_approvals` の件に `group_id`・`group`・`has_rationale` (理由の文は出さない)。`approval show --json`・`get_approval` の画面に `approval_group` (理由の全文 `rationale`、仲間の件、外したか、中身が変わったか)。
6. **store**: マイグレーション 23 で表 `approval_groups`・`approval_group_items` を作る。

## やらないこと

- リポジトリをまたぐ組 (今は web の複数選択で足りる)。
- 組を開いて閉じる形 (`begin`/`end`)、あとから件を足す・理由を書き換える口。
- MCP・CLI からの承認・外す・捨てる (承認の道は人の入り口だけ、ADR 0101)。
- 承認待ちの中身の書き換え (asagao #294 の書き換えの部分は #213 の範囲外)。
- 送る途中の失敗の扱いを変えること (今のまま変更ごと。組の残りを止めない)。
- 理由を出来事 (`events`・`list_events`)・承認の記録・GitHub に出すこと。
- 組を作った・外した・捨てたことを出来事にすること。
- `propose_review` の `reason` (1,024 バイト) を変えること。

## 影響

- 仕様: 新しい `approval-groups`。`agent-interface` の道具の一覧 (28 → 29、`repos` があれば 30)。
- store: マイグレーション 23 (表 2 つ)。前の版の store は、今のとおり「古い版」として出す。
- app: 組を作る・外す・戻す・捨てる・まとめて承認する (`approvalCore.queueGroup`)、中身の指紋 (`app.GroupDigest`)、一覧と画面に組を載せる。
- actor の表: `group_approvals` (エージェントだけ)、`exclude_group_item`・`discard_group`・承認 (人だけ)。
- MCP: 道具 `group_approvals` (書き込みの回数に数える)。`--tool-prefix` の一覧と golden。
- CLI: `yugao approval group`。`approval list`・`approval show` の文と `--json` に欄が増える (版は 2 のまま、足すだけ)。
- TUI: ダッシュボードの 4 承認待ちの組の見出し、組の画面、確認の画面の組の帯と理由の枠。
- web: 一覧の組、外す・戻すの口、組のまとめての承認、画面の理由の枠。
- 文書: `docs/mcp.md`・`docs/cli.md`・`docs/tui.md`・`docs/web.md`・`docs/agents.md` と英語版、`CLAUDE.md` の道具の数。
