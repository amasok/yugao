# 設計: スレッドの会話・案と版・agent の口 (段 3・4・6・7)

design.md の続き。

## 1. 今の作り

- 会話は `agent_messages` (マイグレーション 18・20)。列は `id`・`change_id`・`author`・`kind` (`say`・`discarded`・`accepted`・`edited`・`request`)・`body`・`path`・`line`・`thread_id`・`created_at`・`request_id`。`thread_id` は、提案を捨てた・受け入れた・直した記録 (`keepProposal`) だけが今入れている。`say` は `app.SayInput` (`Change`・`Body`・`Path`・`Line`) に `thread` が無く、入れていない。
- `readmodel.Message` には `Thread` が既にある (JSON の `thread`、空なら出さない)。
- 提案は `gh_replies` の agent の下書き (`picked = 0`・`accepted_at` なし)。1 つのスレッドに生きた下書きは 1 つ (`gh_replies_live`)。agent が `draft_reply` を呼び直すと、受け入れ待ちの自分の下書きを上書きし、前の文は残らない。
- 修正コミットは `fix_links` (trailer `Yugao-Thread:` か `mark_addressed` の `commits`)。

## 2. スレッドの会話 (段 3・4)

### 2.1 書く

- `app.SayInput` に `Thread string` を足す。`Thread` があるときは `Path`・`Line` を受けない (引数のエラー `thread`)。発言の `path`・`line` は、スレッドの今の位置 (outdated なら元の位置) から yugao が入れる (一覧で `path:line を指す` が今と同じく出る)。
- スレッドはその変更のもので、書き手が読めるものに限る。人 (`user:tui`) は全部。agent は、渡したスレッド・自分の置いた案のあるスレッド・ローカルのスレッドだけ (今の `list_drafts` の「渡したスレッド」と同じ決まり。渡していないスレッドを名指しされたら `ErrThreadNotFound` と同じ答えにして、あることを知らせない)。
- 上限は今と同じ (1 つ 64 KiB・変更に 2,000 件)。スレッドごとの上限は設けない。

### 2.2 流れに出す

スレッドの流れ (`threadcard.go` の `threadFlow`) は次を `created_at` の順に並べる。

| 元 | 枠の見出し | 色 |
|---|---|---|
| コメント (`comments`、GitHub のコメント) | `@login ・ 役 ・ いつ` (今の `boxHead`) | 書き手の色 |
| 人の `say` (`thread_id` が このスレッド) | `あなた ・ いつ ・ 質問` | 緑 |
| agent の `say` (同) | `◆ agent:mcp:<名前> ・ いつ ・ 答え` | 水色 |
| `discarded`・`edited`・`accepted` の記録 (同) | `✗ 捨てた返信案 v2`・`直して受け入れた返信案 (もとの文)` など | 灰色 (畳んだ 1 行) |
| 案の今の版 (返信案・対応案) | `◆ 返信案 v2 ・ 受け入れ待ち` / `✓ 受け入れた` | 太い水色の枠 (受け入れ待ち) |

- 案の今の版は時刻に関わらず最後に置く (今決めることがいつも下にある)。
- スレッドに結んでいない発言で、`path:line` がスレッドの範囲を指すもの (段 4 より前の agent の発言) も、そのスレッドの流れに「(行を指した発言)」と添えて出す。今の会話の欄の動きと合わせるため。
- 書き手の見出しは記録 (`author`) から描き、本文は termsafe を通して Markdown で描く (今の会話と同じ)。

### 2.3 渡さない印のスレッド (Q4)

推し案: 人が渡さない印 (`hold = 'hold'`) のスレッドで `i` を押すと、足もとに「このスレッドは agent に渡していません。渡して質問しますか (y/N)」。`y` で、今の「渡す」(`give`) を選び、そのまま入力欄を開く。`N`・`esc` でやめる。agent は渡していないスレッドの文を読めないので、渡さずに質問しても答えられない。

### 2.4 agent はどのスレッドで質問が来たかをどう知るか

- 待つ: agent-watch の `list_messages` の `wait_sec` (人の `say`・`request` で返る)。返った発言に `thread` があれば、そのスレッドの質問。
- 読む: `list_messages` の `thread` (段 4) でそのスレッドの会話だけ、`list_threads` でスレッドのコメントと今の案 (`reply_draft`)・対応案 (`plan`、段 6)。
- 答える: `post_message` の `thread` で答え、`draft_reply` (`plan` も、段 6) で案を書き直す。
- instructions に 2 行足す (英語と日本語): 「人がスレッドで質問したら、そのスレッドの文脈で `post_message` の `thread` で答え、案を書き直すときは `draft_reply` で」。#240 の instructions の上限 (既定の組 3,000 字) に収める。

## 3. 案の版 (段 6、Q6)

- agent が受け入れ待ちの自分の返信案を `draft_reply` で書き直すと、前の文を表 `proposal_versions` に写してから上書きする。版の番号はスレッドと案の種類ごとに 1 から上がる。
- 人が直して受け入れた (`e`) とき、受け入れた (`a`) とき、捨てた (`x`) ときは、版を増やさない (今の会話の記録のまま)。捨てたあと agent が新しく置いた案は、前の版の続きの番号にする。
- スレッドと種類ごとに 20 版まで残す。超えたら古い版から消す (今の版は消さない)。
- 流れには今の版だけを出し、見出しに `v3` を付ける。前の版はスレッドの画面 (`enter`) の流れに畳んだ 1 行ずつで出し、`enter` で開く。
- 版を読むのは人と agent の両方 (agent の `list_drafts` の答えに `version` だけを足す。前の版の文は出さない。答えを大きくしないため)。

## 4. 対応案 (段 6、Q5・Q7)

### 4.1 何か

直し方の方針 (どこをどう直すか、直さない理由)。GitHub に送らない。人が受け入れると「この方針で直してよい」の印になる。返信案とは別に、1 つのスレッドに受け入れ待ちの対応案は 1 つ。

### 4.2 agent の口 (Q5)

推し案: `draft_reply` に `plan` (1 バイト〜16 KiB) を足し、`body` を省けるようにする (どちらかは要る)。

| 呼び方 | 動き |
|---|---|
| `body` だけ | 今と同じ (返信案) |
| `plan` だけ | 対応案を置く / 受け入れ待ちの自分の対応案を書き直す (版を残す) |
| 両方 | 1 つの Tx で両方 |

- 対応案は、返信の下書きを置けないスレッド (ローカルのスレッド、自分の変更の PR を出す前) にも置ける。そのときに `body` を渡すと今と同じく断る。
- 受け入れた対応案は agent が書き換えられない (返信案と同じ)。人が捨てたあとは置き直せる。
- `request` を付けると、今と同じく頼みごとに結ぶ (`touchRequest`)。
- CLI: `yugao thread draft-reply <thread> [--body-file F] [--plan-file P]`。
- `list_drafts`・`list_threads` の答え: スレッドに `plan` (`body`・`written_by`・`state` (`waiting`・`accepted`)・`version`・`accepted_at`・`fixes` (4.3)) を足す。`readmodel.DraftItem` に種類 `plan` の行を足す (`kind: "plan"`)。

### 4.3 受け入れたあとと修正コミット (段 7、Q7)

- 人の `a` で `state = accepted`・`accepted_at`・`accepted_by` を書く。`e` は文を直して受け入れる (書き手は人)。`x` は消し、文を会話に `discarded` の記録として残す (今の返信案と同じ)。
- agent は `list_drafts`・`list_threads` で受け入れを知り、直しにかかる。直したコミットは今と同じく trailer `Yugao-Thread:` か `mark_addressed` の `commits` で結ぶ。
- 流れでは、受け入れた対応案の下に、`accepted_at` より後に結ばれた `fix_links` を「この案のあとの修正: a1b2c3d 期限のないものを最後に」と出す (表示だけ。結び付けの記録は今の `fix_links` のまま、新しい列は要らない)。`accepted_at` より前に結ばれたものは今と同じくスレッドの修正コミットとして出す。
- 受け入れても頼みごとは積まない (推し案)。agent が見張っていない (agent-watch の「いない」) ときは、案の下に「agent は見張っていません」と出す (agent-watch の段の後)。

```
             ┏━ ◆ 対応案 v2 ・ ✓ 受け入れた (10 分前) ━━━━━━━━━━━━━━━━━━━━━┓
             ┃ byDue を SliceStable にし、IsZero を先に比べる。             ┃
             ┃ テストに期限のないタスクを 2 つ足す。                        ┃
             ┗━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━┛
             + この案のあとの修正: 9c55f6f sort: put tasks with no due date last
```

## 5. agent の口 (段 4)

| 道具 / CLI | 足すもの | 決まり |
|---|---|---|
| `post_message` / `yugao agent say` | `thread` (`--thread`) | 2.1。`path`・`line` と一緒は断る |
| `list_messages` / `yugao agent messages` | `thread` (`--thread`) | そのスレッドの発言だけ (`thread_id` が一致するもの)。agent-watch の `after`・`wait_sec` と組める (待つときは、そのスレッドの人の発言だけで返る)。渡していないスレッドは `ErrThreadNotFound` と同じ答え |
| 答えの `messages[].thread` | 既にある | 変えない |

- 道具は増えない (#240 の組の表と数は変わらない)。説明は 1 文ずつ足す (英語で 80 字ほど)。
- `cmd/yugao/parity_test.go` の行を足す (MCP と CLI で同じ形)。
- 書き込みの回数の上限は今のまま (`post_message` は数える、`list_messages` は数えない)。

## 6. store (段 6、Q9)

マイグレーション 1 つ。番号は agent-watch の 26 の後 (27 の見込み。並行するブランチとぶつかれば、取り込む順でリーダーが決める)。既にある表は作り直さない。

```sql
CREATE TABLE thread_plans (
  thread_id   TEXT PRIMARY KEY REFERENCES threads(id),
  change_id   TEXT NOT NULL REFERENCES changes(id),
  body        TEXT NOT NULL CHECK (length(CAST(body AS BLOB)) BETWEEN 1 AND 16384),
  written_by  TEXT NOT NULL,
  version     INTEGER NOT NULL CHECK (version >= 1),
  state       TEXT NOT NULL CHECK (state IN ('waiting','accepted')),
  request_id  TEXT,
  created_at  TEXT NOT NULL, updated_at TEXT NOT NULL,
  accepted_at TEXT, accepted_by TEXT
);
CREATE INDEX thread_plans_change ON thread_plans(change_id);
CREATE TABLE proposal_versions (
  thread_id  TEXT NOT NULL REFERENCES threads(id),
  kind       TEXT NOT NULL CHECK (kind IN ('reply','plan')),
  version    INTEGER NOT NULL CHECK (version >= 1),
  body       TEXT NOT NULL CHECK (length(CAST(body AS BLOB)) BETWEEN 1 AND 65536),
  written_by TEXT NOT NULL,
  created_at TEXT NOT NULL,
  PRIMARY KEY (thread_id, kind, version)
);
ALTER TABLE gh_replies ADD COLUMN version INTEGER NOT NULL DEFAULT 1;
```

- 対応案はスレッドに 1 つ (受け入れ待ちか受け入れた)。捨てると行を消し、版の番号は `proposal_versions` の最大 + 1 から続ける。
- `gh_replies.version` は今の返信案の版。今までの行は 1。
- 変更を閉じたときの扱いは `gh_replies` と同じ (消さない、書けない)。
- `actor`: 対応案を受け入れる・捨てるは人だけ (`OpAcceptPlan`・`OpDiscardPlan` を表に足す。今の提案の受け入れと同じく `user:tui` だけ)。置く・書き直すは agent と人の両方。
- app の agent の面 (`AgentReview`) のメソッドの一覧は変えない (`DraftReply` の入力が増えるだけ)。`archtest/agentface_test.go` は通る。

## 7. 守り

- agent の文 (答え・案・版) は termsafe を通し、書き手は記録から描く。本文に「あなた」「✓ 受け入れた」と書いても、枠の見出しと状態は記録から。
- 渡していないスレッドの文を agent の答えに出さない (2.1・5 章)。
- `SourceLines` (design-diff.md 2.6) は oid と path を確かめ、大きさで切る。
- 版は 20・対応案は 16 KiB で、store を大きくしすぎない。

## 8. テスト

- 段 3: TUI の `i` でスレッドに結んだ発言・`path`/`line` はスレッドから・渡さない印の確かめ (y/N)・流れの順 (案は最後)・行を指した古い発言も流れに出る。
- 段 4: `thread` の `post_message`・`list_messages` (MCP と CLI が同じ形)・`path` と一緒は断る・渡していないスレッドは無いものと同じ答え・`wait_sec` と `thread` (agent-watch の後)・道具の数が変わらない。
- 段 6: マイグレーション (25/26 の store に行を入れて上げる、`gh_replies.version` が 1)・版が上がる・20 版で古いものが消える・受け入れた対応案は agent が書き換えられない・`plan` だけ / 両方 / どちらも無いと断る・ローカルのスレッドに `body` は断り `plan` は受ける・`actor` (agent が受け入れられない)・`list_drafts` の `kind: plan` と `version`。
- 段 7: `accepted_at` の後に結ばれた修正だけが案の下に出る・前のものは今のまま。
