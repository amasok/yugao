# 設計: スレッドの会話・案と版・agent の口 (段 3・4・6・7)

design.md の続き。ローカルのスレッド (PR を出す前の自分の変更のスレッド) の書き方・状態は design-local.md (2026-12-21 の見直し)。

## 1. 今の作り

- 会話は `agent_messages` (マイグレーション 18・20)。列は `id`・`change_id`・`author`・`kind` (`say`・`discarded`・`accepted`・`edited`・`request`)・`body`・`path`・`line`・`thread_id`・`created_at`・`request_id`。`thread_id` は、提案を捨てた・受け入れた・直した記録 (`keepProposal`) だけが今入れている。`say` は `app.SayInput` (`Change`・`Body`・`Path`・`Line`) に `thread` が無く、入れていない。
- `readmodel.Message` には `Thread` が既にある (JSON の `thread`、空なら出さない)。
- 提案は `gh_replies` の agent の下書き (`picked = 0`・`accepted_at` なし)。1 つのスレッドに生きた下書きは 1 つ (`gh_replies_live`)。agent が `draft_reply` を呼び直すと、受け入れ待ちの自分の下書きを上書きし、前の文は残らない。
- 修正コミットは `fix_links` (trailer `Yugao-Thread:` か `mark_addressed` の `commits`)。

## 2. スレッドの会話 (段 3・4)

この章の `i` の質問・2.3 の y/N・2.5 は、GitHub のスレッドとほかの人の PR のスレッドのこと。ローカルのスレッドは `r` 1 つで、書いたものをすべて会話にする (design-local.md 2・3 章)。2.1・2.2・2.6 は両方に効く。

### 2.1 書く

- `app.SayInput` に `Thread string` を足す。`Thread` があるときは `Path`・`Line` を受けない (引数のエラー `thread`)。発言の `path`・`line` は、スレッドの今の位置 (`Anchor.Current`) から yugao が入れる (一覧で `path:line を指す` が今と同じく出る)。outdated のスレッドは今の位置が無いので入れない (`d` で head の違う行に飛ばないため)。
- スレッドはその変更のもの。agent から名指せるのは、今の `draftReachable` (`internal/app/reply.go`: ほかの人の PR の会話と行の下書きのスレッド、agent に見えるコメントのあるスレッドで、GitHub のスレッドは渡したもの) が真のものだけ。偽のものは `ErrThreadNotFound` と同じ答えにして、あることを知らせない。人 (`user:tui`) は全部に書ける。
- **届かないスレッドの発言を agent に出さない**: `thread` を付けない `list_messages` も、`thread_id` が agent に届かないスレッドの発言 (本文・`path`・`line`) は出さない (数だけを `hidden` に)。今の `list_drafts` の「渡したスレッドだけ、ほかは数」と同じ決まり。人が質問を書くと、そのスレッドは 2.3 で必ず届くようになる。
- 上限は今と同じ (1 つ 64 KiB・変更に 2,000 件)。スレッドごとの上限は設けない。変更の会話が 2,000 件を超えると、今の `InsertMessage` (`internal/store/agent.go`) は agent の古い `say` から消すので、スレッドの古い答えも消える。消えたときは流れに「古い答え n 件は消えました」と出す (数は会話の記録から数えず、スレッドの発言の数が前に読んだときより減ったことで出す)。

### 2.2 流れに出す

スレッドの流れ (`threadcard.go` の `threadFlow`) は次を `created_at` の順に並べる。

| 元 | 枠の見出し | 色 |
|---|---|---|
| コメント (`comments`、GitHub のコメント) | `@login ・ 役 ・ いつ` (今の `boxHead`) | 書き手の色 |
| 人の `say` (`thread_id` が このスレッド) | `あなた ・ いつ ・ 質問` (ローカルは `質問` を付けない) | 緑 |
| agent の `say` (同) | `◆ agent:mcp:<名前> ・ いつ ・ 答え` (ローカルは `答え` を付けない) | 水色 |
| `discarded`・`edited`・`accepted` の記録 (同) | `✗ 捨てた返信案 v2`・`直して受け入れた返信案 (もとの文)` など | 灰色 (畳んだ 1 行) |
| 案の今の版 (返信案・対応案) | `◆ 返信案 v2 ・ 受け入れ待ち` / `✓ 受け入れた` | 太い水色の枠 (受け入れ待ち) |

- 案の今の版は時刻に関わらず最後に置く (今決めることがいつも下にある)。
- スレッドに結んでいない発言で、`path:line` がスレッドの範囲を指すもの (段 4 より前の agent の発言) も、流れに「(行を指した発言)」と添えて出す。同じ行に範囲の重なるスレッドが複数あれば、その行を範囲に含むスレッドのうち、一番先に作られたものにだけ出す (重ねて出さない)。
- 書き手の見出しは記録 (`author`) から描き、本文は termsafe を通して Markdown で描く (今の会話と同じ)。

### 2.3 agent にまだ見せていない GitHub のスレッド (Q4)

ローカルのスレッドでは聞かない (design-local.md 5 章)。

今の「渡す」は 2 つある: 概要の `s` (`HandOff`、変更ごと、番を agent にしてラウンドを進め、渡すスレッドのコメントを見えるようにする) と、`@r` の頼みごと (`internal/app/requests.go`、選んだスレッドのコメントを `ShowGitHubComments(th, HandedComments(...))` で見えるようにし、番は動かさない)。スレッドの質問は後者と同じにする。

推し案: 人が `i` で質問するとき、そのスレッドが agent に届かない (`draftReachable` が偽) なら、足もとに「このスレッドのコメントを agent に見せて質問しますか (y/N)」。渡さない印 (`hold = 'hold'`) のスレッドなら「渡さない印を外して、…」と書く。`y` で、質問の書き込みと同じ Tx の中で、`@r` と同じくそのスレッドのコメントを見えるようにし (渡さない印は `auto` に戻す)、発言を書く。番とラウンドは動かさない。`N`・`esc` でやめる。届くスレッドなら聞かずに入力欄を開く。

- app: `Review.Say` に、スレッドが届かないときの sentinel `ErrThreadNotShown` を返させ、TUI はそれを見て確かめる。確かめたあとは `SayInput.Show: true` で呼び直す (`Show` は人だけが使える。agent が付けたら断る)。

### 2.4 設定のコマンド (`[agent]`) との関係

スレッドの `i` の質問は、MCP でつないだ agent との会話 (`agent_messages`) に書くだけで、`[agent]` の設定のコマンド (`agentask`、`agent:ask` の答え) は動かさない。今の agent タブの `i` と同じ。

### 2.5 対応の画面の「ローカルのやりとり」との関係 (Q11)

対応の画面 (`internal/tui/response.go`) の `Q` は、GitHub のスレッドにローカルのコメントを書き (comments 表)、agent は番を渡されてから MCP の `reply` で答える。推し案ではスレッドの質問を `agent_messages` の 1 本に寄せるので、段 3 で `Q` を `i` と同じ口 (スレッドの質問) に替え、`i` も足す。

- 今までのローカルのやりとり (comments 表のローカルのコメント) は、流れにコメントとしてそのまま出る (書き手の色と「ローカル」の印)。消さない・移さない。
- agent の `reply` (ローカルのスレッドへの返事・GitHub のスレッドのローカルのコメント) は今のまま使える。instructions には「スレッドでの質問には `post_message` の `thread` で答える」を書き、どちらで答えても流れには出る。
- 別案 (Q11): `agent_messages` に結ばず、ローカルのやりとりに寄せる。質問のたびに番の受け渡し (`s`) が要り、agent が答えるまで人は番を持てないので、対話しながら育てる使い方に合わない。

### 2.6 agent はどのスレッドで質問が来たかをどう知るか

- 待つ: agent-watch の `list_messages` の `wait_sec` (人の `say`・`request` で返る。段 6 から対応案を受け入れた記録でも返る、design-local.md 4 章)。返った発言に `thread` があれば、そのスレッドの質問 (ローカルのスレッドでは書き込み)。
- 読む: `list_messages` の `thread` (段 4) でそのスレッドの会話だけ、`list_threads` でスレッドのコメントと今の案 (`reply_draft`)・対応案 (`plan`、段 6)。
- 答える: `post_message` の `thread` で答え、`draft_reply` (`plan` も、段 6) で案を書き直す。
- instructions に 2 行足す (英語と日本語): 「人がスレッドで質問したら、そのスレッドの文脈で `post_message` の `thread` で答え、案を書き直すときは `draft_reply` で」。#240 の instructions の上限 (既定の組 3,000 字) に収める。

## 3. 案の版 (段 6、Q6)

- agent が受け入れ待ちの自分の返信案を `draft_reply` で書き直すと、前の文を表 `proposal_versions` に写してから上書きする。版の番号はスレッドと案の種類ごとに 1 から上がる。
- 人が捨てた (`x`) ときも、捨てた版を `proposal_versions` に写してから消す。だから次の番号はいつも「`proposal_versions` の最大と今の版の大きいほう + 1」で決まり、捨てたあと置き直した案は前の版の続きになる (v1 を捨てて置き直すと v2)。
- 人が直して受け入れた (`e`) とき・受け入れた (`a`) ときは版を増やさない。
- 捨てた・受け入れた・直した記録 (`agent_messages` の `discarded`・`accepted`・`edited`) には、案の種類と版を足す (列 `proposal_kind`・`proposal_version`、6 章)。流れの「✗ 捨てた返信案 v2」「✗ 捨てた対応案 v1」はこれから描き、agent も `list_messages` で区別できる。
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
- **読んだ版を確かめる**: `AcceptPlan(thread, seenVersion)`・`EditPlan(thread, seenVersion, body)`・`DiscardPlan(thread, seenVersion)` は、画面が読んだ版の番号を受け、今の版と違えば何も変えずに `ErrProposalMoved` で断る (TUI は読み直して「案が書き直されました」と出す)。返信案も今の `AcceptSeen` (文で比べる) に加えて版の番号で比べる形にそろえる (`AcceptSeen(thread, body, seenVersion)`)。agent が書き直した直後の `a` で、見ていない版を受け入れないため。
- agent は `list_drafts`・`list_threads` で受け入れを知り、直しにかかる。直したコミットは今と同じく trailer `Yugao-Thread:` か `mark_addressed` の `commits` で結ぶ。
- 流れでは、受け入れた対応案の下に、`accepted_at` より後に結ばれた `fix_links` を「この案のあとに結んだ修正: a1b2c3d 期限のないものを最後に」と出す (表示だけ。結び付けの記録は今の `fix_links` のまま、新しい列は要らない)。`accepted_at` より前に結ばれたものは今と同じくスレッドの修正コミットとして出す。
- `fix_links.linked_at` は yugao が結んだ時刻で、コミットを作った時刻ではない。受け入れる前に作ったコミットを後から取り込んでも「この案のあとに結んだ」に入る。文言を「結んだ」にして、作った時刻とは言わない。
- 受け入れても頼みごとは積まない (推し案)。受け入れ・直して受け入れの記録で、`list_messages` の `wait_sec` で待つ agent が起きる (design-local.md 4 章、Q16)。agent が見張っていない (agent-watch の「いない」) ときは、案の下に「agent は見張っていません」と出す (agent-watch の段の後)。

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
| `list_messages` / `yugao agent messages` | `thread` (`--thread`) | そのスレッドの発言だけ (`thread_id` が一致するもの)。agent-watch の `after`・`wait_sec` と組める (待つときは、そのスレッドの人の発言だけで返る)。届かないスレッドは `ErrThreadNotFound` と同じ答え。`thread` が無いときも届かないスレッドの発言は出さず、数を `hidden` に (2.1) |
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
ALTER TABLE agent_messages ADD COLUMN proposal_kind TEXT CHECK (proposal_kind IN ('reply','plan'));
ALTER TABLE agent_messages ADD COLUMN proposal_version INTEGER;
```

- `agent_messages` は作り直さない (列を足すだけ。今までの記録は `proposal_kind` が空で、返信案として読む)。
- **消す順**: ローカルのスレッドの最後の下書きを消すと、今の `DeleteThread` (`internal/store/review.go`) がスレッドを消す。store は外部キーを効かせているので、`DeleteThread` の中で `thread_plans`・`proposal_versions` の行を先に消す (消さないと `DeleteDraft` が外部キーの違反で失敗する)。会話の `thread_id` は外部キーではないので今のまま残る (流れは無くなったスレッドを出さない)。

- 対応案はスレッドに 1 つ (受け入れ待ちか受け入れた)。捨てると版を `proposal_versions` に写してから行を消すので、次の版はその最大 + 1 から続く (3 章)。
- `gh_replies.version` は今の返信案の版。今までの行は 1。
- 変更を閉じたときの扱いは `gh_replies` と同じ (消さない、書けない)。
- `actor`: 対応案を受け入れる・捨てるは人だけ (`OpAcceptPlan`・`OpDiscardPlan` を表に足す。今の提案の受け入れと同じく `user:tui` だけ)。置く・書き直すは agent と人の両方。
- app の agent の面 (`AgentReview`) のメソッドの一覧は変えない (`DraftReply` の入力が増えるだけ)。`archtest/agentface_test.go` は通る。

## 7. 守り

- agent の文 (答え・案・版) は termsafe を通し、書き手は記録から描く。本文に「あなた」「✓ 受け入れた」と書いても、枠の見出しと状態は記録から。
- 渡していないスレッドの文を agent の答えに出さない (2.1・5 章)。
- 元の行と差分の外の行は、今の `OriginCode` の確かめ (`HasCommit`・1 MiB・oid と path はスレッドの記録から) で読み、agent の入力から oid を受けない (design-diff.md 2.5・2.6)。
- 質問のときに GitHub のスレッドを agent に見せるのは人の `y` だけで、agent からは見せられない (2.3)。ローカルのスレッドは人が書いたらすぐ見える (design-local.md 5 章)。
- 版は 20・対応案は 16 KiB で、store を大きくしすぎない。

## 8. テスト

- 段 3 (ローカルのスレッドは design-local.md 9 章): TUI の `i` で GitHub のスレッドに結んだ発言・`path`/`line` はスレッドの今の位置から (outdated は入れない)・届かないスレッドの確かめ (y でコメントが見え、番とラウンドが動かない・N で何も書かない)・agent の `Show` は断る・流れの順 (案は最後)・行を指した古い発言は一番先のスレッドにだけ出る・対応の画面の `Q` と `i` が同じ口。
- 段 4: `thread` の `post_message`・`list_messages` (MCP と CLI が同じ形)・`path` と一緒は断る・届かないスレッドは無いものと同じ答え・**`thread` を付けない `list_messages` に届かないスレッドの発言が出ない (`hidden` の数だけ)**・`wait_sec` と `thread` (後から入るほうで)・道具の数が変わらない。
- 段 6: マイグレーション (今の最後の版の store に行を入れて上げる、`gh_replies.version` が 1、記録の `proposal_kind` が空)・版が上がる・捨てたあと置き直すと続きの番号 (v1 を捨てて v2)・20 版で古いものが消える・受け入れた対応案は agent が書き換えられない・読んだ版と違う `a`/`e`/`x` は断る (返信案も)・`plan` だけ / 両方 / どちらも無いと断る・ローカルのスレッドに `body` は断り `plan` は受ける・`actor` (agent が受け入れられない)・`list_drafts` の `kind: plan` と `version`・対応案のあるローカルのスレッドの最後の下書きを消せる (外部キー)。
- 段 7: `accepted_at` の後に結ばれた修正だけが案の下に出る・前のものは今のまま。
