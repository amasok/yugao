# 設計: 会話の発言を待つ・頼みごとを絞って待つ・戻す (Issue #241・#242)

design.md の続き。章の番号は design.md と通しで振る。

## 2. 会話の発言を待つ (#241)

### 2.1 案の比べ

| 案 | よい点 | よくない点 |
|---|---|---|
| A' `list_messages` の `wait_sec` (推し) | 道具が増えない。返る形が `list_messages` と同じで、返った発言をそのまま読める。`conversation` は既定で出す。マイグレーションなし | `list_messages` の説明が少し長くなる |
| A 新しい `wait_for_message` | 名前で分かる | 道具が 1 つ増え、#240 の数と組の表を変える。中身は A' と同じ |
| B `say` で出来事 `message` | `list_events` で全部の変更をまとめて待てる | `events` の CHECK を作り直すマイグレーション、`watch` を出す設定が要る。本文が無いので、結局 `list_messages` を読む |

### 2.2 何で返るか

`wait_sec` > 0 のとき、`after` より後に**書き手がユーザー** (`user:*`) で種類が `say` か `request` の発言が 1 つでもあれば返る (提案を捨てた・受け入れた・直した記録 `discarded`・`accepted`・`edited` は書き手がエージェントなので数えない)。ユーザーの発言は今 2 種類: TUI の `i` の `say` と、`@` で頼んだときに会話に残る `request` (本文は一言、無ければ `@<種類>`)。だから見張るエージェントは、これ 1 つで「話しかけられた」と「頼まれた」の両方で起きる。エージェント (ほかのエージェントを含む) の発言では起きない (自分の `post_message` で起きて空回りしないため)。

### 2.3 入力と答え

入力 (`ListMessagesInput`): `change`・`after` (今のまま)・`wait_sec` (新、整数 0〜600、省くと 0)。

| 場合 | 動き |
|---|---|
| `wait_sec` が 0 | 今と同じ (`after` を省けば初めから全部) |
| `wait_sec` > 0、`after` あり | `after` を先に確かめ (無い id は今と同じ引数のエラーで、待たない)、その後ろを待つ |
| `wait_sec` > 0、`after` なし | 呼んだ時点の最後の発言を `after` とみなす (初めからは返さない。`list_events` の `since` を省いたときと同じ「今から」) |
| `after: "start"` | 初めから (会話の頭)。`wait_sec` が 0 なら `after` を省いたのと同じ |
| 範囲の外 (負・601 以上) | 引数のエラー `wait_sec` (待たない) |

答え (`readmodel.Messages` に 2 つ足す。`omitempty` なので `wait_sec` なしの形は今と同じ):

```json
{"schema_version":1,"change_id":"chg_…","status":"said","cursor":"msg_…",
 "messages":[{"id":"msg_…","author":"user:tui","kind":"say","body":"…","thread":"th_…"}]}
```

- `status`: `said` (ユーザーの発言が来た) か `timeout`。`wait_sec` が 0 のときは出さない。
- `cursor`: 次の `after` に渡す id。返した最後の発言の id。何も返さないとき (`timeout`) は、使った `after` (省いたときは呼んだ時点の最後の発言、発言が 1 つも無ければ `start`)。会話が空のまま時間切れになっても、次に `after: "start"` で呼べば、その間に来た発言を取りこぼさない。
- `messages[].thread`: 発言がスレッドに結ばれていれば、そのスレッドの id (今の `readmodel.Message` の欄のまま。無ければ出さない)。提案の記録や、review-layout の後はエージェントのスレッドでの答えにも付く。書き手が `user:*` で種類が `say` のものは、そのスレッドでの質問で、エージェントはそのスレッドの文脈で答える (design.md 1.4)。
- `messages`: `after` より後の発言を今の `list_messages` と同じ決まりで (エージェントの発言も含む、`agent:ask` は出さない、384 KiB で `more`)。`timeout` のときは空 (エージェントの発言だけがあっても、`cursor` は進めない。次の呼び出しで一緒に返る)。

CLI: `yugao agent messages [<change>] [--after <id>] --wait <秒>`。`--json` は上の形。文の出力は今の `messages` と同じで、時間切れは `agent wait` と同じ終了コード (`ExitTimeout`) と文。

### 2.4 待ち方と上限

- `app.Query.Messages` に待つ版 `WaitMessages(ctx, viewer, changeRef, after, timeout)` を足し、`pollUntil` (store の `data_version` を 1 秒ごと) を使う。Tx を持ったまま待たない。
- 同時の数は `wait_for_review` と同じ枠 (`busy.enter(..., maxWaits)`、4)。枠の鍵の名前を `"wait"` に替え、あふれたときの文 `tTooManyWaits` を「待つ呼び出し (wait_for_review・wait_for_request・list_events・list_messages の待ち) が同時に多すぎます」に直す。`wait_sec` が 0 の呼び出しは枠を使わない。
- 書き込みに数えない。store に書かない。
- 発言が消えた場合: エージェントの古い発言は 2,000 を超えると消える。`after` に消えた発言を渡すと今と同じ引数のエラー (`after`) で、エージェントは `after` なしで読み直す。待っている間に `after` が消えても、待つ前に取った位置 (`rowid`) で読み続けるので止まらない (store の `Messages` に、id の代わりに位置を渡す内向けの読み `MessagesAfterRow` を足す)。

### 2.5 テスト

ユーザーの `say` で返る・`@` の頼みごとで返る・エージェントの発言では返らない・`after` なしは「今から」・`cursor` を次に渡すと取りこぼさない (返った直後に来た発言)・時間切れは `messages: []` で `cursor` が進まない・空の会話で時間切れ (`cursor: start`) → 次の呼び出しの前に発言 → `after: "start"` で返る・提案を捨てた・受け入れた記録では返らない・`wait_sec` の範囲・無い `after` は待たずに断る・同時 5 つ目は断る・`wait_sec` 0 は今と同じ形 (`status`・`cursor` なし)・CLI `agent messages --wait`。

## 3. 頼みごとを変更とレーンで絞って待つ (#242)

### 3.1 入力

`WaitRequestInput` に `change` (任意、`change_any` と同じ書き方) と `lane` (任意、`LaneArg`) を足す。

| 引数 | 返る頼みごと |
|---|---|
| どちらも無し | 今と同じ (リポジトリの `queued` 全部) |
| `change` | その変更の `queued` だけ |
| `lane` | 変更のレーン (`changes.lane`) が `lane` と完全に一致する `queued` だけ |
| 両方 | 両方に合うもの |

- `change` は待つ前に引く。無い変更は引数のエラー (`change`) で待たない。`[mcp] repos` では `Target{Change: in.Change}` で面を選ぶ (bare の形の登録の worktree を選ぶため)。
- `lane` は `review.ValidLane` で確かめ、形が違えば引数のエラー。**起動の `--lane` (`Server.Lane`) は絞りに使わない** (`list_approvals` と同じ。既存の呼び方が黙って変わらないように)。
- 返り値の形 (`readmodel.RequestWait`) は変えない。

CLI: `yugao agent wait [<change>] [--lane <レーン>] [--timeout <秒>]`。`--lane` はルートの全体のフラグで、`agent wait` に印を付けて受ける (`approval list` と同じ「絞り」の印。`YUGAO_LANE` は読まない)。

### 3.2 空回り

絞ると、ほかの変更の `queued` では返らない。絞らないときの「`queued` が 1 つでもあればすぐ返る」は今のまま (受け取る気のあるエージェントのための動き) とし、説明に「自分の変更だけを見張るなら change を渡す」と書く。

### 3.3 レーンの付け方 (Q5)

`lane` の絞りは、変更にレーンがあるときだけ効く。今レーンを付けるのは、エージェントが承認を頼むときと、レーンの付いた TUI の人が承認待ちにするとき (spec `approval-lane`)。推し案では、レーンの付いた TUI (`yugao tui --lane prj-a`) で人が `@` で頼んだときも、変更のレーンが空ならその TUI のレーンを付ける。エージェントが付けたレーンは変えない。`app.RequestInput` に `Lane review.Lane` を足し、`Review.Request` の Tx の中で `laneNow` と同じ決まりで付ける。

### 3.4 テスト

ほかの変更の `queued` があっても `change` を渡せば待つ・`lane` の完全一致・両方・無い変更は待たずに断る・形の違う `lane`・起動の `--lane` では絞らない・レーンの付いた TUI で頼むと空のレーンに付く (Q5)・CLI `agent wait <change> --lane`。

## 4. 受け取った頼みごとを戻す (#242)

### 4.1 動き

`finish_request` の `result` に `release` を足す (`review.FinishRelease`)。

```
taken --(受け取った書き手の release)--> queued   (taken_by は戻した書き手のまま残し、taken_at を空に、result_note に note)
```

- 受け取った書き手だけ、`taken` の間だけ (`CheckFinish` と同じ)。取り消し済みは今と同じく断る。
- `note` が要る (1 バイト〜4 KiB。空は引数のエラー `note`)。なぜ戻すかを人に見せるため。
- `commit` と一緒は断る (引数のエラー `commit`)。
- **受け取ってから何かを置いた頼みごとは断る**: `draft_reply`・`propose_review` (本文なしを含む) に `request` を付けると `touchRequest` が `updated_at` を進めるので、`updated_at > taken_at` なら「作ったものがある頼みごとは戻せません (done か failed で終える)」で断る (列は要らない。`gh_replies` だけを見ると、本文なしの `propose_review` を見落とすため)。次のエージェントの下書き・提案とぶつからないように、また、作ったものを人が見失わないように。
- **戻された頼みごとは、絞らない待ちに返さない**: `queued` で `taken_by` が残っているのは「戻された」印 (`taken_by` は最後に戻した書き手)。絞らない `wait_for_request` は、戻された頼みごとを誰にも返さない。返すのは `change` か `lane` で絞った待ち (その変更・レーンの担当のエージェント) と、`take_request` で id を名指ししたときだけ。これで、絞らずに待つエージェントのあいだで受け取りと戻しが続かない (記録が最後の 1 人だけでも止まる)。担当の無い頼みごとは、人が 4 承認待ちで「戻されました」を見て取り消すか、担当のエージェントを置く。`TakeRequest` は `taken_by` を受け取った書き手で上書きする。
- `fix` の worktree はそのまま残す (yugao が頼んだときに作ったもの)。戻す前のコミットも残り、次のエージェントはそこから続ける。結果を確かめるのは今と同じく `finish_request` の `done` のとき (spec `local-review`「指摘を直した結果を確かめる」)。
- 戻すときは `updated_at` を進める。`Stale` (30 分動かない) の数え直しになる。

### 4.2 見え方

- `wait_for_request`・`agent requests`: `state: queued` で、`taken_by` ではなく `released_by` (readmodel の新しい欄。`queued` のときは `taken_by` を出さず、こちらに写す) に戻した書き手、`result_note` に戻した理由が出る。TUI も `queued` の行に「受け取り: X」とは出さず「戻した: X」と出す (今の欄のまま。「agent の申告」として termsafe を通す)。次に受け取られて終わると、`result_note` は終えたときの `note` で上書きされる。
- TUI (4 承認待ちの頼みごとの行と、概要の `@` の箱の「前回」): `queued` で `result_note` があれば「戻されました (agent の申告: …)」と出す。

```
 4 承認待ち
   ◆ #42 返信案   待っている ・ 戻されました (agent の申告: prj-b の担当です)
```

### 4.3 出来事を出さない (D3)

戻した頼みごとは `queued` に戻るので、`wait_for_request` で待っているほかのエージェントは store の変化で拾う。出来事 (`agent_request`) は出さない。出すと、受け取りと戻しをくり返すエージェントが出来事の表 (10,000 行) を古いものから押し出せるため。hub が `list_events` で戻されたことを知る口 (`reason: released` など) は今回入れない (入れるならマイグレーション 26 で `events` を作り直すときに CHECK を足すのが安い。Q3 の別案として依頼者に知らせる)。

### 4.4 CLI

`yugao agent finish <request> --result release --note <理由>`。

### 4.5 テスト

`queued` に戻り、ほかのエージェントが受け取れる・`note` が要る・下書きを結んだあと・本文なしの `propose_review` のあとは断る・戻された頼みごとは絞らない `wait_for_request` に返らず、`change`・`lane` で絞った待ちと名指しの `take_request` には返る・A と B が絞らずに待って交互に戻しても、1 回戻したあとはどちらにも返らない・受け取っていない書き手は断る・取り消し済みは断る・`commit` と一緒は断る・出来事が増えない・待っている `wait_for_request` が拾う・TUI の「戻されました」・CLI `agent finish --result release`。
