# 設計: 一言で頼む `ask` (Issue #243)

design.md の続き。章の番号は design.md と通しで振る。マイグレーションは design.md 6 章。

## 5. 一言で頼む `ask` (#243)

### 5.1 決まり

| 項目 | 決まり |
|---|---|
| 種類の名前 | `ask` (`review.RequestAsk`) |
| 頼める変更 | 開いた変更ならどれでも (Q4)。PR の前の自分の変更 (`ErrRequestNoPR` の対象から外す)、自分の PR、ほかの人の PR |
| スレッド | 取らない (渡すと `ErrRequestNoThreads` と同じ形の断り「一言で頼むときはスレッドを取りません」) |
| 一言 | 要る。1 バイト〜2 KiB の UTF-8 (空は「一言を書いてください」で断る、D4) |
| 開いた数 | 今と同じ: 同じ種類は 1 つの変更に 1 つ、全部で 3 つまで |
| 頼める人 | ユーザーだけ (`actor.OpRequest` は `KindUser` のまま) |
| 会話 | 今と同じく、一言を本文とする `request` の発言を残す (2.2 で見張るエージェントが起きる) |
| 出来事 | `agent_request` の行を `request_kind: "ask"`・`count: 0` で出す (一言は出さない) |
| 終え方 | `done`・`failed`・`withdraw`・`release`。`commit` は今と同じく `fix` だけ |

エージェントは、受け取った `ask` に今の道具で応える (PR の前なら `update_description`・コミット・`post_message`、PR のあとなら `draft_reply` なども)。yugao は「何をしたか」を確かめず、`finish_request` の `note` を申告として出す。

### 5.2 TUI

`@` の画面に `a 一言で頼む` を足す。出す種類:

| 変更 | 出す種類 | 初めの選び |
|---|---|---|
| 自分の PR | `r`・`f`・`a` | 今と同じ (`r`、`@f` なら `f`) |
| ほかの人の PR | `v`・`a` | `v` |
| PR の前の自分の変更 | `a` だけ | `a` |

```
 agent に頼む ・ PR の前 (あなたの変更) ・ limiter を足す
 何を頼むか
   (•) a 一言で頼む   スレッドは取りません。一言が要ります

 一言 (2 KiB まで)
 ┃説明の 2 段落目を短くして、コミットを 2 つに分けてください

 結果は 4 承認待ちと agent のタブに出ます。agent は GitHub に送れません。
 tab 欄  a 何を頼むか  ctrl+s 頼む  esc やめる
```

- `a` を選ぶと欄は「何を頼むか」と「一言」だけ (スレッドの欄を飛ばす)。
- 見出しは PR の前なら `#%d` の代わりに「PR の前」。
- 概要の `@` の箱に `│ @a 一言で頼む` の行を足す。ダッシュボードの `@` は、PR の前でも変更のある行 (自分の変更・`publish_pr` の承認待ち) なら開く (PR 予定の行 `DashPlanned` は変更が無いので今のまま断る)。
- 頼みごとの種類の言葉に「一言」/ "ask" を足す (`reqKindWord`)。

### 5.3 MCP・CLI

道具と命令は変えない。`kind` の値に `ask` が出る (`wait_for_request`・`take_request`・`agent requests|wait|take`)。PR の前の変更の頼みごとは `pr` を出さない (今の `omitempty` のまま)。`take_request` の答えの `threads` は空。説明の `kind` の並びに `ask` を足す (英語で 30 字ほど)。

### 5.4 テスト

PR の前の変更に頼める・空の一言とスレッドを断る・ほかの人の PR にも頼める (Q4)・同じ種類 2 つ目を断る・出来事の `request_kind` が `ask` で一言が無い・`take_request` で受け取れる (`threads` が空・`pr` なし)・TUI の `@` の画面の種類の出し方 (3 つの場合)・ダッシュボードの `@` が PR の前の変更の行で開く・`DashPlanned` では断る。
