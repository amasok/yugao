# 設計: 変更ごとのエージェントに会話と頼みごとを見張らせる (Issue #241〜#246)

6 つの Issue は同じ依頼者の同じ使い方 (prj ごとにエージェントを置き、hub が「この change の会話と頼みごとを見張って」と頼む) から来ている。章の番号はファイルをまたいで通しで振る。

| ファイル | 章 | Issue |
|---|---|---|
| design.md (これ) | 0 決めること・1 #240 との関係・6 store・7 書き手と上限・8 信用できない入力・9 テスト・13 段の順 | 全部 |
| design-wait.md | 2 会話の発言を待つ・3 頼みごとを絞って待つ・4 戻す | #241・#242 |
| design-ask.md | 5 一言で頼む `ask` | #243 |
| design-status.md | 10 見張りの記録と表示・11 未読と返事待ち・12 `tui open` のタブ | #244・#246・#245 |

## 0. 決めること

依頼者に確かめること (推し案。tasks の段はこの案で書く。違う案になったら、その段の章だけを直す):

| # | Issue | 決めること | 推し案 | ほかの案 | 章 |
|---|---|---|---|---|---|
| Q1 | #241 | 発言の待ち方 | `list_messages` に `wait_sec` (A')。道具を増やさない | A: 新しい道具 `wait_for_message`。B: `say` で出来事を出し `list_events` で待つ | 2.1 |
| Q2 | #241 | 何で起きるか | ユーザーの発言 (`say` と `@` の頼みごとの発言) | `say` だけ | 2.2 |
| Q3 | #242 | 「戻す」 | 入れる。`finish_request` の `result: release` (`note` が要る) | 入れない (`withdraw` で終える) | 4 章 |
| Q4 | #243 | `ask` を頼める変更 | 開いた変更ならどれでも (PR の前・自分の PR・ほかの人の PR) | 自分の変更だけ | 5.1 |
| Q5 | #242 | レーンの付いた TUI で頼んだとき | 変更のレーンが空ならその TUI のレーンを付ける | 付けない | 3.3 |
| Q6 | #244 | 見張りの記録の置き場所 | state のフォルダのファイル (`agent-watch.json`)。store ではない | store の表 (待つ道具が store を書くことになる) | 10.1 |
| Q7 | #244 | lane ごとの見張りをどこに出すか | ダッシュボードの上の行 (`見張り: prj-a ◉ prj-b ◉`) と、`f` の画面のレーンの欄の印 | ダッシュボードの行ごとの印だけ | 10.4 |
| Q8 | #244 | エージェント (hub) から見張りを読む口 | CLI `yugao agent watchers` だけ (MCP の道具は足さない) | `get_status` に `watchers` を足す | 10.5 |
| Q9 | #246 | 未読に数える発言 | エージェントの発言 (`agent:*`。設定のコマンドの答え `agent:ask` を含む) | `agent:mcp:*`・`agent:cli` だけ | 11.1 |
| Q10 | #246 | 既読にする時 | agent タブが画面に出ている間に読んだ発言まで | タブを開いた時だけ | 11.2 |
| Q11 | #245 | `tab` に書ける値 | `agent` だけ | `overview`・`diff`・`agent` など全部のタブ | 12.1 |

この設計で決めたこと (依頼者に知らせる):

- D1 新しい MCP の道具は足さない (1 章)。
- D2 待つ呼び出し (`wait_for_review`・`wait_for_request`・`list_events` の `wait_sec`・`list_messages` の `wait_sec`) は、今と同じくサーバーで同時に 4 つまで (2.4)。
- D3 `release` は出来事を出さない (4.3)。
- D4 `ask` の一言は空を断る (5.1)。
- D5 マイグレーションは 26 の 1 つ (6 章)。
- D6 開いている agent タブは、今もほかのプロセスの書き込みで描き直している (11.4。テストで固定する)。
- D7 `tab` は `--approval`・`--approvals`・`web: true` と一緒には使えない (12.2)。

## 1. #240 (`mcp-tool-groups`) との関係

### 1.1 組

道具を足さないので、#240 の design.md 1.1 の組の表と数 (すべて 29、既定 26) は変わらない。変える道具:

| 道具 | 組 | 変えること | 章 |
|---|---|---|---|
| `list_messages` | `conversation` (既定) | `wait_sec` | 2 |
| `wait_for_request` | `request` (既定) | `change`・`lane` | 3 |
| `finish_request` | `request` | `result: release` | 4 |
| `open_in_tui` | `approval` (既定) | `tab` | 12 |

#241 の案 B と Q8 の別案は `watch` (既定で出さない) の `list_events`・`get_status` に頼るので、既定の組だけのエージェントは使えない。推し案をそちらにしなかった理由の 1 つ。

### 1.2 説明の字数

#240 の D10 は `get_status`・`list_events` と instructions の上限で、ここで変える道具は含まない。それでも、足すのは英語で 1 つの道具あたり 250 字までとし、instructions は変えない。下書き (英語。日本語も同じ中身):

- `list_messages`: "wait_sec (0-600): wait until the user says something after after (omitted: from now); returns status said or timeout and cursor (pass it as after next)."
- `wait_for_request`: "change, lane: only the requests of that change / of changes with that lane."
- `finish_request`: "result release puts it back in the queue for another agent (note says why; refused once a draft is tied to it)."
- `open_in_tui`: "tab: agent opens target on the agent tab (not with approval, approvals or web)."

### 1.3 順番

#240 の段 1 (組の表) を先に入れる。`open_in_tui` の `tab` (段 6) は #240 の段 2 (`web: true`) の後に置く (13 章)。

## 6. store (マイグレーション 26)

#243 の `ask` と #246 の既読を 1 つにまとめる。#244 の見張りは store に書かない (10.1)。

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
INSERT INTO events_v2 SELECT <列の並び> FROM events;
INSERT OR REPLACE INTO sqlite_sequence (name, seq)
  SELECT 'events_v2', seq FROM sqlite_sequence WHERE name = 'events';  -- 消した番号も使い回さない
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
- テスト: 25 の store に頼みごと・出来事・発言を入れて 26 に上げ、行・`seq`・次に振る `seq`・epoch・索引が同じで、`ask` が入ること・知らない種類は断ること・`message_reads` が変更ごとの最後の発言の時刻になること。
- 番号: main の最後が 25 なので 26 の見込み。並行するブランチとぶつかったら、取り込む順でリーダーが決める。

## 7. 書き手と上限

| 操作 | 書き手 (`actor.Can`) | 上限 |
|---|---|---|
| `list_messages` の待ち | 読むだけ | `wait_sec` 0〜600、同時 4 (共有) |
| `wait_for_request` の絞り | 読むだけ | `timeout_sec` 1〜600 (今のまま)、同時 4 (共有) |
| `release` | `OpFinishRequest` (エージェントだけ、受け取った書き手だけ) | `note` 1 バイト〜4 KiB、MCP の書き込み 1 時間 600 回 (今のまま) |
| `ask` を頼む | `OpRequest` (ユーザーだけ、TUI だけ) | 一言 1 バイト〜2 KiB、1 つの変更に開いたもの 3 つ (同じ種類 1 つ) |
| 見張りの記録 | store の書き手ではない (待つ入り口が state のファイルに書く) | 64 件、1 件 10 秒に 1 回、ファイル 64 KiB (10.2) |
| 既読にする | 新しい `OpReadConversation` (ユーザーだけ) | 進めるときだけ書く (11.2) |
| `tab` | 書かない | `open_in_tui` の今の上限のまま |

## 8. 信用できない入力

- エージェントから: `wait_sec`・`change`・`after`・`lane`・`note`・`result`・`tab`。数は範囲を確かめてから待つ。`after` は `msg_` の id の形、`lane` は `ValidLane`、`tab` は決まった値だけ。`note` は今と同じく大きさと UTF-8 を確かめ、出すときは termsafe を通して「agent の申告」と添える。
- 待つ呼び出しで資源を使い切らない: 同時 4 つ、1 秒ごとの `data_version` の読み、Tx を持たずに待つ。
- `release` で出来事を出さない (4.3)。戻しをくり返しても、ほかの記録は消えない。
- 見張りの記録の書き手の名前 (`agent:mcp:<クライアントの名前>`) はエージェントが決める文: 128 バイトで切り、TUI では termsafe を通して 1 行に畳む。ファイルは 0600・ロックつき・`safefile` で読み、64 KiB を超える・形の違うファイルは「見張りなし」として読み、書くときに作り直す。記録は表示だけに使い、どの判断 (受け取り・承認) にも使わない (10.3)。
- `ask` の一言は人の文。出来事にも `list_events` にも出さない。
- `tab` を知らない古い TUI は、要求の知らない欄で断る (今の `DisallowUnknownFields`)。開く先を勝手に変えない (12.3)。

## 9. テスト

各章の終わりの「テスト」と、6 章のマイグレーション。加えて `cmd/yugao/parity_test.go` の行 (道具と命令は増えない。`agent watchers` の行は MCP なしの理由を書く)。

## 13. 段の順

1 段 1 PR。段 1・2 は #240 の段 1 の後ならどちらが先でもよい。段 4 は段 3 (マイグレーション) の後。段 5 はいつでもよい。段 6 は #240 の段 2 の後。

| 段 | 中身 | Issue | マイグレーション |
|---|---|---|---|
| 1 | 頼みごとの絞りと戻す | #242 | なし |
| 2 | 会話の発言を待つ | #241 | なし |
| 3 | マイグレーション 26 と `ask` | #243 | 26 |
| 4 | 未読と返事待ち | #246 | (26 の表を使う) |
| 5 | 見張りの記録と表示 | #244 | なし (state のファイル) |
| 6 | `tui open` のタブ | #245 | なし |
