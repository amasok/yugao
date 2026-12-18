# 設計 (データと作る口): 承認の組と理由

design.md 1 章で決めたことのうち、データ・中身の指紋・組を作る口・理由を書く。

## 1. データ (マイグレーション 23)

```sql
CREATE TABLE approval_groups (
  id           TEXT PRIMARY KEY CHECK (length(id) = 24 AND substr(id,1,4) = 'grp_'
                 AND substr(id,5) NOT GLOB '*[^a-z2-7]*'),
  reason       TEXT CHECK (reason IS NULL OR length(reason) BETWEEN 1 AND 6000),
  created_by   TEXT NOT NULL CHECK (length(created_by) BETWEEN 7 AND 128 AND created_by GLOB 'agent:*'),
  created_at   TEXT NOT NULL,
  rev          INTEGER NOT NULL DEFAULT 0 CHECK (rev BETWEEN 0 AND 1000000),
  discarded_at TEXT,
  discarded_by TEXT CHECK (discarded_by IS NULL OR discarded_by IN ('user:tui','user:web'))
) WITHOUT ROWID;
CREATE TABLE approval_group_items (
  group_id     TEXT NOT NULL REFERENCES approval_groups(id),
  n            INTEGER NOT NULL CHECK (n BETWEEN 1 AND 10),
  change_id    TEXT NOT NULL REFERENCES changes(id),
  kind         TEXT NOT NULL CHECK (kind IN ('publish_pr','respond_pr','merge_pr','review_pr','edit_pr','link_pr')),
  digest       TEXT NOT NULL CHECK (length(digest) = 64 AND digest NOT GLOB '*[^0-9a-f]*'),
  head_oid     TEXT NOT NULL,
  label        TEXT CHECK (label IS NULL OR (length(label) BETWEEN 1 AND 64 AND label NOT GLOB '*[^A-Za-z0-9._-]*')),
  excluded_at  TEXT,
  excluded_by  TEXT CHECK (excluded_by IS NULL OR excluded_by IN ('user:tui','user:web')),
  approved_at  TEXT,
  approval_id  TEXT,
  PRIMARY KEY (group_id, n),
  UNIQUE (group_id, change_id)
) WITHOUT ROWID;
```

- `reason` は確かめたあとの**見える形** (4 章) で書く。500 文字の各字が `⟨U+E0041⟩` (9 字) になっても収まる上限にする。
- `digest` は中身の指紋 (2 章)。`head_oid` は作ったときの変更の head (store の値) で、一覧が store だけで「中身が変わった」を安く判じるため。
- `rev` は組の版。外す・戻す・捨てる・承認のたびに 1 増やす。web の画面と challenge はこれに結ぶ (design-approve.md 3 章)。
- `approved_at`・`approval_id` は、組の承認と、承認したあとの承認し直しで書く (design-approve.md 4 章)。`link_pr` は outbox の行を持たないので `approval_id` は NULL で、`approved_at` だけ。
- 1 つの組に 1 つの変更から 1 件 (`UNIQUE (group_id, change_id)`)。1 つの変更の 2 つの画面は、同じ Tx で承認すると後の build が前の承認を見て断るか、前の承認を捨てるため。
- **生きている組**: 捨てておらず、承認も外しもしていない件 (`approved_at IS NULL AND excluded_at IS NULL`) がある組。1 つの store で 50 まで (超えたら `ErrGroupFull`)。
- **片付け**: 組を作る Tx で、捨てた組と生きていない組は作って 7 日、生きている組は 30 日を過ぎたら、件と一緒に消す。
- 読むだけの `ReadOnly` は、今のとおり版がちょうど同じでないと「古い版」として出す (`approvalColumns` に 2 つの表を足す)。

## 2. 中身の指紋 (`app.GroupDigest`)

組に結ぶのは、**エージェントが変えられる中身**の指紋。承認の指紋 (`ApprovalFingerprint`) は GitHub の読み (viewer など) を含み、`Prepare*` を動かさないと作れないので使わない。

- 関数: `app.GroupDigest(ctx, tx ReadTx, git GroupGit, c review.Change, kind string) (string, error)` (`internal/app/group_digest.go`)。store の Tx と、git のネットに出ない読み (`refs/heads/<head>` の oid) だけを使う。書き手を取らず、何も書かず、GitHub に触れない。
- 値: `["yugao-group-digest/v1", <change id>, <kind>, <材料…>]` の JSON の SHA-256 (hex)。材料は種類ごとに決めた順。

| 種類 | 材料 (どれも store か git の今の値) |
|---|---|
| 共通 | 変更の id・役 (自分の / ほかの人の)・head の枝と、その枝の今の oid (自分の変更は git の `refs/heads/<head>`、ほかの人の PR は store の取り込んだ head の oid)・base の枝 |
| `publish_pr` | 変更の PR の題と本文 (store の値)・レビュアーの案 (名前の並び)・下書きの PR の印 |
| `respond_pr` | 送る候補の返事の下書き (スレッドの id・下書きの id・本文の SHA-256・解決の印)・会話のコメントの下書き (id・本文の SHA-256)・受け入れた修正のコミット |
| `merge_pr` | マージの方法の既定 (設定と store の値)・取り込んだ PR の head の oid |
| `review_pr` | レビューの案 (種類・送り方・`reason` の SHA-256・書き手)・送る候補のコメントの下書き (id・本文の SHA-256・位置) |
| `edit_pr` | 書き換えの案 (題と本文を変えるか・後の題・後の本文の SHA-256・書き手・時刻) |
| `link_pr` | 取り込みの案 (リポジトリ・番号・head・base・書き手・時刻) |

- 入れないもの: `publish_pr` の task link と `PushRuns`、`respond_pr` の `FixLinks`。承認のときに、いつもの承認の指紋と確認の画面で中身を確かめるため。

- 決まり: 材料は、その種類の `Prepare*` が画面の既定の値を決めるのに読む store の行を**全部**入れる。迷ったら入れる (入れすぎは `changed` が増えるだけで安全な向き)。GitHub から読む値 (viewer・PR の状態・リポジトリの id) は入れない。
- テスト: 種類ごとに、材料を 1 つずつ変えると指紋が変わること、同じ中身で 2 回作ると同じこと、時刻・viewer・GitHub の PR の状態だけを変えても変わらないこと。reviewer は表と `Prepare*` の読みを比べる。
- 使う所: 組を作る (3.2)、組の画面の件の状態 (design-approve.md 1 章)、`queueGroup` の Tx の中の比べ (design-approve.md 2 章)、単独の承認の `ErrInGroup` (design-approve.md 4 章)、捨てる対象 (design-approve.md 3 章)。

## 3. 組を作る (`group_approvals`・`yugao approval group`)

### 3.1 引数

```json
{
  "items": [
    {"change": "chg_ab12", "kind": "respond_pr", "group": "req-7"},
    {"change": "chg_cd34", "kind": "respond_pr", "group": "req-7"},
    {"change": "chg_ef56", "kind": "edit_pr"}
  ],
  "reason": "依頼 #7 の 2 つの返事です。どちらもテストの指摘への答えなので、一緒に送ってください。"
}
```

- `change`: `get_approval` の `change` と同じ読み方。MCP の `repo` があれば、そのリポジトリの中。bare の形の登録では、`s.face` の `Target` を `items[0].change` で決め、ほかの件もその面 (同じ共通ディレクトリの store) で引く。引けない件は何件目かを言って断る。
- `kind`: 画面の種類 6 つのどれか。`group`: 任意、`^[A-Za-z0-9._-]{1,64}$`。`reason`: 任意 (4 章)。
- 件は 1〜10。同じ変更を 2 回は断る (引き方の違いも、引いたあとの id で比べる)。
- CLI: `yugao approval group --file <path|->`。中身は同じ JSON、64 KiB まで (読む前に `io.LimitReader`、パスは `safefile.Read`: 通常のファイルだけ・シンボリックリンクを追わない)。`--json` で MCP と同じ答え。書き手は `agent:cli`。

### 3.2 確かめと書き方

1. 引数の形 (件の数・`kind`・`group`・理由) を確かめる。誤りは `InputError` で、欄の名前は `items[2].kind` のように何件目かを言う。誤りの文に理由の中身を写さない。
2. 各件について、store だけの段 (`approval list` の `gatesOf` と同じ判じ) で、その種類の画面が開くかを見る。開かない件 (エージェントの番・送る途中など) があれば、何件目とそのわけ (`why_not` の文) を返し、何も書かない。`Prepare*` は呼ばない (GitHub を読まない)。
3. 1 つの書き込みの Tx で:
   - 各件の中身の指紋 (2 章) と head を作る。
   - 同じ変更が、ほかの生きている組で、外しておらず承認しておらず指紋が同じ件として入っていれば `ErrInGroup` (その組の id) で断る。
   - 各件の変更に、2 で読んだあとに承認が入っていれば (その変更のいちばん新しい承認の id が 2 のときと違えば) 断る。
   - 片付け (1 章) をし、生きている組が 50 を超えるなら `ErrGroupFull`。
   - 組と件を書く。
4. 書き込みの回数に数える (MCP の 1 時間 600 回)。出来事は書かない。

### 3.3 答え

```json
{
  "group_id": "grp_k3m9q2x7a4b5c6d7e8f9",
  "items": [
    {"n": 1, "change_id": "chg_ab12", "kind": "respond_pr", "group": "req-7", "web_path": "/c/acme/app/chg_ab12"},
    {"n": 2, "change_id": "chg_cd34", "kind": "respond_pr", "group": "req-7", "web_path": "/c/acme/app/chg_cd34"},
    {"n": 3, "change_id": "chg_ef56", "kind": "edit_pr", "web_path": "/c/acme/app/chg_ef56"}
  ],
  "reason_kept": true,
  "next_action": "人が TUI のダッシュボード (4 承認待ち) か yugao web で組を見て承認します。open_approval_page で web に開けます。状態は get_approval で読めます。"
}
```

## 4. 理由

- **役目**: 「この承認をしてほしい理由」だけ。計画そのものの承認の役目は持たない。道具の説明・agent の案内・画面の枠の見出しでそう書く。
- **上限**: 500 文字 (rune) かつ 20 行 (`\n`・U+2028・U+2029 の数 + 1)。先にバイトで見る (`len(s) > 4*500` ならすぐ断る)。超えたら断り、切らない。前後の空白を落とし、空なら無いのと同じ。
- **断る文字**: 正しくない UTF-8、C0 (`\n` とタブを除く。`\r` も断る)、DEL、C1 (U+0080〜U+009F)。断りの文は「何文字目に U+001B」の形。
- **残す文字**: 双方向の書式文字・見えない文字・タグ文字・異体字セレクタは断らず、**書く前に見える形にする**: U+2028・U+2029 を `\n` にし、各行を `termsafe.Visible` に通す (`⟨U+202E⟩`)。store の driver は読むときに見えない文字を消すので、見える形で書かないと画面で気づけない。絵文字の直後の U+FE0F 1 つは `Visible` が残す (今のまま)。
- **出すとき**: 行ごとに頭に `│ ` を付け、書き手の名前の付いた枠に入れる (design-ui.md 1.3)。理由に「yugao が確かめました」のような行を書いても、画面の行に見えない。一覧には 1 行目だけ (`textfit.OneLine` のあと 120 文字まで)。
- **変えられない**: 書く口は組を作るときだけ。人も変えない。
- `get_approval` の `rationale` は見える形の文字列 (asagao は生の文字で返す)。docs/agents.md にこの違いを書く。
