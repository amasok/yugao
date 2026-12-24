# 設計: 承認の流れ (`approval-flow`)

TUI の骨組みは design-tui.md。段と終わりの条件は tasks.md。

## 1. 今の姿

### 1.1 種類ごとの流れ

承認の種類 (`readmodel.Screen*`) は 6 つ。ほかに、複数の件を 1 回で承認する「組」と、送信箱を通らない「早送り」がある。app の関数は、書いてなければ `Publish` のもの。

| 種類 (キー) | 準備 | 見せる値 | 照合 (トランザクションの前 / 中) | TUI の承認 | 送信 | TUI の画面 |
|---|---|---|---|---|---|---|
| PR を出す `publish_pr` (`P`) | `Prepare` | `PublishPreview` | `planPublish` / `publishPlan.build` | `Approve` | `Send` | `pubView` (publish.go) |
| 返信など `respond_pr` (`S`) | `PrepareRespond` | `RespondPreview` | `planRespond` / `respondPlan.build` | `ApproveRespond` | `Send` | `sendAllView` (sendall.go・respond.go) |
| ほかの人の PR のレビュー `review_pr` (`S`) | `PrepareReview` | `ReviewPreview` | `planReview` / `reviewPlan.build` | `ApproveReview` | `Send` | `sendAllView` (sendall.go・review_send.go) |
| マージ `merge_pr` (`M`) | `PrepareMerge` | `MergePreview` | `planMerge` / `mergePlan.build` | `ApproveMerge` | `Send`、後片付け | `mergeView` (merge.go) |
| 題と本文 `edit_pr` (`E`) | `PrepareEdit` | `EditPreview` | `planEdit` / `editPlan.build` | `ApproveEdit` | `Send` | `editView` (edit.go) |
| リンク `link_pr` (`B`) | `Sync.PrepareLink` | `LinkPreview` | `Sync.planLink` (GitHub を読み直して指紋を比べる) / `linkApproval.apply` | `Sync.ApproveLink` | 送らない。直後に取り込む | `linkView` (link.go) |
| 組 (まとめて) | 件ごとの準備 (`Model.prepareItem`) | 件ごとの値 | 件ごとの照合 + `queueGroup` (rev・件の過不足) | `ApproveGroup` | `Send`、リンクは取り込み | `groupView` (group.go) |
| 早送り (`F`) | `FastForward.PrepareFastForward` | `FFPreview` | `RunFastForward` の中 | `RunFastForward` | 送信箱を通らない | `ffView` (fastforward.go) |

- **署名して入れる所は 1 つ**: `approvalCore.queueIn`。`planX` が値の形を確かめて id を作り、`build` が store・git と比べて操作を作る。リンクだけは操作を作らず、`linkApproval` が store に書く。
- **ブラウザ**: `webScreen` が準備を種類で分け、`ApprovalDigests` が同じ `build` で指紋を作り、`ApproveVerified`・`ApproveVerifiedGroup` が指紋を照らして同じ `queueIn` を通る。早送りは無い。
- **ブラウザが始めるとき (`postBegin`)** は、画面を作り直し、指紋・画面の JSON 全体のハッシュ (`shown`)・最後の承認の id (`LastApproval`)・承認できるか (`approvable`) を比べる。指紋に入らない注意書きが動いただけでも止まる。
- **写しが 2 つ**: PR を出す画面から承認の入力を作るのは、ブラウザは `ApproveInputOf`、TUI は `pubView.approve` の手書き。欄を足すと片方を忘れうる。
- **CLI**: `approval show`・`approval list` で見るだけ。承認の口は無い。

### 1.2 種類で分けている所

| 場所 | 何を分けるか |
|---|---|
| app/webapprove.go | `planOf`・`opOf` (`any` の型の switch)、`screenKinds`、リンクの別扱い |
| app/webscreens.go | `webScreen`・`screenInOf`・`WebScreenAgain` |
| app/webpicks.go | `ApplyWebPicks` |
| app/group_digest.go・groups.go・group_approve.go | `groupMaterials`、組を捨てるときの案、リンクの別扱い |
| app/approval_list.go・webscreens.go | 一覧の行の中身、`latestOf` |
| domain/review/group.go、readmodel/approval.go | `GroupKinds`、`ScreenKey`・`approvalKinds` (出力の版 1)・`screenKinds` (版 2) |
| webui/approve.go | `repoOf` |
| cli/approval.go | `listScreenName`・`screenName` |
| tui | group.go の `prepareItem`・`groupGist`・`groupKindWord`・`gist`・`preview`・`discardText` (捨てる案のある種類の手書き)、view.go の `laneTitle`、cross.go の `sendingNow`、remote.go の `approvalOpen`、body_confirm.go の `rereadCmd`・`pickAgain.on`、dash_results.go の `dashSendRow` |

変更の状態で「どの画面を開くか」を決める `gatesOf`・`kindsOf`・`latestOf`・`dashSendRow` と、種類ごとに中身が違う一覧の行は、種類の写しではないので残す。

### 1.3 すでに済んでいること

- payload の欄が指紋と違いの言葉に入っているかは、`digest_fields_test.go` が reflect で見ている (#326)。入れない欄はわけ付きの表にある。**足すものは無い**。
- 遅れて届いた結果は `late.Reply`・`prepSlot`・`openLate`・`swap`・`confirmOn` に寄っている (#344)。骨組みはこの上に作る。

### 1.4 見つけた不具合 (先に別の修正で直す)

`webui/approve.go` の `repoOf` に `EditPreview` の分岐がない。`postBegin` は空のリポジトリを「変わった」として外すので、**ブラウザの HTTP の道では `edit_pr` を承認できない**。仕様 (`openspec/specs/pr-publish`) と docs/web.md は「できる」としている。ユースケースのテスト (`wire/web_edit_test.go`) は `ApproveVerified` を直接呼ぶので気付かない。断る側に倒れるので、余計に送ることはない。

段 2 で `repoOf` を型のメソッドにすると、この不具合もついでに直る。リファクタリングの中で黙って動きを変えないため、段 1 より前に `fix-<Issue>` として直し、HTTP の道のテストを足す (6 章の 1)。

## 2. 目指す形

### 2.1 確認の画面の型 `readmodel.Screen`

```go
// Screen is the values of one confirmation screen.
type Screen interface {
	ScreenKind() string // Screen*
	ScreenChange() string
	ScreenRepo() string // owner/name
	isScreen()          // このパッケージの型だけ
}
```

6 つの Preview が値で満たす。`WebScreenIn.Preview`・`Base`、`ApproveGroup` などの `any` を替える。`FFPreview` は満たさない。権限 (`actor.Op`) は readmodel に置かず、app の表に持つ。

- ポインタも型の上では満たしてしまう。nil とポインタは、今と同じく `tBadScreen` で断る (メソッドを呼ぶ前に確かめる)。
- 準備が失敗したときは、ゼロ値ではなく nil の `Screen` を返す (`Preview != nil` で「開けた」と見る所があるため)。どちらも段 2 でテストを足す。

- 選ばなかった案: **総称の `Approval[T]`**。6 つを 1 つの並び (組) に入れるとき、結局 interface が要る。
- 選ばなかった案: **`Kind` と 6 つのポインタを持つ構造体**。「種類はマージなのに中身は題と本文」が作れる。

### 2.2 app の種類の表 (`internal/app/approval_kinds.go`)

表は 2 つに分ける。`GroupDigest`・`Groups.Discard`・`ChallengeInput.check` は `Publish` を持たずに種類で分けるので、`Publish` の要る列を同じ表に置けない (初期化の循環にもなりうる)。

```go
// パッケージの表。Publish を使わない。
type screenKind struct {
	name       string   // readmodel.Screen*
	op         actor.Op // 承認に要る権限 (今の opOf)
	group, web bool     // 組・ブラウザで承認できるか。書き忘れは「できない」
	put        func(*readmodel.ApprovalScreenIn, readmodel.Screen) // 今の screenInOf
	picks      func(readmodel.Screen, WebPicks) (readmodel.Screen, error) // nil: 選べるものが無い
	materials  func(ReadTx, review.Change) ([]any, error) // 組の指紋の材料
	discard    func(Tx, actor.Actor, time.Time, review.ChangeID) error // 組を捨てるとき。nil: 案が無い
}

// 種類ごとの行を、Publish のメソッド (switch 1 つ) が返す。
type screenFlow struct {
	prepare func(...) (readmodel.Screen, error) // ブラウザの準備 (今の webScreen の分岐)
	plan    func(...) (approvalPlan, error)     // link_pr は nil
}
```

- 2 つの表の種類が同じであることと、TUI の `discardText` が案ありとする種類が `discard` のある種類と同じことを、テストで見る (後者がずれると、捨てる前の問いが事実と違う)。
- 行は総称の `kindOf[T readmodel.Screen](...)` で作り、型の変換はその中の 1 か所だけにする。違う型なら今と同じ `tBadScreen` で断る。
- 6 種類の `group`・`web` は、今はどちらもすべて `true`。`web` は「承認の口が受けるか」で、件ごとの `whyNotWeb` (切れている・リポジトリの中の設定など) は今のまま webui に残す。
- **指紋**: リンク以外は、`plan` → `build` → `readmodel.ApprovalFingerprint` の今の 1 本。リンクは `linkStillOpens` と `LinkPreview.Fingerprint`。`plan` が nil の種類は、リンクの道 (`planLink`) 以外に行かない。
- `ApproveX` の公開の関数は残す。`archtest/publish_test.go` が名前で「TUI だけが承認する」を守っているため。
- `review.GroupKinds` (store の検査に使う) と `readmodel` の一覧 (出力の版) はその層に残し、「表と同じ」をテストで見る。版 1 の `approvalKinds` は 4 つのまま固定する。
- 表に入れないもの: 早送り、CLI の名前 (文は cli の組)、TUI の描画。

- 選ばなかった案: **種類ごとの型に全部のメソッドを持たせる**。リンク (`Sync` が持つ) と材料 (store だけを読む) が、使わない依存まで持つ。`opHandlers` と同じ「表」にそろえるほうが読みやすい。
- 選ばなかった案: **domain に表を置く**。準備と計画は store・git・GitHub を使うので、層の決まりに反する。
- 選ばなかった案: **`ApproveX` を 1 つの `ApproveScreen` に**。名前で守っている archtest が弱くなる。

### 2.3 「見せたもの」と「承認するもの」の照合

2 つに分けて行う。

**(a) 欄の扱いの表 (テスト)**。`internal/app/screen_fields_test.go`。`digest_fields_test.go` と同じやり方で、6 つの Preview の欄 (入れ子と並びの中も) を reflect で 1 つずつ変え、結果を表と照らす。見る結果は 3 つ: `ApprovalDigests` の指紋、`build` が作る操作 (`Viewer` を含む)、承認が下書きに書く選び (`respondPicks`・`reviewPicks`)。表に無い欄は失敗。

| 扱い | 変えたときの期待 | 例 |
|---|---|---|
| `checked` 照合する | 断る | `HeadOID`・`PRNodeID`・送る本文・`PushRunsOf`・`Fix.OID` |
| `sent` 送る値・選び | 通り、指紋が変わる | `Method`・`Event`・`Draft`・`ViewerID` |
| `kept` 記録に残る | 通り、指紋は同じ。署名した操作か、下書きの選びが変わる | `Viewer` (login は署名の文に入る)・`ReviewItem.Capped`・選んでいない行の `CanSend` |
| `told` 知らせるだけ | 通り、3 つとも同じ。**わけを書く** | `Warnings`・`Approvers`・`BodyThreads` |

- 元にする画面は「承認が通る」もの。条件で扱いが変わる欄 (`Fix`・`PendingReview`・`FromProposal`) は、元の画面を分けて見る。
- 並びは「1 件減らす」「中の欄を変える」の両方。わざとゆるい所 (取り下げが見せた後に減ったのは通す。増えたのは断る) は、行を分けて書く。
- リンクは操作を作らず、画面の指紋を GitHub の読み直しと比べるので、`ApprovalDigests` ではなく `ApproveLink` で見る。
- 表は `ApproveInputOf` を通るので、TUI の手書きの写しは見ない。段 1 で「`pubView` が渡す入力 = 選びを載せた画面の `ApproveInputOf`」のテストを足し、段 9 で TUI も `ApproveInputOf` を使う。
- この表が見るのは「画面にある欄」だけ。画面に出していない store の新しい材料は見つけられない。材料を足すときは画面に欄を足す、という決まりを `approvalPlan` のコメントに書く。

**(b) 照合の部品 (`internal/app/approval_match.go`)**。写しになっている 2 つだけを関数にする。

- `samePR`: 結び付きの署名・owner・name・番号・node id。返信・レビュー・マージ・題と本文の 4 つの `build`。枝の名前など、種類に固有の比べは `build` に残す。
- `sameDraft`: 下書きのまま・同じスレッド・同じ変更・同じ本文。レビューの 3 か所と返信の 1 か所。本文の作り方 (`draftBody` / `replyBody`) は、値ではなく**関数で**渡し、下書きの確かめのあとに呼ぶ。`replyBody` は git を読み失敗もするので、先に呼ぶと断る文が変わる。
- 画面を作る側の「生きている下書き」(`respondItems`・`reviewThreadItems` の 2 か所) は `liveDrafts` にする。

まとめないもの: `reviewNow`・`respondNow`・`recordReview`・`recordRespond` (送った後や送る直前で、合わないときの扱いが「断る」ではなく「空にして保留」)、`groupDrafts` (質問だけのスレッドを除く)、`settleDrafts`。条件をそろえると動きが変わる。

- 選ばなかった案: **材料を作り直して丸ごと比べる**。漏れは無くなるが、知らせるだけの欄 (残りのスレッドの数・注意書き) が動いただけで、今は通る承認が断られる。git の読みもトランザクションの中で増える。
- 選ばなかった案: **欄に struct の tag で扱いを書く**。readmodel が承認の決まりを持つことになり、tag の書き間違いも結局テストで見る。

### 2.4 表示の文を `termsafe.Text` に

- 対象: `MergePreview`・`LinkPreview`・`EditPreview`・`PublishPreview` の残り、`RespondPreview`・`ReviewPreview` とその中の `SendItem`・`RespondItem`・`ReviewItem`・`RespondReviewer`・`ReviewProposalView`。
- 決め方は `docs/design/termsafe-text.md` の表のまま。id・oid・指紋・決まった語 (`Method`・`Event`・`SendMode`・`Kind`・`MergeState`) と、照合だけに使う `Owner`・`Name` は `string`。
- **送る本文 (`SendItem.Body`) も `Text`** にする。`PublishPreview.Body`・`EditPreview.AfterBody` と同じ形。送るのは画面の値ではなく、照合を通った store の本文にする。もし `Text` にして文が変わるものがあれば、照合が合わず断る側に倒れる。
- テスト: `internal/readmodel/screen_text_test.go` が、6 つの Preview と `FFPreview` の `string` の欄を reflect で集め、わけ付きの一覧と照らす。一覧に無い `string` は失敗。
- 署名のもとの `Viewer.Login` などは `.String()` で渡し、バイトを変えない (3 章の 1 で固める)。
- 選ばなかった案: **本文は `string` のまま一覧に書く**。だまされたときの害が一番大きい欄だけ、型の守りから外れる。

## 3. 変えないことと、それを固めるテスト

「足す」は段 1 で、今のコードのまま通るテストとして書く。

| 変えないこと | 今あるテスト | 段 1 で足す |
|---|---|---|
| 1. 署名と指紋のもと (前の版の承認・組・web の記録がそのまま使える) | `signed_v1_test`・`signed_fields_attack_test`・`digest_fields_test`、PR を出す・返信の値の固定 (`reviewers_attack_test`・`text_test`) | レビュー・マージ・題と本文の指紋と署名の文、`ApprovalFingerprint`・`LinkFingerprint`・6 種類の `GroupDigest` の**実際の値**を固定 |
| 2. 組とブラウザで承認できる範囲・権限 | `TestAttackDigestsMatchTheTUIApprovalOfEveryKind` (`edit_pr`・`link_pr` は入っていない)・`TestApproveVerifiedRefuses`・`TestAttackApproveGroupWriters` | 6 種類すべて × (組・ブラウザ・要る権限) の表。知らない種類と nil は断る |
| 3. 照合 | `TestRespondChangedAfterOpening`・`TestAttackTamperedPreview`・`TestAttackMergeApproveWithStalePreview`・`TestApproveSuggested` など | 2.3 (a) の欄の表 |
| 4. 1 つのトランザクションで全部か何も無し・取り消しの順 | `TestApproveGroupAllOrNone`・`TestAttackGroupRollbackLeavesNothing`・`TestApproveGroupRevokesOnlyWhenAllPass`・`TestDiscardOpRevokesFirst` | なし |
| 5. 承認できる入り口 | `archtest/publish_test`・`webactor_test`・`verified_test` | なし |
| 6. ブラウザの本人確認 (Touch ID / 鍵) | `web_approve_test`・`web_approve_attack_test`・`webprover_test`・webui の `page_test`・`groups_test` | HTTP の道で 6 種類すべてを承認する (段 0。6 章の 1 で B なら、段 1 で「5 種類は承認、`edit_pr` は断る」) |
| 7. ブラウザで見せた後に変わったら始めない (`postBegin` の 4 つの比べ) | `TestCrossOneScreenChangedAfterShown`・`TestCleanupChangedSinceShown` | 指紋は同じで注意書きだけ変わった・最後の承認だけ変わった → 外す |
| 8. TUI の守り (1 秒・貼り付け・busy・開き直し・聞き直し・読み直し中) | design-tui.md 3 章 | design-tui.md 3 章 |
| 9. 画面・キー・文・JSON | 種類ごとの画面のテスト、`approval_show_test`、`scripts/helpkeys -check` | なし |

段 2 以降で、段 1 と上の表のテストの**期待する値を書き換えない**。型の名前に合わせる直しだけを許し、レビューで見る。

## 4. 危ない所

- **`group`・`web` の列**で範囲が広がる。→ 表のテストの期待は、表から作らずに手で書く。
- **`samePR`・`sameDraft`** で条件が 1 つ落ちる。→ 欄の表が、種類ごとに 1 欄ずつ断ることを見る。加えて `/mutation` で条件を 1 つずつ外して、落ちることを確かめる。
- **断る順**が変わると、出る文が変わる。→ 関数に出すときも、比べる順はそのままにする。
- **表の初期化**が自分を参照する (Go の初期化の循環)。→ `Publish` の要る列をパッケージの変数に置かない (2.2 の 2 つの表)。
- **`shown`** は画面の JSON のハッシュなので、型を替えて JSON の欄が落ちると、その欄の変化で止まらなくなる。→ 段 2・3・5・6 で JSON が前と同じことを見る。

## 5. 手間に見合うか

- 段 1〜4 (固める・型・表・照合) は、写し漏れを機械で見つけるようにする段で、効き目が大きい。
- 段 5・6 (`termsafe.Text`) は型を替えるだけで、危険が小さい。
- 段 7〜9 (TUI) は写しを減らす段。#344 で危ない部分は共通になっているので、効き目は中くらい。
- 段 10 (送る画面を骨組みに乗せる) は**しない案**。わけは design-tui.md 4 章。

## 6. 決めてほしいこと

1. **1.4 の不具合 (ブラウザで `edit_pr` を承認できない)**
   - A (おすすめ): 仕様どおり承認できるように、段 1 より前に別の Issue で直す。
   - B: 今のまま承認できない形にそろえ、仕様・文書・画面の案内を直す。
2. **TUI の骨組みをどこまでやるか**
   - A (おすすめ): 段 9 まで。送る画面 (`sendAllView`) は今の流れのまま残す。
   - B: 段 10 までやり、送信箱に入る種類とリンクの画面をすべて骨組みに乗せる。
   - C: 段 7 まで (switch の掃除)。流れはまとめない。
