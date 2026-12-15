# 設計: エージェントのレビューの案 (前半) と、全体の順番・決めること

後半 (Web の確認の画面での選び) は design-web.md。今の振る舞いは `openspec/specs/`。

## 1. 流れ

```
エージェント ── propose_review {change: "pr:42", event: "REQUEST_CHANGES", send_mode: "pending", reason}
   │            (MCP)  /  yugao review propose pr:42 --event REQUEST_CHANGES ... (CLI)
   ▼
review_proposals に 1 行 (書き手・head)   … GitHub には何も送らない
   │
   ▼ ユーザーが TUI の S (または yugao web) で確認の画面を開く
初めの値 = 案 (APPROVE は初めの値にしない・head が違えば使わない) + 「agent の案」の印
   │ 人が v・p で選び直せる (画面のメモリだけ。案は変わらない)
   ▼ y (web は本人確認) で承認 → 今の ApproveReview・ApproveVerified のまま
```

- 案は初めの値を決めるだけで、承認・指紋・送り出しの型は変えない (決めること 1 が C なら、初めの値にするかを決めるときに、outbox の `review_pr` の承認の時刻を読むだけ)。承認の指紋は今のまま画面の値 (`pv.Event`・`pv.SendMode`) から作る。
- 送るのは人の承認のあとだけ (ADR 0100)。エージェントは承認できない (`OpApproveReview` は人だけのまま)。

## 2. データ (マイグレーション 15)

`internal/store/schema.go` の末尾に 1 つ足す。13 は #166 (pr-edit)、14 は #169。outbox は作り直さない (送る操作の種類は増えない) ので、13・14 の CHECK とぶつからない。番号は取り込む順でリーダーが決める。

```sql
CREATE TABLE review_proposals (
  change_id   TEXT PRIMARY KEY REFERENCES changes(id),
  event       TEXT NOT NULL DEFAULT '' CHECK (event IN ('', 'COMMENT', 'APPROVE', 'REQUEST_CHANGES')),
  send_mode   TEXT NOT NULL DEFAULT '' CHECK (send_mode IN ('', 'submit', 'pending')),
  reason      TEXT NOT NULL DEFAULT '' CHECK (length(CAST(reason AS BLOB)) <= 1024),
  head_oid    TEXT NOT NULL,
  proposed_by TEXT NOT NULL CHECK (substr(proposed_by, 1, 6) = 'agent:'),
  proposed_at TEXT NOT NULL,
  CHECK (event <> '' OR send_mode <> '')
);
```

- 1 つの変更に案は 1 つ。置くたびに行を丸ごと置き換える (`INSERT … ON CONFLICT(change_id) DO UPDATE`)。消すのは行を消す。
- `proposed_by` の CHECK は use case の `actor.Check` の裏打ち (人の書き手の行を DB に作らせない)。
- 読むときは今の store と同じく termsafe の driver を通る。`reason` は表示の前に 1 行に畳んで切る (5 章)。
- 変更を消す・閉じるときに行は残してよい (閉じた変更の画面は開かない)。

## 3. ドメインと置く口

### 3.1 actor

- `actor.OpProposeReview Op = "propose_review"` を足す。表 (ADR 0101) は `{KindAgent}` だけ (`agent:cli`・`agent:mcp:*`)。`user:web` の `webOps` には入れない。
- `mineOnly` の逆の表 `theirsOnly` (`OpApproveReview`・`OpProposeReview`) を `actor` に置き、`review.Change.CheckOp` は「`theirs` でない変更で `theirsOnly` の Op なら `ErrNotTheirs`」に書き換える (今の `op == actor.OpApproveReview` の 1 行を表に)。

### 3.2 ドメインの型 (`internal/domain/review/proposal.go`、新)

```go
type ReviewProposal struct {
    ChangeID   ChangeID
    Event      string // "" | COMMENT | APPROVE | REQUEST_CHANGES
    SendMode   string // "" | submit | pending
    Reason     string // 1 KiB まで
    HeadOID    string // 置いたときの変更の head
    ProposedBy actor.Actor
    ProposedAt time.Time
}
const MaxProposalReason = 1024
func NewReviewProposal(c Change, by actor.Actor, event, sendMode, reason string, now time.Time) (ReviewProposal, error)
func (p ReviewProposal) Current(c Change) bool // p.HeadOID == c.HeadOID
var ErrProposalEmpty, ErrProposalReason, ErrProposalEvent, ErrProposalSendMode
```

- `NewReviewProposal` が確かめること: `c.HeadOID` が `review.ValidOID` (空の head に結んだ案は、いつも `Current` になってしまう)。`event` と `send_mode` の片方は空でない (`ErrProposalEmpty`)。値は表の中 (`outbox.ValidEvent` と同じ 3 つ、送り方は 2 つ)。`reason` は 1,024 バイトまで・正しい UTF-8・NUL を含まない (`ErrProposalReason`)。端末の制御文字は断らずに保存し、出すときに termsafe で取り除く (ほかのエージェントの文と同じ)。
- 種類の値の定数は `outbox` の `EventComment` などを使い、文字で比べない。

### 3.3 use case (`internal/app/review_proposal.go`、新)

```go
func (r *Review) ProposeReview(ctx, by actor.Actor, changeRef string, in ProposeReviewInput) (review.ReviewProposal, error)
func (r *Review) DiscardReviewProposal(ctx, by actor.Actor, changeRef string) error
type ProposeReviewInput struct{ Event, SendMode, Reason string }
```

- どちらも `actor.Check(by, OpProposeReview)` → 1 つの `store.Update` の中で `tx.Change(id)` → `c.State == StateClosed` なら `ErrChangeClosed` → `c.CheckOp(OpProposeReview)` (自分の PR は `ErrNotTheirs`) → `NewReviewProposal(c, by, …, r.now())` → `tx.PutReviewProposal(p)` (消すのは `tx.DeleteReviewProposal(id)`、無くてもエラーにしない)。
- 番は問わない (レビュアーの案と同じ)。案を置いても `turn` は変えない。
- 入力のエラーは `inputErr("event" / "send_mode" / "reason", err)` で、MCP の `isError` と CLI の終了コード 2 になる (今の `propose_reviewers` と同じ)。
- `AgentReview` (`internal/app/agent.go`) に 2 つのメソッドを足し、`archtest/agentface_test.go` の固定の表を直す。

### 3.4 store のポート

`app.ReadTx` に `ReviewProposal(id) (review.ReviewProposal, bool, error)`、`app.Tx` に `PutReviewProposal(p)`・`DeleteReviewProposal(id)`。実装は `internal/store/proposal.go` (新)。読んだ行が壊れている (DB を直に書き換えた: `event`・`send_mode` が表にない値・`proposed_at` が読めない・`proposed_by` が `actor.Parse` でエージェントの書き手にならない・`head_oid` が oid の形でない) なら、その案は無いものとして扱う (エラーにしない。sandbox が DB を書いてレビューの画面を開けなくすることを防ぐ)。

## 4. 初めの値 (確認の画面・`approval show`・`yugao web` に共通)

`internal/app/review_send.go` の `approvalLocal.localReview` (TUI の `PrepareReview` と `approval show` が共に通る 1 か所) で、今の初めの値 (`Event: ReviewComment`・`SendMode: sendModeOf(設定)`) を作ったあと:

1. 同じ `View` の中で `tx.ReviewProposal(c.ID)` を読む。無ければ今のまま。
2. `readmodel.ReviewPreview` に `Proposal *ReviewProposalView` を入れる (`Event`・`SendMode`・`Reason`・`By`・`At`・`Current bool`)。
3. `Current` (案の head が変更の head と同じ) のときだけ初めの値にする:
   - `SendMode` が空でなければ `out.SendMode = 案`。
   - `Event` が `COMMENT` か `REQUEST_CHANGES` なら `out.Event = 案`。`APPROVE` なら初めの値にせず (`COMMENT` のまま、質問 1 の B)、注記を足す (5 章)。
4. 案を当てたあと、TUI と同じ外しをする: `(*ReviewPreview).UnpickBlocked` (今の `internal/tui/review_send.go` の `unpickReviewBlocked` を readmodel に移したもの) を呼ぶ。案で pending になり、viewer の古いコミットの pending review に積めない行・本文があれば外す。これで TUI・`approval show`・Web の初めの値が同じになる (TUI からの呼び出しは残してよい。何度呼んでも同じ)。
5. `again` (保留・失敗の承認し直し) のときも同じ。ただし again の画面では前の承認が案より後なので、案は初めの値にならない (決めること 1 の C。案を置き直せば、また初めの値になる)。

- head が違う案 (作者が push した後の、古い案) は初めの値にせず、画面には「前の head への案 (使っていません)」とだけ出す。`approval show` には出さない (6 章)。
- 画面を作り直すとき (TUI の `gotReviewPrep`) は、今のとおり画面で選んだ種類と送り方を持ち越す。開いている間にエージェントが案を変えても、画面の選びは変わらない。
- 承認の指紋・`planReview` は変えない。案は承認の型に入らない。送ったあとも案は消さない (決めること 1)。

## 5. 画面 (前半)

### 5.1 TUI (`internal/tui/review_send.go` の描画と注記)

```
 レビューを送る  acme/api#42  "Fix parser"  (作者: octocat)
 送り方  ◉ 下書きに積む (pending)              p で切り替え   [agent の案]
 種類    ◉ 変更を求める (Request changes)      v で切り替え   [agent の案]
         agent:mcp:claude の理由: 境界の値で落ちる。テストがない
 ─────────────────────────────────────────────
 [x] 本文        …
 [x] parser.go:120-122 (RIGHT)  …
```

`APPROVE` の案のとき:

```
 種類    ◉ コメント (Comment)                  v で切り替え
         ⚠ agent は承認を勧めています。承認するなら v で選んでください (agent:mcp:claude)
         理由: 指摘は直っている
```

- 印は、今の値が案と同じ間だけ出す (`v`・`p` で変えたら消え、戻すと出る)。`APPROVE` の注記は目立つ色 (今の警告の色)。
- 理由は termsafe を通したエージェントの文で、`textfit.OneLine` で 1 行にし 120 文字で切る。書き手 (`agent:mcp:<名前>`) を付ける。
- 古い案: `前の head への agent の案があります (使っていません)` を注記に 1 行。
- 文は i18n の組 (`internal/tui` の組の変数)。

### 5.2 Web (前半は見せるだけ)

前半の `yugao web` は選びを変えられないので、TUI の初めの選び (案を当てたもの) をそのまま承認する。だまって案の値で承認させないため、`submit_review` の行に `approval show` と同じ案の欄 (6 章) を出し、`internal/webui/assets/app.js` が「agent の案」の印と理由 (`textContent`)・`APPROVE` の案の注記 (「承認するなら TUI で」) を描く。Touch ID の前の `<dialog>` にも種類と送り方を出し、案から来た値には印を付ける。`<dialog>` の値はページの手元の状態ではなく、`begin` の応答の項目 (`beginItem` に `event`・`send_mode`・`proposed` を足す、`internal/webui/approve.go`) から描く。後半はこの項目に選びの値を足す (design-web.md 3 章)。

### 5.3 CLI と MCP の出力

```
$ yugao review propose pr:42 --event REQUEST_CHANGES --send-mode pending --reason "境界の値で落ちる"
レビューの案を置きました: <change id> (REQUEST_CHANGES, pending)
ユーザーが確認の画面 (TUI の S・yugao web) で選んで承認すると送られます。

$ yugao review propose pr:42 --discard
レビューの案を消しました: <change id>
```

`--json` と MCP の結果 (同じ型 `readmodel.ReviewProposalResult`):

```json
{"change_id": "…", "proposal": {"event": "REQUEST_CHANGES", "send_mode": "pending",
 "reason": "境界の値で落ちる", "proposed_by": "agent:cli", "proposed_at": "…", "head_oid": "…"}}
```

消したときは `"proposal": null`。

## 6. `approval show --json` と MCP の `get_approval`

`review_pr` の画面の `op: "submit_review"` の `sends[]` の要素に、案が今の head のものであるときだけ足す (`readmodel.ApprovalSend`、`approval.go` の `screenOf`):

| 鍵 | 値 |
|---|---|
| `proposed_event` | 案の種類 (`APPROVE` も出す。`event` は初めの値なので `APPROVE` にはならない) |
| `proposed_send_mode` | 案の送り方 |
| `proposed_by` | 書き手 (`agent:mcp:<名前>`・`agent:cli`、store の列から) |
| `proposed_reason` | 理由 (`MaxApprovalBody` までで切り、termsafe) |

- 鍵を足すだけなので `schema_version` は 1 のまま (pr-edit が 2 に上げたあとは 1 と 2 の両方に出す)。案が無い・古いときは鍵を出さない (`omitempty`)。
- Issue の本文の 3 つに `proposed_reason` を足す。Web の画面がこの型を使うので、理由をブラウザに出すため (5.2)。

## 7. MCP の `propose_review` と CLI の `review propose`

| | MCP `propose_review` | CLI `yugao review propose [<change>]` |
|---|---|---|
| 変更 | `change` (省くと今のブランチ。ほかの人の PR は `pr:<番号>`) | `<change>` |
| 種類 | `event`: `COMMENT`・`APPROVE`・`REQUEST_CHANGES` (省いてよい) | `--event` |
| 送り方 | `send_mode`: `submit`・`pending` (省いてよい) | `--send-mode` |
| 理由 | `reason` (1 KiB まで、省いてよい) | `--reason` |
| 消す | `discard: true` (ほかの引数と一緒は入力のエラー) | `--discard` |

- 引数の意味は #166 の `update_description` とそろえる (渡したものだけを案に入れ、`null` と省略は同じ。消すのは `discard: true`、質問 5)。置くたびに全体を置き換える (前の案の `send_mode` は、今回渡さなければ残らない)。
- 道具の説明: 「ほかの人の PR のレビューの種類と送り方の案を置く。GitHub には何も送らない。案は確認の画面の初めの値になるだけで、選んで承認するのはユーザー。APPROVE の案は初めの値にならず、ユーザーが自分で選ぶ。案は今の head に結ばれ、作者が push したら使われない。自分の PR では使えない。discard: true で消す。」
- 書き込みの回数 (1 時間 600 回) に数える。注釈は `write`。
- 道具の数は 17 (web-anywhere の `open_approval_page` と合わせると 18。8 章)。名前に `approve`・`send` を含まない (spec の決まり)。
- `cmd/yugao/parity_test.go` に `review propose` と `propose_review` の行を足す。

## 8. ほかの設計との関係と、実装の順番

未承認の設計 2 つ (web-anywhere・pr-edit) のファイルは書き換えない。

| 相手 | 前提にすること | ぶつかるところと決め |
|---|---|---|
| pr-edit (#166) | マイグレーション 13。`approval show` の `schema_version` 2 | 案の鍵は v1・v2 の両方に足す。pr-edit の `edit_pr` の画面は Web で選びを持たない (design-web.md 3 章)。`update_description` の引数の決め (渡したものだけ・`discard`) にそろえる |
| #169 | マイグレーション 14 | 15 は新しい表だけで outbox を作り直さないので、CHECK の書き直しは要らない |
| web-anywhere (#167 後半) | 段 a の横断の web (段ごとの `bound`・challenge v2・版が変わった段だけ外す) | 後半はその上に作る (design-web.md 6 章)。MCP の道具の数: 先に入った方が 17、後の方が 18 にし、spec の「MCP の道具の一覧」を直す |

順番 (推奨):

1. **前半 (段 a・b)**: pr-edit 段 a (マイグレーション 13) と #169 (14) の後に取り込む。web-anywhere とは独立 (道具の数だけ合わせる)。
2. **後半 (段 c・d)**: web-anywhere 段 a の後。`internal/webui` の `screens.go`・`approve.go` と `app/webscreens.go` を両方が大きく変えるため、横断の形 (段ごとの `bound`) ができてから選びを足す方が書き直しが少ない。pr-edit 段 c (Web の `edit_pr`) とは前後どちらでもよい。

spec の差分 (`specs/agent-interface` の「MCP の道具の一覧」など) は今の main の文から書いている。先に web-anywhere か pr-edit が archive されたら、archive の前に数と文を合わせる。

## 9. 上限と信用しないもの (前半)

- 案はエージェントの入力: 種類と送り方は表の値だけ、理由は 1 KiB。DB の CHECK でも裏打ちする。
- 書き手: `by` は入り口が決める (`agent:cli`・`agent:mcp:<名前>`)。人の書き手 (`user:tui`・`user:web`) は `OpProposeReview` を持たないので案を置けず、DB の CHECK でも断る。
- エージェントは人の選びを変えられない: 人の選びは画面のメモリだけにあり、案は初めの値を決めるだけ。開いている画面の値は変わらず、承認の指紋は画面の値から作る。Web は承認の前に作り直して比べるので、見せた後に案が変わればその画面は外れる (今の決まり)。
- `APPROVE` は人が自分で選ぶ (質問 1 の B): ほかの人の PR の本文や差分がエージェントへの指示の入口になりうるため。
- 理由は人に見せるエージェントの文: termsafe を通し、TUI は 1 行で切る。Web は `textContent` だけで描く。

## 10. 段

前半と後半は別の PR。ブランチは段ごとに `fix-168-a` のように。

- **a. ドメイン・store・use case (前半)**: マイグレーション 15、`ReviewProposal`、`OpProposeReview`・`theirsOnly`、`ProposeReview`・`DiscardReviewProposal`、`localReview` の初めの値、`approval show` の鍵。
- **b. 入り口と文書 (前半)**: MCP・CLI、TUI の印、Web の印、文書。
- **c. Web の選び: app と readmodel (後半)**: design-web.md。
- **d. Web の選び: webui と文書 (後半)**: design-web.md。

## 11. テスト (前半)

- ドメイン: `NewReviewProposal` の境界 (両方空・表の外・理由 1,024 / 1,025 バイト・NUL・壊れた UTF-8)。`CheckOp` で自分の PR の `OpProposeReview` が `ErrNotTheirs`。表で `user:tui`・`user:web` が `OpProposeReview` を持たない。
- store: マイグレーション 15 の前後 (12〜14 の store から上げる)、CHECK (人の書き手・表の外の値・両方空・理由 1,025 バイト) が断る、置き換えと消す。
- use case: 自分の PR・閉じた変更を断り何も書かない。`discard` で消える。書き手が記録される。
- 初めの値: `REQUEST_CHANGES`・`pending` の案で TUI の `S` の画面と `approval show` の初めの値がそれになる。`APPROVE` の案は `COMMENT` のままで注記が出る。作者の push (head が変わる) 後の案は初めの値にならず、`approval show` に鍵が出ない。案のあと `v` で `COMMENT` にして `y` → 偽の GitHub の `event` が `COMMENT`。 `pending` の案と、viewer の古いコミットの pending review があるとき、`approval show` の行の `selected` が false で、TUI と同じ。決めること 1 が C なら、案の後に `review_pr` を承認すると次の画面で初めの値にならない。HEAD が空の変更に案を置けない。DB で `proposed_by` を `AGENT:x`・`user:tui` に書き換えた行は CHECK で入らず、読みで壊れた行は無いものとして画面が開く。
- 何も届かない: `propose_review` を呼んでも、偽の GitHub に問い合わせも mutation も届かない (受け入れ条件)。承認なしでは送られない。
- 入り口: MCP と CLI の出力が同じキーと値。`tools/list` が 17 で、名前の決まり (承認の語を含まない) を満たす。`approval show --json` に案が出る (受け入れ条件)。
- 信用しない: 理由に端末の制御文字・向きを変える文字を入れても TUI・`approval show`・Web に出ない。DB に表の外の `event` を直に書いても画面が開き、案は無いものとして扱われる。

## 12. 決めること (Issue で決まっていないもの)

- 決めたこと (2026-12-15 Issue のコメント): 1:C・2:A。
- 下書きに積む (`pending`) で承認したあと、同じ head でエージェントが `propose_review` をもう一度呼ぶと、新しい案は承認より後に置かれるので、また初めの値になる (案は変更ごとに 1 つで、置き直すと時刻も替わる)。テスト: 案 → `pending` で承認 → 案を置き直す → 次の画面の初めの値が新しい案になる。

1. **送ったあとの案**
   - A: 消さない。案は head に結ぶので、作者が push すれば使われなくなる。同じ head でもう一度送るときは、同じ案がまた初めの値になる
   - B: 承認して積んだときに同じトランザクションで消す
   - C: 消さないが、案を置いた時刻より後に同じ変更の `review_pr` の承認があれば、初めの値にせず「この案のあとに送ったレビューがあります」とだけ出す
   - 推奨: **C**。理由: 承認の核 (`queue`) に案の書き込みを足さずに済み (読むだけ)、同じ head で続けて送るときに `REQUEST_CHANGES` を二重に送りにくい。
2. **CLI の名前**
   - A: `yugao review propose` (Issue の例のまま)
   - B: `yugao review propose-review`
   - 推奨: **A**。理由: 今の `review reviewers` と並べて短い。MCP の `propose_review` とは `docs/cli.md` の対応表で結ぶ。
