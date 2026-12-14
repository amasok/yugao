# 設計: PR を出した後の題と本文の書き換え (`edit_pr`・`update_pr`)

Issue #166。決まったこと (Issue のコメントの質問 1〜9、すべて推奨案) はそのまま入れる。入り口の形・画面のモック・出力・テストは design-ui.md。

## 1. 流れ

```
エージェント (MCP update_description) / ダッシュボード (CLI review describe) / ユーザー (TUI の e)
   │ 案を置く (送らない)。書き手と、作ったときに見た GitHub の題・本文の要約を持つ
   ▼
pr_edits (変更ごとに 1 行)
   │ ユーザーが TUI の E (または yugao web) で画面を開く
   ▼
確認の画面 edit_pr: GitHub を読み (before)、案から after を作り、差分を出す
   │ y (web は本人確認) で承認 → outbox に update_pr を 1 つ、署名して積む
   ▼
送り出し: GitHub を読み直す → after と同じなら済み / before と違えば保留 / 同じなら updatePullRequest
```

- 案を置くのも消すのも、GitHub には何も送らない。送るのは人の承認 (TUI・Web) のあとだけ (ADR 0100)。
- 番 (user・agent) は問わない (質問 7)。コードに触れない操作なので。

## 2. データ (マイグレーション 13)

`internal/store/schema.go` の末尾に 1 つ足す。今の最後は 12。並行する web-anywhere は足さない。#169 (`link_pr`) も outbox を作り直すなら、取り込む順で後の方が 14 になり、CHECK を両方含むように書き直す (リーダーが順を決める)。

```sql
-- 13: PR を出した後の題と本文の書き換え (openspec/changes/pr-edit design.md 2 章)。
-- 案 (変更ごとに 1 つ)。NULL の欄は GitHub のまま変えない。seen_* は案を作ったときに
-- 見た pr_snapshots の題・本文の SHA-256 (16 進)。変える欄だけが持つ。
CREATE TABLE pr_edits (
  change_id  TEXT PRIMARY KEY REFERENCES changes(id),
  title      TEXT CHECK (title IS NULL OR length(title) BETWEEN 1 AND 256),
  body       TEXT CHECK (body IS NULL OR length(CAST(body AS BLOB)) <= 65000),
  seen_title TEXT CHECK (seen_title IS NULL OR length(seen_title) = 64),
  seen_body  TEXT CHECK (seen_body IS NULL OR length(seen_body) = 64),
  created_by TEXT NOT NULL CHECK (length(created_by) BETWEEN 1 AND 200),
  created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
  CHECK (title IS NOT NULL OR body IS NOT NULL),
  CHECK ((title IS NULL) = (seen_title IS NULL) AND (body IS NULL) = (seen_body IS NULL))
);
-- 取り込みが写す GitHub の題と本文 (質問 3)。text_read = 0 は 13 の前の行 (まだ読んでいない)。
ALTER TABLE pr_snapshots ADD COLUMN title TEXT NOT NULL DEFAULT '';
ALTER TABLE pr_snapshots ADD COLUMN body TEXT NOT NULL DEFAULT '';
ALTER TABLE pr_snapshots ADD COLUMN body_cut INTEGER NOT NULL DEFAULT 0;
ALTER TABLE pr_snapshots ADD COLUMN text_read INTEGER NOT NULL DEFAULT 0;
-- outbox を 11 と同じく作り直し、CHECK に ('edit_pr','update_pr') を足す。
CREATE TABLE outbox_v7 ( …11 と同じ列… ,
  CHECK ( …11 の 4 つ…
      OR (approval_kind = 'edit_pr' AND kind = 'update_pr')) );
INSERT INTO outbox_v7 (…全部の列…) SELECT …全部の列… FROM outbox;
DROP TABLE outbox; ALTER TABLE outbox_v7 RENAME TO outbox;
CREATE INDEX outbox_change ON outbox(change_id, state);
CREATE INDEX outbox_target ON outbox(target) WHERE target IS NOT NULL;
```

- outbox はどの表からも参照されない (5 の注記) ので `fkOff` は要らない。`pr_edits` は `changes` を参照するだけ。
- 列を足すだけの `pr_snapshots` は、今の行をそのまま残す。`text_read = 0` の行は「題と本文をまだ読んでいない」で、案を置く口は断る (3.2)。次の取り込みで 1 になる。
- store の driver は読んだ TEXT をすべて termsafe に通す (`termsafe_driver.go`)。`pr_edits` も `pr_snapshots` の題と本文も同じ。

## 3. 案 (pr_edits)

### 3.1 ドメイン

`internal/domain/review/edit.go` (新):

- `type PREdit struct { ChangeID; Title, Body *string; SeenTitle, SeenBody string; CreatedBy actor.Actor; CreatedAt, UpdatedAt time.Time }`
- `TextDigest(s string) string`: `NormalizeNL(s)` の SHA-256 (16 進)。`NormalizeNL` は `\r\n` を `\n` にする (4.3)。
- `(c *Change) CheckEditable() error`: ほかの人の PR は `ErrTheirs`、`open` は `ErrNotPublished` (PR を出す前は今までどおり `changes` の列)、閉じた変更は `ErrChangeClosed`。
- `ApplyEdit(cur *PREdit, title, body *string, by actor.Actor, snap PRSnapshot, now) (PREdit, error)`: 渡した欄だけを置き換え、渡さない欄は今の案のまま (案がなければ GitHub のまま、つまり NULL)。置き換えた欄の `Seen*` は `TextDigest(snap.欄)`。
  - 本文は ① `NormalizeNL` → ② `outbox.StripMarkers` (質問 5) → ③ `CanonBody` (末尾の空白を除く) の順にしてから、`ValidateDescription` と `termsafe.Safe` で確かめる (印を除くと U+FE0F の前の文字が変わることがあるので、確かめは最後)。題は `ValidateTitle` と `termsafe.Safe`。Safe でなければ `ErrEditUnsafe`。
  - 欄の値が写しの正規の形 (4.4 の `CanonBody`、題はそのまま) と同じなら、その欄は NULL (変えない) にする。
  - `cur.CreatedBy` が利用者 (`user:*`) で `by` がエージェントなら `ErrEditByUser` で断る。返信の下書きと同じく、ユーザーが書いた案はエージェントが置き換えも消しもできない。これは使い勝手のための決まりで、守りではない (7 章)。
  - 書き手は `by`。置き換えると書き手は最後に書いた人になる。

### 3.2 置く口 (`app.Review.UpdateDescription`)

今のメソッドを変える。`changes` の状態で分ける:

| 変更 | 振る舞い |
|---|---|
| `open` の自分の変更 | 今のまま (`changes` の `title`・`body`) |
| `published` の自分の変更 | 案を置く (下の手順)。結果に案を足して返す |
| ほかの人の PR・閉じた変更 | 今のまま断る |

`published` の手順 (1 つの Tx):
1. 変更の `edit_pr` の操作が `pending` か `sending` なら `ErrEditSending` で断る (「承認した書き換えを送っています。済んでから書いてください」)。`held`・`failed` は書いてよい (承認し直すことになる)。
2. `pr_snapshots` が無いか `text_read = 0` なら `ErrEditNotRead` (「PR の題と本文をまだ取り込んでいません。ユーザーが TUI でこの変更を開くか、エージェントが sync_reviews を呼ぶまで置けません」。CLI は取り込めない)。本文を変える案で写しが `body_cut = 1` なら `ErrEditTooLong`。
3. `ApplyEdit` で作り、`pr_edits` に書く (upsert)。
4. 案の欄がどちらも NULL になったら (写しと同じ)、案を消す (変えるものがない)。

消す口: `DiscardEdit(ctx, by, changeRef)`。actor の Op は `OpUpdateDescription`。案がなければ何もしない。`open` の変更では入力のエラー (「PR を出す前は案がありません」)。1 と同じく `edit_pr` が `pending`・`sending` の間は `ErrEditSending` で断る (承認した送りを、6.1 の 4 で保留にさせない)。ユーザーの案はエージェントからは消せない (`ErrEditByUser`)。

書き込みの回数 (MCP の 600 回) は今の `update_description` と同じく数える。CLI の書き手は `agent:cli`、MCP は `agent:mcp:<名前>`、TUI は `user:tui`。

### 3.3 読む口 (質問 3)

- 取り込み (`sync_plan.go` の `planSync`) は、読んだ PR の `title`・`body` を `NormalizeNL` だけして `pr_snapshots` に写す (題も `strings.Fields` などで整えない。整えると `seen_title` が GitHub と合わなくなる)。本文は 65,536 バイトを超えたら切って `body_cut = 1` (コメントと同じ、spec pr-sync)。自分の変更もほかの人の変更も写す。
- `readmodel.PRState` (`get_review`・`review show --json` の `pr`) に、自分の変更でも `title`・`body`・`external: true`・`read_at` (取り込んだ時刻。写しの古さを見る) を出す (今はほかの人の PR だけ)。自分の変更の `body` は `CanonBody` (yugao の印を除き末尾の空白を除く) で出し、印の数を `markers` に出す。エージェントはこれに足して案にすれば、差分は足した行だけになる。`body_cut` は `body_truncated: true`。
- `readmodel.ChangeDetail` に `pr_edit` (案。`title`・`body` は渡した欄だけ、`author`・`author_kind`・`updated_at`・`stale`) を足す。`stale` は 4.2 の 1 と同じ比べを `pr_snapshots` でしたもの。

## 4. 確認の画面 `edit_pr`

### 4.1 開く (`app.Publish.PrepareEdit(ctx, by, changeRef) (readmodel.EditPreview, error)`)

merge の `PrepareMerge` と同じ形。人 (`user:tui`・`user:web`) だけが呼べる (`actor.OpApproveEdit`、新)。

1. 変更を読み、`CheckEditable`・PR の結び付きの署名 (`linkVerified`) を確かめる。
2. 取り込み (`refresh` と `sync.ReadForSend`) で GitHub を読む。読んだ PR の node id・番号が結び付きと同じで、`OPEN` であること。
3. 取り込みのあとの store から、変更・案・操作を読み直す。
4. 下の判定 (4.2) を通れば、before・after・差分を持つ `EditPreview` を返す。通らなければ、わけを並べた `*EditBlockedError` (merge の `MergeBlockedError` と同じ形)。
5. viewer を読む (`Remote.Viewer`)。

before は 2 で GitHub から読んだ生の値 (`ReadForSend` の `review.PRRead` に足す `RawTitle`・`RawBody`。store の写しではない) を `NormalizeNL` したもの。画面に出すのは 4.2 の 2 で `termsafe.Safe` を確かめたあとだけ。生の値の欄を readmodel が読まないことを archtest で縛る。

案が無いときも開く (after = before)。ユーザーが `e` で書くため。そのまま `y` は「変わっていません」で断る。

### 4.2 開かないとき (わけは全部並べる)

1. **案を作った後に GitHub で変わった** (質問 4): 案が変える欄について `TextDigest(before.欄) != Seen欄`。「案を作った後に GitHub で題 (本文) が変わりました」。TUI はこのとき、案を消さずに直す道を出す (design-ui.md 1.2)。その欄が 2 に当たるときは 1 を出さない (写しは termsafe を通っているので、いつも違って見える)。
2. **画面で確かめられない文字** (質問 6): GitHub の題か本文 (`NormalizeNL` のあと) が `termsafe.Safe` でない。「GitHub の題 (本文) に、画面に出せない文字 (U+202E など) があります。GitHub で直してください」。最初の 1 つを `⟨U+XXXX⟩` で出す。
3. **本文が大きすぎる**: 案が本文を変え、GitHub の本文が 65,536 バイトを超える (写しが切られ、エージェントが元の本文を読めない)。
4. **ほかの承認が終わっていない** (質問 7、4.5)。
5. **PR が開いていない**・結び付きが確かめられない。
6. **送っている**: この変更の `edit_pr` が `pending`・`sending`。

### 4.3 改行

GitHub の画面で直した本文は `\r\n` を持つことが多い。termsafe は `\r` を落とすので、そのままでは 4.2 の 2 にいつも当たる。`\r\n` だけは `\n` と同じに扱う (`NormalizeNL`)。比べ・指紋・送る値はすべて `NormalizeNL` のあと。`\r\n` 以外の `\r` は 4.2 の 2 で断る。送ると GitHub の本文の改行は `\n` になる (画面に注記を出す)。

### 4.4 after と本文の印 (質問 5)

- 題: 案に題があればそれ、なければ before の題 (送らない)。
- 本文: 案に本文があれば `WithInherited(案, before)`、なければ before (送らない)。
  - `CanonBody(b)`: `StripOwnMarkers` と `StripMarkers` で印を除き、末尾の空白を `TrimRight` したもの。写しの `pr.body`・案・比べの正規の形。
  - `WithInherited`: `CanonBody(案)` に、before の中の yugao が書いた形の印 (`exactMarkerRE`、`<!-- yugao:op=<22 字> -->`) を、現れた順に `\n\n` で続けて足す (`WithMarker` と同じ形。最後の印が末尾に来るので `MarkerAtEnd` が読める)。印が無ければ `CanonBody(案)` のまま。
  - これで案の中から印を偽ることも消すこともできない。印の数を画面に出す (「yugao の印 1 つを引き継ぎます」)。
- after の本文が 65,536 バイトを超えたら断る (`github.ValidBody`)。
- 「変える欄」は、after と before (どちらも `NormalizeNL` のあと) が違う欄だけ。題も本文も同じなら「変わっていません」(画面は開くが `y` で断る)。

#### 4.5 ほかの承認との関係 (質問 7)

承認を積む `queue` は、変更の `held`・`failed`・`pending` の操作を種類を問わず捨てる。今の `canRespond(c, s, again)` は呼ぶ側 (TUI の `S` は `m.stuck()`、Web の `webScreen`) が渡す `again` が真なら終わっていない操作を許すので、`edit_pr` が保留のときに `S` で承認すると、保留の `edit_pr` が黙って捨てられる。そこで:

- `canRespond` の中で、`edit_pr` の終わっていない操作があれば、`again` に関係なく断る。`publish_pr` の失敗した `request_reviews` などを返信の画面で承認し直して捨てる今の流れは変えない。`edit_pr` のときの文は「書き換えの承認が終わっていません。E で承認し直すか、x で捨ててください」。`merge_pr` はもう `mergeOps` が止めている。
- `edit_pr` の画面と承認 (`editOps(s)`) は、ほかの種類の終わっていない操作があれば断り (4.2 の 4)、`edit_pr` の `pending`・`sending` があれば断る (4.2 の 6。TUI と Web が同時に承認したときも)。`again` は `edit_pr` の保留・失敗があるとき。
- `approval_gate.go` の `againOf` は種類を受ける (`againOf(s, kind)`)。TUI・Web・`approval show`・`approval list` の `again` も種類ごとにする。
- `edit_pr` の承認の `build` が返す `opsState` は、`edit_pr` の操作だけを持つ。`queue` が捨てるのは前の `edit_pr` の承認だけになる。

## 5. 承認と指紋

### 5.1 操作

`internal/domain/outbox/edit.go` (新):

```go
const ApprovalEdit ApprovalKind = "edit_pr"
const KindUpdatePR Kind = "update_pr"

type EditPayload struct {
    Owner, Name string; Number int; PRNodeID string
    SetTitle bool; BeforeTitle, AfterTitle string   // SetTitle false: 両方 ""
    SetBody  bool; BeforeBody,  AfterBody  string   // NormalizeNL のあと。AfterBody は印を引き継いだもの
    ProposedBy string                               // 案の書き手 (画面が見せたもの)
}
func EditDigest(p EditPayload, viewerID string) string
func NewEditApproval(a EditApproval) ([]Op, error)   // 人だけ (actor.OpApproveEdit)
func EditCheck(p EditPayload, s EditSeen) (r Report, decided bool)   // 6.1
func EditChangesIn(l i18n.Lang, a, b EditPayload) []string
```

- `EditDigest` は `["edit_pr", 小文字の owner, 小文字の name, number, pr_node_id, set_title, before_title, after_title, set_body, before_body, after_body, proposed_by, viewer_id]` の JSON の SHA-256 (merge の `MergeDigest` と同じ作り)。GitHub に送るもの (変える欄と after) と、送ってよい条件 (宛先・before・viewer) をすべて入れる。
- `KindOf(ApprovalEdit, KindUpdatePR)` だけを許す。`signedV2` の payload に `o.Edit` を足す。署名は今の鍵で (ADR 0100)。
- `actor` の表 (ADR 0101) に `OpApproveEdit` を足し、`user:tui`・`user:web` だけに許す。store の `approved_by` の CHECK (`user:tui`・`user:web`) もそのまま守る。

### 5.2 承認 (`ApproveEdit`・Web の `ApproveVerified`)

`editPlan` (approvalPlan) の `build` は、画面の値 (`EditPreview`) を Tx の中の今と比べ、1 つでも違えば `ErrChanged`:

- 結び付き (owner・name・番号・node id) と viewer。
- 案: 今の `pr_edits` から 4.4 で作った after と書き手が、画面のものと同じ (案が承認の直前に書き換えられたら承認しない)。ユーザーが画面の `e` で直したときは、その時点で案 (`user:tui`) を書いてから画面を作り直すので、同じ比べになる。
- 4.5 の終わっていない操作。

GitHub の before は Tx の中では確かめられない (画面が開いたときに読んだもの)。承認のあとに GitHub で変わっていれば、送る直前の読み直し (6.1) で保留になる。

Web は今の `planOf`・`opOf` に `readmodel.EditPreview` を足す (`ApprovalDigests` の指紋もこの `build` から)。TUI の `ApproveEdit` は merge と同じく `refuseWebApprove`。

## 6. 送り出し

`opHandlers` に 1 行足す (表にない種類は送らないまま):

```go
{outbox.ApprovalEdit, outbox.KindUpdatePR}: {send: (*sender).sendEdit, first: true, write: editWrite, finish: finishEdit},
```

Remote (`ghsync.Sender`) に 2 つ足す。どちらも `outbox.Verified` を受ける:
- `PullRequestText(ctx, v) outbox.EditSeen` — `{Failed *Report; Found bool; NodeID, State string; Title, Body FieldSeen; At time.Time}`。`FieldSeen` は生の値を外に出さず、`IsBefore`・`IsAfter` (payload と `NormalizeNL` で比べた結果) だけを持つ (比べは ghsync の中。生の文を termsafe を通さずに出してしまわないため)。
- `UpdatePullRequest(ctx, v) outbox.Report` — `updatePullRequest(input: {pullRequestId, title?, body?})`。`SetTitle`・`SetBody` の欄だけを送る。応答の `pullRequest { title body }` を ghsync の中で after と比べ、違えば `Result.Warning` だけを持つ (outbox の `result` に生の本文を残さない)。

### 6.1 `sendEdit` (送る直前の読み直し、質問 4 と Issue の受け入れ条件)

0. 先に手元の確かめをする: 結び付きの署名と今の結び付きで `EditDigest` を計算し直して記録と比べ (下の 3)、今の案と比べ (下の 4)、`checkViewer`。GitHub を読み直してから送るまでの窓を短くするため。
1. `PullRequestText` で読む。失敗はその `Report` で終える。
2. `EditCheck(p, s)`:
   - 見つからない・node id が違う → 保留 (`Moved`、「PR が見つかりません」)。
   - `OPEN` でない → 保留 (「PR が閉じられました」)。
   - 変える欄のすべてで `NormalizeNL(GitHub) == after` → 済み (`Sent`。送れたか分からなかった前の送りが届いていた、または誰かが同じにした)。
   - 変える欄のどれかで `NormalizeNL(GitHub) != before` → 保留 (「承認の後に GitHub で題 (本文) が変わりました」。一部の欄だけ after のときは「GitHub の題と本文の一部だけが承認したものになっています」)。
   - どれでもない → 続ける。
3. (0 の中) 指紋の計算し直し (merge の 2 と同じ。payload を書き換えた行は、その前に署名で止まる)。違えば保留 (`EditChangesIn` の文)。
4. (0 の中) 今の `pr_edits` から作った after が payload と違えば保留 (「承認の後に案が変わりました」)。3.2 で送っている間の書き込みと消しは断るので、ここに当たるのは store を外から書き換えたときだけ。
5. 読み直しのすぐあとに `sendNow` (`begin` で `first_sent_at` を記録 → `UpdatePullRequest` → `finish`)。GitHub に条件付きの更新はないので、1 と 5 の間にほかの人が書いた本文を上書きする窓は残る (短くするだけ)。

### 6.2 送ったあと

- 応答の題と本文が after と同じ → 済み。
- 応答はあったが after と違う (GitHub が書き換えた・同時の編集) → 済み、警告「送りましたが、GitHub の今の本文は承認したものと違います」。もう一度は送らない (送り合いにしない)。
- `finishEdit` (済みを書く Tx): `pr_edits` の案から作った after が送ったものと同じなら、案を消す。違えば残す。同じ Tx で、**応答の**題と本文 (送った値ではない) を取り込みと同じ形 (4.4) で `pr_snapshots` に写し、`read_at` を今にする。続けて次の案を置いても「変わりました」にしないため (#166 の確認、2026-12-15)。応答が無ければ写さない。

### 6.3 送れたか分からないとき (データの安全性)

応答が切れた・時間切れ・5xx は、今の `first: true` の操作と同じく `sending` のまま (`verify` の印) 残り、次の送り出しで 6.1 から照合する。本文に印は入れず、中身で照合する:

| 読み直した GitHub | 扱い |
|---|---|
| 変える欄が after と同じ | 済み (二重に送らない) |
| before と同じ | 届いていない。送り直す (試みた回数を数え、`MaxAttempts` で失敗) |
| どちらでもない | 保留 (ほかの人が書き換えた。ユーザーが見て承認し直す) |
| 読めない | そのまま。次に確かめ直す |

before と同じに戻っていた (送ったあとに誰かが元に戻した) ときも送り直すことになるが、そのときの書き換えは承認したものと同じ値なので、害は小さい。

## 7. 上限と信用しないもの

- 案: 題 256 字・本文 65,000 バイト (今の `ValidateTitle`・`ValidateDescription`)、制御文字・向きを変える文字は断る。store の CHECK でも同じ上限。
- GitHub から来た題と本文は、画面・JSON・エラーに出すとき termsafe を通す (4.2 の 2 で、通して変わるものは画面を開かない)。差分は `termsafe.Text` の行で出す。
- 書き手 (`created_by`) は store の列から出す。本文の中の「ユーザー: …」のような文は書き手にならない。画面に書き手を出し、`ProposedBy` を指紋に入れる (承認のあとで書き手の列だけを書き換えても、記録の指紋は承認したときの書き手のまま)。store を直接書けるもの (sandbox) は `created_by` を `user:tui` に偽れるので、`gh_replies.written_by` と同じく、書き手は見せるためだけに使い、`user:tui` でも確かめや既定を変えない。守りは、人が画面で before・after を見て承認することと、署名。
- エージェントが承認できる口は作らない。MCP の `update_description` と CLI の `review describe` は案を置く・消すだけ (spec agent-interface)。

## 8. 段

1. **a. ドメインとマイグレーション**: 13、`review.PREdit`・`ApplyEdit`、`outbox` の `edit.go`、actor の表、store の `pr_edits` の読み書きと `pr_snapshots` の列、取り込みが題と本文を写す。
2. **b. 送り出しと GitHub**: `ghsync`・`github` の 2 つ、`opHandlers` の行、`sendEdit`・`finishEdit`、`PrepareEdit`・`ApproveEdit`・Web の `planOf`、4.5 の判定。
3. **c. 入り口と文書**: MCP・CLI の案を置く口、`get_review` の `pr`・`pr_edit`、TUI の `E`、Web の画面、`approval show` の v2 と `approval list`、文書。

## 9. 決めること (Issue で決まっていないもの)

1. **承認待ちの一覧 (`approval list`) の `kind` に `edit_pr` を足す扱い**。一覧も `schema_version` 1 で `kind` の値の集合を約束している。
   - A (推奨): 一覧も 2 に上げ、`--schema-version 1` (MCP の `list_approvals` にも) では `edit_pr` の件を出さず `hidden` に数える。`approval show` と同じ決まりで 1 回で上げる。
   - B: 一覧は 1 のまま、`edit_pr` の件を出さない。
   - C: 一覧は 1 のまま、`kind` は増えうると約束を書き換える。
2. **一覧に出す変更**。今は横断の画面の ●・⏸・✗ の行と同じ (エージェントの番は出ない)。
   - A (推奨): 案のある `published` の変更は、番を問わず `edit_pr` の件を出す。ダッシュボードが積んだ案を、エージェントが作業中でも一覧で見られる。横断の画面と `status` は変えない。
   - B: 今のまま (ユーザーの番・保留・失敗の行だけ)。
3. **`\r\n` の扱い** (4.3)。
   - A (推奨): `\r\n` は `\n` と同じに扱い、送ると `\n` になる。ほかの `\r` は断る。
   - B: `\r` を含む本文はすべて画面を開かない (GitHub の画面で直した本文の多くが開けなくなる)。
4. **ユーザーが書いた案をエージェントが置き換えられるか** (3.1)。
   - A (推奨): 置き換えも消しもできない (返信の下書きと同じ)。
   - B: 最後に書いた人の案になる。
5. **横断の画面に案の印を出すか**。9 の 2 を A にしても、横断の画面と `status` には案が出ず、TUI で気づくには変更を開くしかない。
   - A (推奨): 横断の行の題の前に `✎` を出す (TUI だけ。`status --json` は v1 のまま変えない)。
   - B: 出さない (概要の 1 行だけ)。
