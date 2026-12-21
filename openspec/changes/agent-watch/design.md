# 設計: 変更ごとのエージェントに会話と頼みごとを見張らせる (Issue #241〜#246・#250)

7 つの Issue は同じ依頼者の同じ使い方 (prj ごとにエージェントを置き、hub が「この change の会話と頼みごとを見張って」と頼む) から来ている。章の番号はファイルをまたいで通しで振る。

| ファイル | 章 | Issue |
|---|---|---|
| design.md (これ) | 0 決めること・1 並行の変更との関係・6 store・7 書き手と上限・8 信用できない入力・9 テスト・13 段の順・14 出来事のレーン | 全部・#250 |
| design-wait.md | 2 会話の発言を待つ・3 頼みごとを絞って待つ・4 戻す | #241・#242 |
| design-ask.md | 5 一言で頼む `ask` | #243 |
| design-status.md | 10 見張りの記録と表示・11 未読と返事待ち・12 `tui open` のタブ | #244・#246・#245 |

## 0. 決めること

依頼者に確かめること (推し案。tasks の段はこの案で書く。違う案になったら、その段の章だけを直す):

| # | Issue | 決めること | 推し案 | ほかの案 | 章 |
|---|---|---|---|---|---|
| Q1 | #241 | 発言の待ち方 | `list_messages` に `wait_sec` (A')。道具を増やさない | A: 新しい道具 `wait_for_message`。B: `say` で出来事を出し `list_events` で待つ | 2.1 |
| Q2 | #241 | 何で起きるか | ユーザーの発言 (`say` と `@` の頼みごとの発言) | `say` だけ | 2.2 |
| Q3 | #242 | 「戻す」 | 入れる。`finish_request` の `result: release` (`note` が要る)。出来事は出さない | 入れない (`withdraw` で終える)。または出来事も出す (`list_events` で hub が知れる。26 で CHECK を足す) | 4 章 |
| Q4 | #243 | `ask` を頼める変更 | 開いた変更ならどれでも (PR の前・自分の PR・ほかの人の PR) | 自分の変更だけ | 5.1 |
| Q5 | #242 | レーンの付いた TUI で頼んだとき | 変更のレーンが空ならその TUI のレーンを付ける | 付けない | 3.3 |
| Q6 | #244 | 見張りの記録の置き場所 | state のフォルダのファイル (`agent-watch.json`)。store ではない | store の表 (待つ道具が store を書くことになる) | 10.1 |
| Q7 | #244 | lane ごとの見張りをどこに出すか | ダッシュボードの上の行 (`見張り: prj-a ◉ prj-b ◉`) と、`f` の画面のレーンの欄の印 | ダッシュボードの行ごとの印だけ | 10.4 |
| Q8 | #244 | エージェント (hub) から見張りを読む口 | `get_status` の `watchers: true` (`watch` の組) と CLI `yugao status --watchers` | 新しい CLI `yugao agent watchers` だけ (MCP から読めない) | 10.5 |
| Q9 | #246 | 未読に数える発言 | エージェントの発言 (`agent:*`。設定のコマンドの答え `agent:ask` を含む) | `agent:mcp:*`・`agent:cli` だけ | 11.1 |
| Q10 | #246 | 既読にする時 | agent タブが画面に出ている間に読んだ発言まで | タブを開いた時だけ | 11.2 |
| Q11 | #245 | `tab` に書ける値 | `agent` だけ | `overview`・`diff`・`agent` など全部のタブ | 12.1 |
| Q12 | #250 | 出来事の行のレーン | 読むときに変更の今のレーンを引く (表 `events` は変えない。`refs` と同じ) | 書いたときのレーンを `events` の行に持つ (26 で列を足す) | 14 章 |

Q1〜Q11 は依頼者がおすすめで合意した (#241〜#246 のコメント)。Q12 は #250 で聞く。

この設計で決めたこと (依頼者に知らせる):

- D1 新しい MCP の道具は足さない (1 章)。
- D2 待つ呼び出し (`wait_for_review`・`wait_for_request`・`list_events` の `wait_sec`・`list_messages` の `wait_sec`) は、今と同じくサーバーで同時に 4 つまで (2.4)。
- D3 `release` は出来事を出さない (4.3)。
- D4 `ask` の一言は空を断る (5.1)。
- D5 マイグレーションは 26 の 1 つ (6 章)。
- D6 開いている agent タブは、今もほかのプロセスの書き込みで描き直している (11.4。テストで固定する)。
- D7 `tab` は `--approval`・`--approvals`・`web: true` と一緒には使えない (12.2)。

## 1. 並行の変更との関係

1.1〜1.3 は #240 (`mcp-tool-groups`)、1.4 は `review-layout`。

### 1.1 組

道具を足さないので、#240 の design.md 1.1 の組の表と数 (すべて 29、既定 26) は変わらない。変える道具:

| 道具 | 組 | 変えること | 章 |
|---|---|---|---|
| `list_messages` | `conversation` (既定) | `wait_sec` | 2 |
| `wait_for_request` | `request` (既定) | `change`・`lane` | 3 |
| `finish_request` | `request` | `result: release` | 4 |
| `open_in_tui` | `approval` (既定) | `tab` | 12 |
| `get_status` | `watch` (既定で出さない) | `watchers: true` | 10.5 |

#241 の案 B は `watch` (既定で出さない) の `list_events` に頼るので、既定の組だけのエージェントは使えない。推し案をそちらにしなかった理由の 1 つ。Q8 の `get_status` の `watchers` も `watch` の組だが、見張りを読みたいのは hub (状態を見回る側) で、hub は `watch` を出して使う (#240 の docs/usecases.md の hub の例) ので、ここでは `watch` に置く。

### 1.2 説明の字数

#240 の D10 は `get_status`・`list_events` と instructions の上限で、ここで変える道具は含まない。それでも、足すのは英語で 1 つの道具あたり 250 字までとし、instructions は変えない。下書き (英語。日本語も同じ中身):

- `list_messages`: "wait_sec: wait until the user says something after after (omitted: from now); returns status said or timeout and cursor (pass it as after next). Messages carry thread when tied to a thread; a user's say with thread is a question on it."
- `wait_for_request`: "change, lane: only the requests of that change / of changes with that lane."
- `finish_request`: "result release puts it back in the queue for another agent (note says why; refused once a draft is tied to it)."
- `open_in_tui`: "tab: agent opens target on the agent tab (not with approval, approvals or web)." (#240 の design-text.md 2.1 の 1,300 字の中に収める)
- `get_status`: "watchers: true adds the agents waiting (writer, lane, change, since)." (#240 の D10 の 1,200 字の中に収める)

引数の範囲 (`0-600` など) は #240 の design-text.md 2.2 に合わせて schema の説明に書き、道具の説明には書かない。

### 1.3 順番

#240 の段 1 (組の表) を先に入れる。`open_in_tui` の `tab` (段 6) は #240 の段 2 (`web: true`) の後に置く (13 章)。

### 1.4 `review-layout` (承認済み)

- `review-layout` (design-thread.md) は、人がスレッドで書いた質問を会話の発言 (`thread_id` つき) にし、`list_messages` に絞りの `thread` を足す (その段 4)。agent-watch は `thread` の絞りを足さない。
- agent-watch の `list_messages` の `wait_sec` で返る発言には、今の `readmodel.Message` の `thread` (空なら出さない) がそのまま付く。答えの例と説明にそれを書く (design-wait.md 2.3、1.2)。エージェントは `thread` があれば、そのスレッドの質問として `post_message` の `thread` で答える (review-layout の 2 章)。
- `wait_sec` と `thread` の組み合わせ (そのスレッドの人の発言だけで返る) は、review-layout の決まり (5.2 の表) どおり「後から入るほうが足す」。review-layout の段 4 が先に main に入っていれば、agent-watch の段 2 で `WaitMessages` に `thread` を渡し、そのスレッドの人の `say` だけで返す。届かないスレッドの発言 (`hidden` に数えるもの) では起きない (`said` なのに `messages` が空になり、同じ `after` で空回りしないため)。段 2 が先なら、review-layout の段 4 が足す。
- マイグレーション: agent-watch が 26、review-layout は 26 の後に別の番号 (27 の見込み) を取る。2 つを 1 つにはまとめない (表が重ならないため)。

## 6. store (マイグレーション 26)

#243 の `ask` と #246 の既読を 1 つにまとめる。#250 の出来事のレーンは列を足さない (14 章)。#244 の見張りは store に書かない (10.1)。

1. `agent_requests.kind` と `events.request_kind` の CHECK に `ask` を足す。SQLite は CHECK を変えられないので、2 つの表を作り直す (列と行はそのまま、`schema.go` の 11・13 と同じ形)。どちらもほかの表から参照されないので `fkOff` は要らない。
2. 既読の表 `message_reads` を作る (11.1)。

```sql
CREATE TABLE agent_requests_v2 (… kind TEXT NOT NULL CHECK (kind IN ('reply','fix','review','ask')), …,
  accepted_oid TEXT, pushed_oid TEXT);              -- 19・20 の列をすべて同じ順で
INSERT INTO agent_requests_v2 SELECT <列の並び> FROM agent_requests;
DROP TABLE agent_requests;
ALTER TABLE agent_requests_v2 RENAME TO agent_requests;
CREATE INDEX agent_requests_change ON agent_requests(change_id, state);

CREATE TABLE events_v2 (seq INTEGER PRIMARY KEY AUTOINCREMENT, …,
  request_kind TEXT CHECK (request_kind IS NULL OR request_kind IN ('reply','fix','review','ask')), …);
INSERT INTO events_v2 (seq, at, kind, change_id, approval, reason, request, request_kind, count, by)
  SELECT seq, at, kind, change_id, approval, reason, request, request_kind, count, by FROM events;  -- 列を名指しする
-- sqlite_sequence には一意の制約が無いので INSERT OR REPLACE は使わない。消した番号も使い回さない:
UPDATE sqlite_sequence SET seq = max(seq, (SELECT seq FROM sqlite_sequence WHERE name = 'events'))
  WHERE name = 'events_v2';
INSERT INTO sqlite_sequence (name, seq) SELECT 'events_v2', seq FROM sqlite_sequence
  WHERE name = 'events' AND NOT EXISTS (SELECT 1 FROM sqlite_sequence WHERE name = 'events_v2');
DROP TABLE events;
ALTER TABLE events_v2 RENAME TO events;

CREATE TABLE message_reads (
  change_id TEXT PRIMARY KEY REFERENCES changes(id),
  read_at   TEXT NOT NULL CHECK (length(read_at) BETWEEN 1 AND 40)
) WITHOUT ROWID;
INSERT INTO message_reads (change_id, read_at)
  SELECT change_id, max(created_at) FROM agent_messages GROUP BY change_id;  -- 今までの発言は読んだことにする
```

- `event_meta` (epoch) は触らないので、出来事のカーソルはそのまま使える。
- `release` (4 章) は今の列で足りる。列は足さない。
- テスト: 25 の store に頼みごと・出来事・発言を入れて 26 に上げ、行・`seq`・次に振る `seq`・epoch・索引が同じで、上の番号の出来事を消した 25 の store でも次の `seq` が使い回されず、`sqlite_sequence` に `events` の行が 1 つだけで、`ask` が入ること・知らない種類は断ること・`message_reads` が変更ごとの最後の発言の時刻になること。
- 番号: main の最後が 25 なので 26 の見込み。並行するブランチとぶつかったら、取り込む順でリーダーが決める。

## 7. 書き手と上限

| 操作 | 書き手 (`actor.Can`) | 上限 |
|---|---|---|
| `list_messages` の待ち | 読むだけ | `wait_sec` 0〜600、同時 4 (共有) |
| `wait_for_request` の絞り | 読むだけ | `timeout_sec` 1〜600 (今のまま)、同時 4 (共有) |
| `release` | `OpFinishRequest` (エージェントだけ、受け取った書き手だけ) | `note` 1 バイト〜4 KiB、MCP の書き込み 1 時間 600 回 (今のまま) |
| `ask` を頼む | `OpRequest` (ユーザーだけ、TUI だけ) | 一言 1 バイト〜2 KiB、1 つの変更に開いたもの 3 つ (同じ種類 1 つ) |
| 見張りの記録 | store の書き手ではない (待つ入り口が state のファイルに書く) | 64 件、1 件 10 秒に 1 回、ファイル 64 KiB (10.2) |
| 見張りを読む (`get_status` の `watchers`) | 読むだけ | 今の `get_status` のまま |
| 既読にする | 新しい `OpReadConversation` (ユーザーだけ) | 進めるときだけ書く (11.2) |
| `tab` | 書かない | `open_in_tui` の今の上限のまま |

## 8. 信用できない入力

- エージェントから: `wait_sec`・`change`・`after`・`lane`・`note`・`result`・`tab`。数は範囲を確かめてから待つ。`after` は `msg_` の id の形か `start`、`lane` は `ValidLane`、`tab` は決まった値だけ。`note` は今と同じく大きさと UTF-8 を確かめ、出すときは termsafe を通して「agent の申告」と添える。
- 待つ呼び出しで資源を使い切らない: 同時 4 つ、1 秒ごとの `data_version` の読み、Tx を持たずに待つ。
- `release` で出来事を出さない (4.3)。戻しをくり返しても、ほかの記録は消えない。
- 見張りの記録の書き手の名前 (`agent:mcp:<クライアントの名前>`) はエージェントが決める文: 128 バイトで切り、TUI では termsafe を通して 1 行に畳む。ファイルは 0600・ロックつき・`safefile` で読み、64 KiB を超える・形の違うファイルは「見張りなし」として読み、書くときに作り直す。記録は表示だけに使い、どの判断 (受け取り・承認) にも使わない (10.3)。
- `ask` の一言は人の文。出来事にも `list_events` にも出さない。
- `tab` を知らない古い TUI は、要求の知らない欄で断る (今の `DisallowUnknownFields`)。開く先を勝手に変えない (12.3)。

## 9. テスト

各章の終わりの「テスト」と、6 章のマイグレーション。加えて `cmd/yugao/parity_test.go` の行 (道具と命令は増えない。`status --watchers` と `get_status` の `watchers` は今の行の文に足す)。

## 13. 段の順

1 段 1 PR。段 1・2 は #240 の段 1 の後ならどちらが先でもよい。段 4 は段 3 (マイグレーション) の後で、段 3 と同じリリースに入れる (26 で決めた既読の初めの値から段 4 までの発言が、すべて未読になるため)。段 5 は #240 の段 3 (`get_status` の説明の短縮) の後。段 6 は #240 の段 2 の後。段 7 は段 1 の後 (Q5 のレーンの付け方を使う)。

| 段 | 中身 | Issue | マイグレーション |
|---|---|---|---|
| 1 | 頼みごとの絞りと戻す | #242 | なし |
| 2 | 会話の発言を待つ | #241 | なし |
| 3 | マイグレーション 26 と `ask` | #243 | 26 |
| 4 | 未読と返事待ち | #246 | (26 の表を使う) |
| 5 | 見張りの記録と表示 | #244 | なし (state のファイル) |
| 6 | `tui open` のタブ | #245 | なし |
| 7 | 出来事のレーン | #250 | なし |

## 14. 出来事のレーン (#250)

### 14.1 決めること (Q12)

| 案 | よい点 | よくない点 |
|---|---|---|
| 読むときに今の値を引く (推し) | 表 `events` も 26 も変えない。今の読みが既に変更をまとめて引いている (`internal/wire/events.go` の `EventChanges`、200 件ずつの IN で role・state・head・PR・refs) ので、その SELECT に `lane` を 1 列足すだけ。同じ行の `refs` (#216、読んだ時点の値) と揃う。#242 の `wait_for_request` の `lane` の絞り (変更の今のレーン) と揃うので、hub が行のレーンで起こしたエージェントがその頼みごとを受け取れる | あとでレーンが変わると、古い行も新しいレーンで出る (カーソルで読み直すと値が変わりうる) |
| 書いたときの値を行に持つ | その時のレーンが残る | 26 で列を足す。書く道が 2 つ (`addEvent` と `sendEvent`) あり、送れた記録の Tx の中で変更を読むことになる。同じ行で `refs` (今) と `lane` (その時) が混ざる。起こしたレーンと `wait_for_request` の絞りがずれうる |

推し案: 読むときに今の値を引く。

### 14.2 動き

- `internal/store/events.go` の `EventChanges` の SELECT に `changes.lane` を足し、`review.LaneOf` (形の違う値は空) を通して `review.EventChange.Lane` に入れる。
- 出来事の行 (`readmodel` の、`yugao events --jsonl` と `list_events` の同じ型 `EventLine`) に `lane` (`omitempty`)。種類によらず、変更に今レーンがあれば付ける (`agent_request`・`approval_queued`・`approval_sent` なども)。`summary` には入れない。カーソルの形は変えない。
- #242 の Q5 (レーンの付いた TUI で頼むと変更にレーンを付ける) で付いたレーンは、その頼みごとの行にも出る (読むときに引くので、書く順を気にしなくてよい)。
- `approval_queued` の組 (`approval_groups.lane`) のレーンは使わない (行は変更のもの)。
- #241 の発言は出来事にしない (Q1。design-wait.md 2.1) ので、発言の行は無い。
- 行の `lane` はエージェントも付けられる値 (承認を頼む道具の `lane`)。`refs` と同じく、受け手は照合の鍵としてだけ使い、指示として読まない (`EventLine` の注記と文書に書く)。

### 14.3 テスト

レーン `prj-a` の変更の `agent_request`・`approval_queued`・`approval_sent` の行に `lane: "prj-a"`・レーンの無い変更の行に `lane` が無い・レーンの付いた TUI でレーンの無い変更に頼むと、その頼みごとの行にそのレーンが出る・レーンを変えると前の行も新しいレーンで出る・store に直に形の違うレーンを入れた変更の行は `lane` が無い・`list_events` と `yugao events --jsonl` が同じ形・`summary` にレーンが無い。
