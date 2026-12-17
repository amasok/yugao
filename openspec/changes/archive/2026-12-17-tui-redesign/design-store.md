# 設計: store に足すものとマイグレーション

全体は design.md。マイグレーションは段階ごとに分け、その段階で要る表と列だけを足す (取り込んだあとは書き換えられないため)。番号は取り込む順にリーダーが決める (下の 16〜19 は仮)。既にある行は書き換えない (足す列は既定値で埋まる)。移行の前の写し (`backups/`) は今の仕組みのまま。

## 1. 段階 1 (マイグレーション 16): スレッドの印

```sql
CREATE TABLE thread_marks (
  thread_id TEXT PRIMARY KEY REFERENCES threads(id),
  seen_at TEXT,             -- あなたが最後に開いた時刻 (手元の時計)
  touched_oid TEXT,         -- 行の範囲を変えた、いちばん新しいコミット
  touched_seen INTEGER NOT NULL DEFAULT 0, -- touched_oid を見たか
  checked_oid TEXT          -- 調べ終えた head
);
ALTER TABLE changes ADD COLUMN seen_head_oid TEXT;  -- あなたが前に見た head
ALTER TABLE comments ADD COLUMN imported_at TEXT;   -- 手元に取り込んだ時刻 (新しく入れた・編集を取り込んだ)
```

- 移行のとき、`comments.seen = 0` のコメントが無いスレッドだけ、`seen_at` を移行の時刻にする (初めに全部が「新しい返事」にならないように)。
- 新しい返事の比べ方: `seen_at` と比べるのは、コメントを手元に取り込んだ時刻 (`comments.imported_at`) で、GitHub のコメントの時刻ではない。取り込み (`planComments`) が、新しく入れたときと編集を取り込んだときに手元の時計で書く (今の `gh_local_at` は outbox が足したときの GitHub の時刻で、編集でも変わらないので使わない)。移行の前の行は `imported_at` が空で、`comments.seen` で決める。取り込みの前に開いていても、手元の時計がずれていても外れない。`seen_at` が無いスレッドは今の `comments.seen = 0` で決める。
- 外部キー: 今の `store/review.go` の、最後の下書きを消すとスレッドも消す所 (コメントのないローカルのスレッド) で、先に `thread_marks` の行を消す。スレッドを消すほかの所も同じにする (`grep -n 'DELETE FROM threads'`)。

## 2. 段階 6 (マイグレーション 17): ローカルのメモ

```sql
ALTER TABLE gh_replies ADD COLUMN memo INTEGER NOT NULL DEFAULT 0 CHECK (memo IN (0,1));
```

- メモは下書き (`state = 'draft'`) の行のままなので、今の 1 スレッドに 1 つの下書きの索引 (`gh_replies_live`) の枠を使う。そのスレッドで `r` を押すと、そのメモを直すことになり、保存で `memo = 0` に戻る。
- 「行の下書きは 1 つの変更に 100 まで」にメモも数える。超えたら「メモを消してください」と出す (メモは `D` で消せる)。

## 3. 段階 9 (マイグレーション 18): 会話と提案

```sql
CREATE TABLE agent_messages (
  id TEXT PRIMARY KEY, change_id TEXT NOT NULL REFERENCES changes(id),
  author TEXT NOT NULL,               -- user:tui / agent:mcp:<名前> / agent:cli / agent:ask
  kind TEXT NOT NULL DEFAULT 'say' CHECK (kind IN ('say','discarded','accepted','edited','request')),
  body TEXT NOT NULL CHECK (length(CAST(body AS BLOB)) BETWEEN 1 AND 65536),
  path TEXT, line INTEGER,            -- 行を指すとき (差分の中だけ)
  thread_id TEXT,                     -- スレッドについての発言 (渡したかの判定に使う。外部キーにしない)
  created_at TEXT NOT NULL
);
CREATE INDEX agent_messages_change ON agent_messages(change_id, created_at);
ALTER TABLE gh_replies ADD COLUMN accepted_at TEXT;   -- agent の提案を人が受け入れた時刻
```

- 捨てた提案は、文を `agent_messages` (`kind = 'discarded'`) に写してから `gh_replies` の行を消す。スレッドの下書きの枠を空けるため (人の `r` や頼み直しで、新しい下書きを作れる)。
- 受け入れ待ちの提案は、`written_by` が `agent:` で始まり `accepted_at` が無い行。人がそのスレッドで `r` を押すと、提案を直して受け入れることになる (`e` と同じ)。
- 上限: 1 つの変更に 2,000 件。超えたら古い `say` から消す (人の発言・`request` は消さない)。
- `thread_id` を外部キーにしないのは、スレッドを消すときに会話を残すため。読むときに無いスレッドは「消えたスレッド」と出す。

## 4. 段階 10 (マイグレーション 19): 頼みごと

```sql
CREATE TABLE agent_requests (
  id TEXT PRIMARY KEY,                       -- req_…
  change_id TEXT NOT NULL REFERENCES changes(id),
  kind TEXT NOT NULL CHECK (kind IN ('reply','fix','review')),
  note TEXT NOT NULL DEFAULT '' CHECK (length(CAST(note AS BLOB)) <= 2048),
  threads TEXT NOT NULL DEFAULT '[]',        -- 対象のスレッドの id (JSON、50 まで)
  head_oid TEXT NOT NULL,                    -- 頼んだときの head
  state TEXT NOT NULL CHECK (state IN ('queued','taken','done','failed','withdrawn','canceled')),
  taken_by TEXT, taken_at TEXT,
  worktree TEXT,                             -- @f: yugao が作った worktree の絶対パス
  result_oid TEXT, result_note TEXT CHECK (result_note IS NULL OR length(CAST(result_note AS BLOB)) <= 4096),
  created_by TEXT NOT NULL CHECK (substr(created_by,1,5) = 'user:'),
  created_at TEXT NOT NULL, updated_at TEXT NOT NULL
);
CREATE INDEX agent_requests_change ON agent_requests(change_id, state);
ALTER TABLE agent_messages ADD COLUMN request_id TEXT;  -- 外部キーにしない (古い頼みごとを消せるように)
ALTER TABLE gh_replies ADD COLUMN request_id TEXT;
```

- `queued → taken` は `UPDATE … WHERE id = ? AND state = 'queued'` の 1 行の更新で、変わった行が 0 なら「ほかの agent が受け取りました」で断る。
- `finish` は `state = 'taken' AND taken_by = <呼んだ書き手>` のときだけ。取り消し (`canceled`) のあとは「取り消された頼みごとです」で断る。
- 全体で 200 件を超えたら、古い `done`・`withdrawn`・`canceled` から消す。`agent_messages.request_id` は外部キーでないので、会話は残る (頼みごとが無ければ「前の頼みごと」と出す)。
- 段階 11 (`@f`) は表を足さない (`worktree`・`result_oid` はここで足す)。

## 5. store に持たないもの

- 移動の履歴・絞り込み・選んだタブ・`m` の設定 (プロセスの中だけ)。
- 送る前の確認の画面での入れ外し (今の決まり「画面での入れ外しは DB を変えない」のまま。承認の Tx でだけ `memo`・`accepted_at` を書く。design-send.md 2.1)。
- agent が見えているか: MCP サーバーが道具を受けるたびに、state のフォルダの `agent-seen.json` (時刻だけ、1 分に 1 回まで、`approvalkey` の `others-read.json` と同じ書き方) に書く。store には書かない (読む道具は store に書かない決まりのため)。
