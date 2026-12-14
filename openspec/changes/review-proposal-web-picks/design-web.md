# 設計: Web の確認の画面での選び (後半、段 c・d)

design.md の続き。今の `yugao web` は `openspec/changes/archive/2026-12-07-web-approval/` (ADR 0112)。web-anywhere (段 a) の後に作る前提で書き、その前の形との違いは 7 章に書く。

## 1. 決め (Issue のコメントの 2・3・4)

- 選べるのは TUI の確認の画面と同じもの。ただしレビュアーは今の候補 (案・設定・前の依頼・レビューした人) の含める・外すだけで、名前を書いて足す (`+`) のは TUI (質問 2 の B)。本文の編集 (`e`) はしない。
- 選びを変えても GitHub を読み直さない。画面を開いたときの読み (`Prepare*` の結果) を持ったまま、選びを当てて画面と指紋を作り直す。GitHub を読み直すのは今のとおり承認の直前 (`begin`) だけ (質問 3 の B)。
- 選びはサーバーのメモリに画面ごとに持つだけで、store に書かない。Web の書き手 `user:web` に許す書き込みは承認だけのまま (質問 4 の A、ADR 0112 の 2)。

## 2. 選び (`internal/app/webpicks.go`、新)

### 2.1 型

```go
// WebPicks は画面に当てる人の選び。鍵は readmodel.WebChoices の key。
type WebPicks struct {
    Items     map[string]bool // "line:<thread>"・"body:<thread>"・"reply:<thread>"・"resolve:<thread>" → 送るか
    Resolve   map[string]bool // "reply:<thread>" → 送るときに解決も
    Reviewers map[string]bool // "rv:<GitHub の node id>" → 頼むか
    Event     string          // review_pr
    SendMode  string          // respond_pr・review_pr
    Method    string          // merge_pr
    Draft     *bool           // publish_pr
    Task      *bool           // publish_pr (Asana のリンクを本文の末尾に付けるか)
}
type WebPick struct{ What, Key, Value string; On bool } // 1 回の変更 (5 章の要求)
func (w WebPicks) With(p WebPick) (WebPicks, error)    // 1 つを足した写し。形だけ確かめる
func ApplyWebPicks(preview any, w WebPicks) (any, error) // 純粋な関数
```

- 持つのは人が触ったものだけ (触っていないものは `Prepare*` の初めの値)。作り直した画面の初めの値が変われば、指紋か見せた中身が変わるので、その画面は `begin` で外れる (3 章)。そのため、開いた後にエージェントが案や下書きを変えても、人の選びはだまって書き換わらない。
- 鍵はスレッドの id とレビュアーの node id で、画面の中の並びの番号を使わない (作り直すと並びが変わりうる)。

### 2.2 `ApplyWebPicks` の決まり

`preview` の写しに当てる。当てられないものがあれば全体をエラー (`ErrBadPick`、何も当てない) にする:

| 画面 | 選び | 当てられないとき |
|---|---|---|
| `publish_pr` | `Draft`、`Task` (`TaskLink` が空なら `true` は不可。`false` は `TaskOff = true`)、`Reviewers` (`CanPick` の候補だけ `true` 可) | 鍵が画面にない・選べない候補 |
| `respond_pr` | `Items` (`reply:`・`resolve:`、`CanSend` のものだけ `true` 可)、`Resolve` (`CanResolve` の返信だけ)、`Reviewers` (`CanPick` だけ)、`SendMode` (2 つ) | 同上・表の外の値 |
| `merge_pr` | `Method` (`Allows(m)` のものだけ) | 許されていない方法 |
| `review_pr` | `Items` (`line:`・`body:`・`reply:`・`resolve:`、`CanSend` だけ)、`Resolve`、`Event` (3 つ)、`SendMode` | 同上 |

- 「鍵が画面にない」は、その画面の `Choices` (4 章、見せている範囲だけ) の鍵と比べる。見せていないスレッドの鍵は当てない。
- 送り方を pending にしたときは、TUI と同じ外しをする: レビューの画面は積めない行・本文を外し (`(*ReviewPreview).UnpickBlocked`、段 a で readmodel に移す。design.md 4 章)、返信の画面は積めない会話の返信を外す (今の `internal/tui/respond.go` の `blockedBody`・`unpickBlocked` を `RespondPreview.BlockedBody`・`(*RespondPreview).UnpickBlocked` に移し、TUI と Web の両方が呼ぶ)。
- 積めないもの (pending で積めない行・本文・会話の返信) を `true` にする選びは、黙って外さず `ErrBadPick` にする (TUI の `space` が入れさせないのと同じ)。
- `Event` は pending のときは使わない (今の `planReview` と同じ)。`APPROVE` は人が Web で選んでよい (人の選び)。
- 承認できない組 (提出なのに pending review がある、本文も行もない変更の依頼、など) はここでは断らず、指紋を作る `ApprovalDigests` (`planOf`) が今のとおり断り、画面に「承認の指紋を作れません: <わけ>」と出る。

### 2.3 画面を作り直す口

```go
// WebScreenPicked は base (開いたときの画面) に picks を当てた画面。GitHub を読まない。
func (p *Publish) WebScreenPicked(ctx, by actor.Actor, base WebScreenIn, picks WebPicks) (WebScreenIn, error)
// WebScreenAgain は今の口に picks を足す: Prepare* で作り直し、同じ picks を当てる。
func (p *Publish) WebScreenAgain(ctx, by actor.Actor, change, kind string, picks WebPicks) (WebScreenIn, error)
```

- `WebScreenPicked`: `actor.Check(by, OpApprove)` → `ApplyWebPicks(base.Preview, picks)` → 今の `webScreen` の後半 (見せるスレッドを store から読み、`readmodel.WebScreenOf`) を関数に分けて使う。`Preview` は当てたもの。
- `WebScreenIn` に `Base any` (当てる前の `Preview`) を足し、`Preview` は当てた後にする。選びは常に `Base` から当て直す (重ねて当てない)。
- 承認の口 (`ApproveVerified`・`ApprovalDigests`・`planOf`) は変えない。当てた `Preview` を渡すだけで、`ApproveInputOf(pv)` (publish の draft・タスクのリンク・レビュアー)、`planRespond`・`planMerge`・`planReview` が今のとおり画面の値から操作と指紋を作る。`ApproveInputOf` の説明の「TUI の初めの選び」を「画面の値」に改める。

## 3. 承認との結び (`internal/webui`)

`bound` (見せた画面) に足す: `base app.WebScreenIn` (当てる前)・`picks app.WebPicks`・`rev int` (選びを変えるたびに 1 増える)。`fingerprint`・`shown` は当てた後の画面のもの。

1. **選びを変える** (`POST /api/screens/pick`、5 章): `rev` が今の `b.rev` と同じときだけ受ける。`WebScreenPicked` と `bind` (`ApprovalDigests`) で指紋と見せた中身を作り直した新しい `*bound` (`rev+1`) を作る。今の `b` は書き換えない (4 の写し)。そのとき出していた challenge (`s.session`) は、どの画面のものでも捨てる。
2. **`begin`**: 要求を `{"screens": [{"id", "rev"}]}` に変える。ページが見ている `rev` がサーバーの `b.rev` と違う画面は外し、「選びが変わりました。見直してください」と返す。残りは今のとおり作り直すが、`WebScreenAgain(…, b.picks)` に選びを渡し、作り直した指紋・見せた中身・最後の承認が `b` と同じものだけを challenge に入れる。`sessionItem` に `rev` を持つ。`beginItem` に、サーバーが当てた後の値 (種類・送り方・方法・draft・Asana のリンク・送る数・頼む人) を足し、ページの `<dialog>` はこれだけから描く (6 章)。
3. **`finish`**: 項目ごとに今の `s.set` の `b` を引き、無い (読み直し・承認のあとに `s.set` が変わった) か、`b.rev` が `sessionItem` の `rev` と違えば、「中身が変わりました」でその画面を承認しない。合うものは今のとおり `ApproveVerified` (トランザクションの中で指紋を作り直して比べる)。
4. **写しとロック**: `pick` は `screenSet` の写し (`order`・`byID` を写し、その画面だけ新しい `*bound`) を作り、`s.mu` の中で `s.set` を入れ替える。読み手 (`getScreens`・`postBegin`) は `s.mu` で受け取った `set` を最後まで使い、書き換えられない。ロックは `buildMu` → `mu` の順に取る。`pick` は `buildMu` を取ってから `busy` を確かめ、承認を進めている間は断る (`msgBusy`)。`begin` は画面を作り直して `session` を置くまで、`finish` は `session` を取り出して `busy = true` にするまで `buildMu` を持つ (送り出しの間は持たない)。

- 「選びを変えた後、古い指紋で作った challenge の assertion では承認できない」(受け入れ条件) は、選びを変えると session を捨てること (1) と、`finish` で `rev` を比べること (3) で守る。session の項目は変える前の選びを当てた画面なので、どちらも無ければ、人が見ている内容と違う内容を積んでしまう。
- **人が見ていない選びを承認させない**: ページの cookie を持つ同じ利用者のプロセス (web-anywhere の後は `web open --print-url` でトークンを得られる、エージェントを含む) や、別のタブは、`pick` を送れる (承認はできない)。ほかから選びを変えられても、(a) `begin` はページが見ている `rev` と違う画面を外し、(b) Touch ID の前の `<dialog>` はサーバーが当てた後の値だけを描くので、人は署名する中身を見てから本人確認する。ページは `pick` の応答のほか、`begin` で外されたときも一覧を読み直して描き直す。
- 一覧の読み直し (`/api/screens/refresh`) は選びと session を捨てる (画面の id も変わる)。ページは読み直す前に「選びは初めに戻ります」と確かめる。
- store の版が変わったときは今のとおり (web-anywhere の後は、その段の画面と選びを捨てる)。

## 4. 画面の型 (`internal/readmodel/webscreen.go`)

`WebScreen` に `Choices *WebChoices` (開く画面だけ、`approval show` には出さない) を足す:

```go
type WebChoices struct {
    Items     []WebChoiceItem     // 送るものの行ごと
    Reviewers []WebChoiceReviewer // 候補 (見せる順は今の画面と同じ)
    Events    []string            // review_pr: COMMENT, REQUEST_CHANGES, APPROVE
    SendModes []string            // respond_pr・review_pr
    Methods   []string            // merge_pr: 許された方法だけ
    Draft     *bool               // publish_pr
    Task      *bool               // publish_pr (リンクが無ければ nil)
}
type WebChoiceItem struct {
    Send       int    `json:"send"` // sends[] の位置
    Key        string `json:"key"`
    CanPick    bool   `json:"can_pick"`
    CanResolve bool   `json:"can_resolve,omitempty"`
}
type WebChoiceReviewer struct {
    Key      string        `json:"key"`
    Name     termsafe.Text `json:"name"`
    Team     bool          `json:"team,omitempty"`
    Source   string        `json:"source"`
    Selected bool          `json:"selected"`
    CanPick  bool          `json:"can_pick"`
    Why      termsafe.Text `json:"why,omitempty"`
}
```

- 今の値 (送るか・解決・種類・送り方・方法・draft) は `sends[]` の今の欄 (`selected`・`resolve`・`event`・`send_mode`・`method`・`draft`・`task_link`) がそのまま示す。`Choices` は「何を選べるか」だけを足す。
- 見せていないスレッド (`hidden_items`) の行は `Items` に入れない (その画面はもともと Web で承認できない)。
- `Choices` は `shown` (見せた中身の SHA-256) に入る。

## 5. 要求 `POST /api/screens/pick`

```
POST /api/screens/pick
{"screen_id": "…", "rev": 3, "pick": {"what": "item", "key": "reply:th_01…", "on": false}}
{"screen_id": "…", "rev": 4, "pick": {"what": "event", "value": "REQUEST_CHANGES"}}
→ 200 {"screen": <screenJSON。rev・approval_fp・web_approvable・why_not_web を含む>}
→ 400 選べないもの (わけ) / 409 rev が古い・承認中・一覧にない画面
```

- `what`: `item`・`resolve`・`reviewer`・`event`・`send_mode`・`method`・`draft`・`task`。
- 守りは今の `POST` と同じ (`guard.go` の `allowPost`: cookie・ページの CSRF のトークン・ちょうど同じ `Origin`・`Content-Type: application/json`・本文の上限)。`guard.go` の `POST` の道の表に足す。受け取るのは画面の id・`rev`・1 つの選びだけで、指紋・中身・書き手を受け取らない。
- 回数: 選びの変更は GitHub を読まないが、`ApprovalDigests` が store と git (差分) を読むので、1 秒に 5 回まで (`429`)。止まるまでの時間 (`touch`) を延ばす。
- `screenJSON` に `rev` を足す。

## 6. ページ (`internal/webui/assets/app.js`・`index.html`・`app.css`)

```
┌ review_pr  acme/api pr:42 "Fix parser" (作者: octocat) ───────────── 承認の指紋 3fa1c0e2b9d4 ┐
│ 送り方  ( ) すぐ送る  (•) 下書きに積む                         [agent の案]                  │
│ 種類    [ 変更を求める ▾ ]   (コメント / 変更を求める / 承認)   [agent の案]                  │
│         agent:mcp:claude の理由: 境界の値で落ちる。テストがない                              │
│ ─ 送るもの ──────────────────────────────────────────────────────────────────────────────── │
│ [x] 本文 (agent:mcp:claude)                         …                                         │
│ [x] parser.go:120-122 (RIGHT)                       …                                         │
│ [ ] a.go:3 への返信   [ ] 解決も                      …                                         │
│                                                         [選んだ画面を Touch ID で承認]        │
└───────────────────────────────────────────────────────────────────────────────────────────────┘
┌ respond_pr  feature/x → main ───────────────────────────────────────────────────────────────────┐
│ レビュアー  [x] octocat (レビューした)  [ ] acme/core (設定)  [-] hubot (頼み済み)               │
│             名前で足すのは TUI の + で                                                           │
└───────────────────────────────────────────────────────────────────────────────────────────────┘
┌ merge_pr  方法 [ squash ▾ ] (許された方法だけ) ┐  ┌ publish_pr  [x] draft  [x] Asana のリンク ┐
```

- 部品は `<input type=checkbox>`・`<select>`・`<input type=radio>` を DOM で作り、文字は `textContent` だけ。変えたら `pick` を送り、返った画面で描き直す (失敗したら元に戻して、わけを出す)。
- `APPROVE` を選ぶと、その画面の枠に注意の色と「承認 (Approve) として送ります。送ったら取り消せません」を出す (TUI の注記と同じ文)。
- Touch ID の前の `<dialog>` は、`begin` の応答の `items` (サーバーが当てた後の値: 種類・送り方・方法・draft・Asana のリンク・送る数・頼む人) だけから描き、ページの手元の状態を使わない。ページの値と違う画面があれば、その画面に「ページの表示と違います。見直してください」を出し、`<dialog>` で承認させない。
- `begin` には、画面ごとにページが描いている `rev` を送る。
- 承認中 (`busy`) は部品を押せなくする。

## 7. 前提 (web-anywhere) との違い

| | web-anywhere の後 (推奨の順) | web-anywhere の前に入れる場合 |
|---|---|---|
| 選びを持つ所 | 段ごとの `bound` (`scope` つき) | 今の `bound` |
| `rev` の確かめ | `finish` で項目の `(scope, change)` ごとに | 項目の画面ごとに |
| 版が変わったとき | その段の画面と選びを捨てる | サーバーが止まる (選びも消える) |
| web-anywhere の担当がすること | なし | `bound` の `base`・`picks`・`rev` を段の `bound` に移す |

pr-edit の `edit_pr` の画面は選びを持たない (`Choices` は nil、`pick` は 400)。`WebScreenAgain` の `picks` は空で渡す。

## 8. 文書と ADR

- ADR 0115 (新) 「Web の確認の画面の選び」: ADR 0112 の表の「Web の送るものの選び ×」を「メモリだけで ○ (store に書かない、名前で足すのと本文の編集は ×)」に。理由 (承認の場所を 1 つにする) と守り (3 章: session を捨てる・`rev` の比べ・`begin` の `rev`・`<dialog>` はサーバーの値) と、脅威 (cookie かトークンを持つ者は選びを変えられるが、人が見たものだけを承認する) を書く。web-anywhere の ADR 0114 と番号がぶつかるので、後に入る方が番号を合わせる。
- `docs/web.md` の「merge の方法・判定・送る返信・draft・レビュアーは TUI の初めの選びのまま」を、選べるものと選べないもの (名前で足す・本文の編集) に書き換える。英語版 `docs/en/web.md` も。
- `CLAUDE.md` の `internal/webui` の行に `POST /api/screens/pick` と、選びはメモリだけを足す。

## 9. テスト (後半)

- `ApplyWebPicks`: 画面の種類ごとに、表の当てられないもの (鍵が無い・`CanSend` でない・`CanPick` でない・許されていない方法・表の外の種類) が `ErrBadPick` で、元の `preview` が変わらない。当てたものから作った指紋が、同じ値を TUI で選んだときの指紋と同じ。
- 受け入れ条件: Web の画面で種類を「変更の要求」、送り方を「下書きに積む」に変えて承認すると、偽の GitHub が受けた要求がその内容で、`web_approvals` の challenge と記録の指紋が変えた後の内容のもの。
- 受け入れ条件: 選びを変えた後、変える前に `begin` で受けた challenge に署名した assertion を `finish` に送ると承認されず、送り出しの行が増えない (session が捨てられた場合と、session を残して `rev` だけ違う場合の両方を、`Server` の中を直に組んで確かめる)。
- 受け入れ条件: Web でレビュアーを 1 人外して承認すると、偽の GitHub の `requestReviews` にその人がいない。
- ほかからの選び: ページが rev N を見ている間に、ほかの要求で `pick` (種類を `APPROVE`) が送られて N+1 になり、ページが rev N で `begin` を送る → その画面は challenge に入らず「選びが変わりました」。`begin` の応答の `items` の値が、サーバーが当てた後の値である。
- 同時に動かす: `pick` と `getScreens`・`begin` を並べて `-race` で回しても、壊れた JSON・指紋の混ざりが出ない。`refresh` のあとの `finish` は承認しない。
- 返信の画面で送り方を pending にすると、積めない会話の返信が外れる。積めない行・会話の返信を `true` にする `pick` は 400。見せていないスレッドの鍵は 400。
- 守り: `pick` に cookie なし・CSRF のトークンなし・違う `Origin`・`text/plain` を送ると断り、選びが変わらない。`rev` の古い `pick` は 409。承認中の `pick` は 409。1 秒に 6 回目は 429。
- エージェントが人の選びを変えられない: 選んだあとに `propose_review` で案を変えても、画面の種類は人の選びのまま変わらず、その画面は承認されない (web-anywhere の後は `begin` で「中身が変わりました」で外れる。前はサーバーが止まる)。前の選びでも、案の値でも送られない。`ApplyWebPicks` の単体のテストで、`Base` の初めの値が案で変わっても人が触った値は当てた値のままであることも確かめる。
- `refresh` で選びが初めに戻る。`edit_pr` の画面 (pr-edit の後) に `pick` は 400。
