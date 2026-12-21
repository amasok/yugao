# 設計: 見張りの記録・未読と返事待ち・`tui open` のタブ (Issue #244・#246・#245)

design.md の続き。章の番号は design.md と通しで振る。

## 10. 見張りの記録と表示 (#244)

### 10.1 置き場所 (Q6)

待つ道具 (`wait_for_request`・`wait_for_review`・`list_messages` の `wait_sec`) は読む道具で、store を作らず書かない (`[mcp] repos` のほかのリポジトリは読むだけの面で開く。spec `agent-interface`)。見張りを store に書くと、この決まりを崩し、読むだけで開いた store に書くことになる。そこで、今の「エージェントが最後に来た時刻」(`agent-seen.json`、tui-redesign design-store.md 5 章) と同じく、yugao の state のフォルダのファイル `agent-watch.json` に書く。マイグレーションは要らない。

### 10.2 記録

```json
{"v":1,"watches":[
 {"scope":"acme/api","writer":"agent:mcp:claude-code","via":"wait_for_request",
  "lane":"prj-a","change":"","server_lane":"prj-a","since":"2026-12-21T10:00:00Z","until":"2026-12-21T10:05:00Z","ended":""}]}
```

| 欄 | 中身 |
|---|---|
| `scope` | リポジトリの `owner/name` (store の `repo_meta` から。読めなければ書かない) |
| `writer` | 待つ入り口の書き手 (`agent:mcp:<名前>`・`agent:cli`)。128 バイトで切る |
| `via` | `wait_for_request`・`wait_for_review`・`list_messages` (CLI は `agent wait`・`review wait`・`agent messages`) |
| `lane`・`change` | 絞り (無ければ空)。`change` は引いたあとの `chg_…` の id を書く (エージェントが渡した `pr:N`・ブランチの名前・id の頭のままにしない)。`wait_for_review` は `change` |
| `server_lane` | 起動の `yugao mcp --lane` (CLI は `YUGAO_LANE` を読まないので空)。絞りではなく、見え方の手がかり (10.4) |
| `since` | 待ち始めた時刻 |
| `until` | 待つ期限 (`since` + 待つ秒) |
| `ended` | 待ち終えた時刻 (まだなら空) |

- 鍵は (`scope`, `writer`, `lane`, `change`)。同じ鍵は上書きする。64 件を超えたら `since` の古いものから消す。
- 書くとき: 待ち始め (同じ鍵の記録が 10 秒以内に書かれていて終わっていなければ書かない) と、待ち終わり (始めを書いた呼び出しは、終わりも必ず `ended` を書く。始めを間引いた呼び出しは終わりも書かない)。落ちたときは `until` で切れる。どちらも失敗しても待つ呼び出しは止めない (ログにも出さない)。待つ呼び出しの答えは変わらない。
- ファイルは 0600、`filelock` で書き、`safefile` で 64 KiB まで読む。形の違うファイルは空として読み、次に書くときに作り直す。件ごとにも形を確かめ (`lane`・`server_lane` は `ValidLane`、`change` は `ValidID`、`scope` は `owner/name` の形、`via` は決まった値、時刻は読めて `since` ≤ `until`、`until` は `since` + 30 分まで)、合わない件は捨てる。
- 時計はサーバーの時計 (`Server.Now`・`app` の `now`)。
- 置き場所のポートは `app` に `WatchLog` (interface、`Mark(app.Watch)`・`Watches(scope)`) として置き、`wire` が `approvalkey` の隣の実装 (`internal/approvalkey/agentwatch.go`、新) を渡す。nil なら書かない (テストと、state のフォルダが無いとき)。

### 10.3 見張り中の決め方

ある変更 C (レーン L) を見張っている記録: 同じ `scope` で、`change` が C か、`change` が空で `lane` が空か L のもの (`lane` も `change` も空の記録は、そのリポジトリの全部を見張っている)。そのうち:

| 状態 | 条件 | 出し方 |
|---|---|---|
| 見張り中 | `ended` が空で `until` が今より後 | 見張り中: <書き手> (lane: L・N 秒前から) |
| 返事を書いている | `ended` が 2 分以内 (待ち終えて次の待ちに戻る前) | 見張り中: <書き手> (返事を書いています・N 秒前) |
| いない | ほか | 見張っているエージェントはいません (1 時間以内なら「最後: N 分前」) |

記録は表示だけに使う。受け取り・承認・送り出しの判断には使わない。

### 10.4 TUI (Q7)

agent タブの見出しの下に 1 行:

```
 5 agent ・ acme/api #42 limiter を足す
 見張り中: agent:mcp:claude-code (lane: prj-a・12 秒前から) ほか 1
 未読 2 ・ 返事待ち 3 分                       ← 11 章
```

ダッシュボードの上の行に、見張っているレーンを出す (見張り中と返事を書いているもの。4 つまで、ほかは `+N`)。レーンの数え方: `lane` があればそのレーン、`change` だけならその変更の今のレーン (無ければ出さない)、どちらも空なら「全体」(`server_lane` があれば「全体 (prj-a)」):

```
 yugao ・ 1 レビュー待ち 3  2 自分 5  3 予定 1  4 承認待ち 2   見張り: prj-a ◉ prj-b ◉ 全体 ◉
```

`f` の画面の 4 承認待ちのレーンの欄で、見張りのあるレーンに `◉` を付ける。ダッシュボードは 1 秒ごとの見回りのときにファイルを読み直す (変わった時刻を `Lstat` で見て、変わったときだけ読む)。

### 10.5 MCP・CLI (Q8)

hub はふつう MCP で動くので、MCP からも読めるようにする。道具は足さず、`get_status` に `watchers: true` (`watch` の組。既定では出さないが `--tools` で出せる)、CLI は `yugao status --watchers [--json]` を足す。どちらもそのリポジトリ (`repo` を省けば今の `get_status` と同じ範囲、外では許したもの・登録したすべて) の記録を 10.3 の状態つきで、読むだけで返す。`get_status` の説明に足すのは英語で 1 文 (100 字ほど) にし、#240 の段 3 の `get_status` の上限 1,200 字の中に収める (段 5 を #240 の段 3 の後にする)。答えの `watchers` は `watchers: true` のときだけ出す:

```json
{"schema_version":1,"watchers":[{"repo":"acme/api","writer":"agent:mcp:claude-code","via":"wait_for_request",
 "lane":"prj-a","change":"","state":"watching","since":"…","until":"…"}]}
```

### 10.6 テスト

待ち始めと終わりの記録・10 秒の間引き・64 件・壊れたファイル・大きすぎるファイル・シンボリックリンク・書き手の名前の制御文字・10.3 の 3 つの状態と合い方 (変更・レーン・全体)・ほかのリポジトリの記録を出さない・書けなくても待つ呼び出しは同じ答え・TUI の見出しとダッシュボードの上の行・`status --watchers --json` と `get_status` の `watchers: true` が同じ形・`watchers` なしでは今と同じ答え。

## 11. 未読と返事待ち (#246)

### 11.1 数え方 (Q9)

- 既読の位置は store の `message_reads.read_at` (変更ごとに 1 つ、design.md 6 章)。
- 未読: その変更の発言のうち、種類が `say` で書き手がエージェント (`agent:*`) で `created_at` が `read_at` より後のもの。提案を捨てた・受け入れた・直した記録 (`discarded`・`accepted`・`edited`。`keepProposal` が書き手をエージェントにして積む) は人の操作なので数えない。`message_reads` の行が無い変更は、全部を未読とする (26 の後に作られた変更の初めの返事も数える)。
- 返事待ち: 人の `say`・`request` の最新が、エージェントの `say` の最新より後のとき、その人の発言の時刻から。エージェントが `say` すれば消える (提案の記録では消えない)。

ダッシュボードの行の元は `store.ReadOnly.CrossSummary` (`internal/store/readonly.go`) で、`BoardItem` は通らない。そこで `readonly.go` の `crossColumns` に `agent_messages` (`change_id`・`author`・`kind`・`created_at`) と `message_reads` を足し、`crossCounts` で変更ごとに 2 つを数え (`agent_messages(change_id, created_at)` の索引)、`review.CrossChange` → `readmodel.CrossRow`・`TheirsRow` (`CrossRowOf`) → `DashRows` → `DashRow` と写す (欄は `Unread int`・`AwaitingSince *time.Time`、JSON は `unread,omitempty`・`awaiting_since,omitempty`)。他人の PR の行にも付ける。agent タブの見出しは `Overview` に同じ 2 つと既読の時刻 `ReadAt` を足して使う (`app.Query.Overview`)。

### 11.2 既読にする (Q10)

- 新しいユースケース `Review.ReadConversation(ctx, by, change, upTo time.Time)`。`actor.OpReadConversation` (ユーザーだけ) を表に足す。
- `read_at` を `upTo` に進めるときだけ書く (`INSERT … ON CONFLICT DO UPDATE SET read_at = excluded.read_at WHERE excluded.read_at > read_at`)。戻さない。進めないときは書かないので、書き込み → `data_version` → 読み直し → また書く、の輪にならない。
- TUI は、agent タブが画面の一番上に出ていて会話を読み終えたとき (`gotConv`)、読んだ最後のエージェントの `say` の `created_at` が `Overview.ReadAt` より後のときだけ、それを `upTo` にして呼ぶ。下書き・提案の欄を見ているときも同じ (同じタブのため)。
- 結果は書き込みの `doneMsg` ではなく、読み直しをしない専用のメッセージ (`readMsg`) で受け、`Overview.ReadAt` と見出しの数だけをその場で直す。`doneMsg` は成功すると必ず `reload` を呼ぶので、そこを通すと「読み直し → `gotConv` → 既読 → 読み直し」の輪になる。
- web・CLI・MCP は既読にしない。

### 11.3 表示

```
 2 自分
   ● #42  limiter を足す            ✉2  ⏳3分   …
```

- ダッシュボードの行: 未読があれば `✉N` (99 まで、それより多ければ `✉99+`)、返事待ちなら `⏳<経った時間>`。
- agent タブの見出しの下 (10.4 の行の次): 「未読 2 ・ 返事待ち 3 分」。どちらも無ければ出さない。
- タブの数 (`5 agent (N)`) は今のまま提案の数。未読は見出しの行に出す。
- 絵文字を出せない端末のための置き換え (`glyph.go`) に `✉`→`m`、`⏳`→`w` を足す。

### 11.4 描き直し (D6)

確かめた今の動き: TUI は 1 秒ごとに `data_version` を読み (`tui.go` の `dvMsg`)、変わると `reload` で概要を読み直し、概要が来ると `ovGen` を進めて `loadConv` で会話・下書き・頼みごとを読み直す (`agent.go` の `convKey` は変更と `ovGen`)。だから開いている agent タブは、ほかのプロセスの `post_message` から 2 秒ほどで描き直されている。この動きを変えずに、テスト (`post_message` を別の接続で書き、タブを開いたままの TUI の行に出る) で固定する。

### 11.5 MCP・CLI

人の読んだ印なので、エージェントの道具には出さない。`agent messages --json`・`list_messages` は変えない。`status --json`・`get_status` の変更の行にも出さない (parity の行の `why`: 「人の読んだ印」)。

### 11.6 テスト

未読の数 (エージェントの発言だけ・`read_at` の後だけ・行の無い変更)・返事待ちの出る・消える・既読は進めるときだけ書く (同じ値で 2 回呼んで `data_version` が 1 回だけ変わる)・エージェントの書き手では断る・タブが上にあるときだけ既読にする・ダッシュボードの印・11.4 の描き直し・マイグレーションの初めの値。

## 12. `tui open` のタブ (#245)

### 12.1 引数 (Q11)

- CLI: `yugao tui open <target> --tab agent`。
- MCP: `open_in_tui` の `tab: "agent"`。
- 値は `agent` だけ (ほかは引数のエラー / 終了コード 2)。値を増やすときは同じ欄に足す。

### 12.2 組み合わせ (D7)

| 一緒に | 動き |
|---|---|
| `target` (`<owner/name>:<change>` か `<owner/name>#<番号>`) | その変更を agent タブで開く (`#<番号>` は今と同じく取り込んだ変更を引く) |
| `--approval` / `approval` | 断る (確認の画面はタブを持たない) |
| `--approvals`・`--approvals-lane` / `approvals`・`approvals_lane` | 断る |
| `web: true` (#240 段 2) | 断る (#240 の design-text.md 1.1 の「web は target・repo とだけ」に `tab` も入る) |
| `--to`・`lane`・`to_pid` | 今と同じ (どの TUI に届けるか) |
| `target` なし | 断る |

### 12.3 届け方

- `tuiopen.Place` に `Tab string` を足し、要求の行に `tab` (`json:"tab,omitempty"`)。TUI の側は `agent` だけを受け、ほかは新しい印 `bad_tab` (`RefBadTab`) で断る (古い TUI の `bad` と見分けるため)。
- `tab` を知らない古い TUI は、要求の知らない欄で断る (`DisallowUnknownFields`)。呼ぶ側はその答えを今の `refused` として返し、`detail` に `old_tui` を入れる (古い TUI に概要で開かせない)。
- TUI は今と同じく表示を移さず、下の行の右に印を出す。`ctrl+o` で移ると、その変更を agent タブで開く (`m.open(id)` の代わりに `m.newTabs(tabAgent)`)。印の文に「(agent)」を添える。
- 答えの形は変えない (`yugao tui open --json` と `open_in_tui` は同じ)。

### 12.4 テスト

`--tab agent` で届いた印と `ctrl+o` で agent タブ・`#<番号>`・組み合わせの断り (CLI の終了コード 2 と MCP の引数のエラー)・知らない値・古い TUI (`tab` を断る偽) の `old_tui`・`web: true` と `tab`。
