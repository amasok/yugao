# 設計: TUI の確認の画面の骨組み (`approval-flow`)

## 1. 今の流れの、同じ所と違う所

どの画面も「準備を頼む → 届く → 開くか差し替える → `y` → 承認 → 結果で閉じるか読み直す → 送る」。違いは次のとおりで、**どれも変えない**。

| 画面 | 開けないとき | 読み直し (失敗したとき) | `y` の前に見るもの (順) | 承認の結果 | `m.track` |
|---|---|---|---|---|---|
| `pubView` | 文だけ | あり (選びを引き継ぐ)。失敗は `unread` を立てて `dropFailed` | 読み直し中 → 未解決を聞く | 変わっていれば読み直す | なし |
| `editView` | わけの画面、または文 | あり。失敗は閉じて、変更を読み直す | 読み直し中 → 変わらない → 未解決を聞く | 変わっていても閉じて文を出す | なし |
| `mergeView` | 文だけ | なし (もう一度開く) | なし | 閉じる。後片付けの用意 | なし |
| `linkView` | わけの画面 (`d` は効く)、または文 | なし | 開けた画面か | 閉じて取り込む。取り込みの失敗は別の文 | あり |
| `sendAllView` | 文だけ | あり (`sendKept` も) | 読み直し中 → 上限・空 → 提案どおりの APPROVE が見えているか → 取り下げの提案を聞く | 変わっていれば読み直す | なし |
| `groupView` | 件の失敗を出す | 組を読み直す | 1 回目の `y` で並べ、1 秒後の `y` で承認 | 選びを捨てて読み直す | あり |
| `ffView` | 手引きを出す | 動くものが変わったとき | 手引きか → 読み直し中 | 失敗なら開いたまま | なし |

- 差し替えるときに「同じ画面だった」と見る式 (`swap` の `same`) も画面ごとに違う。`editView` は、断り書きもわけの画面も無く、値がすべて同じとき。`pubView` は、断り書きが無く、値と選び (下書きか・タスクのリンク) が同じとき。同じでなければ `y` を 1 秒待たせるので、**守りの一部**であり、式は変えない。
- 承認の結果は、画面がもう無くても (閉じた・別の変更へ移った) 扱う。`pubView`・`editView`・`mergeView` は、画面が無くても文を出し、成功なら `m.send()` で送る。

## 2. 目指す形

### 2.1 画面の interface (`confirm.go`、段 7)

今の `confirmScreen` (`screenOf`・`screenPreview`) と `busyView` (`approving`) を次にまとめる。

```go
type confirmScreen interface {
	view
	screenOf() (change, kind string)
	chosen() (choice, bool) // 組に返す選び (今の screenPreview)
	base() *confirmBase     // busy・reads・stale・unread・off
}
```

- `choice` は「`readmodel.Screen`」か「作り直して選びを載せる (`pickAgain`)」のどちらか。今は両方を `any` で運んでいる。
- `laneTitle`・`approvalOpen`・`approvingOnTop`・`rereadCmd` は、型の switch をやめて interface で見る。
- `ffView` は承認の種類が無いので `confirmScreen` にしない。`busyView` は `ffView` のために残し、`confirmBase` も満たす。
- `sendingNow` は `linkView` を数えない (今は `m.track` の側で待つ)。数えると、リポジトリの画面から戻るときの文と動きが変わるので、そのまま「数えない」とわけを書く。

### 2.2 種類の表 (`confirm_kinds.go`、段 7)

種類ごとに、組の行の語・準備 (`prepareItem` の分岐)・1 行のまとめ (`groupGist`) を持つ。TUI の port の `PrepareX` をそのまま呼ぶ。app の表は公開しない (公開すると、入り口が権限や計画まで触れる)。種類がそろっていることは、`readmodel.Screen*` の一覧と照らすテストで見る。

### 2.3 流れ (`confirm_flow.go`、段 8〜10)

メッセージは 2 つ。

```go
confirmReadMsg // prepAsk + late.Reply[changeTicket, confirmRead] + 種類 + 引き継ぐ選び (今の prepMsg.keep)
confirmRead    // readmodel.Screen + err + 画面に添えるもの (今の mergeRead.cleanErr)
confirmDoneMsg // 変更の id + 種類 + 承認の結果
```

- **読む** `askConfirm(kind, ...)`: `prepAsk` を作り、`reads` を増やし、準備を呼ぶ。
- **届く** `gotConfirmRead`: 今の `gotPrep` の順のまま。`prepSlot` で受けるかを決める → 失敗 → 画面を作る → 差し替えなら `swap` (`same` は種類ごとの式)、開くなら `openLate` → `reopen` → `opened`。
- **`y`** `confirmYes`: (1) `busy` なら何もしない (2) `confirmHeld("y")` (3) 読み直し中 (4) 画面ごとの断り (5) 画面ごとの問い (6) `busy` を立てて承認。
- **結果** `gotConfirmDone`: `confirmOn` で**その変更の画面だけ**を見つけて `busy` を下ろし、「終わり方」へ渡す。終わり方は画面のメソッドではなく**種類ごとの関数**で、渡る画面は nil のことがある。画面が無くても、成功なら今と同じに送る。

種類ごとに持つのは、画面を作る関数 (わけの画面・選びの引き継ぎ・`cleanErr`)・`same`・読み直しに失敗したときの扱い・(4)・(5)・終わり方・`track` するか。1 章の表の違いはここに置き、骨組みの中では種類で分けない。送る画面 (返信・レビュー) だけは「`y`」と「結果」だけを通り、「読む」「届く」は自分の道のまま (4.1)。

守ること:

- 各画面の `key` の頭にある `busy` と `confirmHeld` は残す。止めるキーが画面ごとに違い、`y` 以外も止めるため。`confirmYes` の (1)(2) は二重の守りで、画面を足したときの書き忘れを防ぐ。
- 問いのあとの `yes` は今と同じ。`pubView`・`editView` は同じ画面が上にあるときだけ承認へ進む。
- 画面の値を写すのは `busy` を立てる前。承認に渡すのは、見せていた値と選びだけ。
- `late_msgs_test.go` の表は、2 つのメッセージの行に置き換える。

### 2.4 選ばなかった案

- **すべてを閉じた関数で運ぶ** (`groupMsg{fn}` の形): 型は減るが、`late.Reply` で「古い結果は読めない」とした守り (#344) から外れる。
- **1 つの画面の型に 6 種類を入れる**: 描画とキーは画面ごとに本当に違う。`sendAllView` が 2 種類を持つだけでも、分岐が多い。
- **`ffView` も乗せる**: 送信箱も種類も無く、失敗しても開いたまま。共通なのは `y` の守りだけなので、テストだけを共にする。
- **`groupView` も乗せる**: `y` が 2 回の別の流れ。1 回目の一覧が「見せる」に当たる。

## 3. TUI の守りと、固めるテスト

「足す」は段 1 で、7 つの画面 (`lateKinds`) と組を回す表のテストにする。

| 守り | 今あるテスト | 段 1 で足す |
|---|---|---|
| 遅れて開いた・読み直して変わった画面は、1 秒 `y` を受けない | `TestLateScreenAfterAnotherKey`・`TestLateScreenReadAgain`・`TestRemoteGuardsMoreQuestionsAndKeys` | なし |
| 読み直している間と、読み直しに失敗した後 (`reads`・`stale`・`unread`) は `y` を受けず、組にも古い値を渡さない | `TestBodyConfirmPublishReadAgain`・`TestBodyConfirmWaitsForTheWrite`・`TestLateScreenReadAgainFailsWhileNaming` | なし |
| 提案どおりの APPROVE は、見えてから 1 秒。狭くて見えないなら断る | `TestApproveProposalYWaits`・`TestAttackApproveProposalTinyScreen` | なし |
| 組の 2 回目の `y` は 1 秒あと。ほかのキーでやり直し | `TestGroupAttackSecondYBoundary`・`TestGroupAttackYThenOtherKeyStartsOver` | なし |
| 貼り付けは承認も選びの変更もしない | 確認の画面では無い (`overlay_test` は検索と入力) | 全画面で `y` を含む貼り付け → 承認 0、画面は同じ |
| `busy` の間は、`y`・`esc`・`H`・`L` で動かない | `TestAttackEditDoubleY`・`TestAttackMergeScreenKeys` | 全画面で、`y` 2 回 → 承認 1、画面は残る |
| 開き直しの順 (場所・閉じた後・余分な結果・送る画面の `sendKept`) | `TestLatePrepAnew`・`TestLatePrepAgain`・`TestLatePrepAgainOfAnother`・`TestLatePrepKept` | なし |
| 別の変更の結果は画面に触れない | `TestApprovalResultOfAnotherChange` | なし |
| 取り下げの提案・未解決のスレッドを聞き直す | `TestSuggestedSendAsks`・`TestSuggestedGroup`・`TestBodyConfirmPublishAsks`・`TestBodyConfirmEdit` | なし |
| 組で待つ件は、1 件だけでは承認できない | `TestConfirmGroupBandWaiting`・`TestApproveAloneInGroup` | なし |
| 結果ごとの終わり方 (1 章の表) | 画面ごとにばらばら | 成功・変わった・ほかの失敗 × 画面 → 開いているか・文・送ったか。画面を閉じた後に届いた成功 → 送る |
| 後片付けを読めなかったわけが、マージの画面に出る | `merge_cleanup_test` (画面を直接作る) | 準備の結果が届く所から通して見る |

## 4. 送る画面を骨組みに乗せる (段 10)

`sendAllView` は、ほかに無い状態を多く持つ: 差分へ移る間の `sendKept`、`y` だけを待たせる `yOnly`、提案から離れる `leaving`、種類が戻った `kindBack`、失敗しても言う `told`、狭さの `cramped`。いちばん多く使う承認の道なので、次の形で行う。

- 段 1〜9 が main に入ってから、ほかの変更と混ぜずに 1 つの PR で行う。
- 上の状態は画面と種類ごとの関数に置いたままにし、骨組みに送る画面のためだけの分岐や口を足さない。種類ごとの関数だけで書けないものがあれば、骨組みを曲げずに止めて、ユーザーに聞く。
- 始める前に、上の状態 1 つずつに「外すと落ちるテスト」があることを確かめ、無ければ今のコードのまま通るテストを先に足す。

### 4.1 決めたこと: 承認と結果だけを乗せる (2026-12-25 ユーザー)

送る画面は、**`y` (`confirmYes`) と結果 (`gotConfirmDone`) だけ**を骨組みに乗せ、**読む側 (`prepareReview`・`prepareRespond`・`gotSendPrep`) は乗せない**。骨組みの 4 つの関数は変えない。

読む側を乗せないわけ:

- 骨組みは、読み直す先を画面の重なり (`confirmOfType`) からだけ探す。送る画面は、差分へ移っている間は重なりから外して脇に置き (`sendKept`)、その間に届いた読み直しもそこへ入れる。
- 骨組みは、概要 (`m.ov`) が読めている変更だけを読む。送る画面は、ほかの変更から戻った直後で概要がまだ無くても、出ている画面の変更を読み直す (`sendTarget`)。
- どちらも、骨組みに送る画面のためだけの分岐を足さないと書けない。

乗せた側の形:

- 返信とレビューの `flow` (`sendall.go` の `sendFlow`) は、`view`・`refuse`・`ask`・`approve`・`ended` だけを持つ。読む側の欄 (`reading`・`reloads`・`more`・`open`・`same`・`failed`) は空で、`askConfirm` では読まない。`confirmFlow` に欄は足していない。
- `refuse` は、画面だけが持つ読み直し中 (`loading`。`w` のあとは `reads` を増やさずに立つ)、上限・空、提案どおりの APPROVE が見えているかを見る。取り下げの提案の問いに「はい」と答えたあとは、`ask` の中で `refuse` をもう一度呼ぶ (問いの間に読み直しが始まることがある)。
- 提案から `v` で離れたあと (`yOnly`) の `y` は待たない。待ちは `y` だけのものだったので、画面の `key` がその待ちを消してから `confirmYes` を呼ぶ。
- 結果のメッセージは `confirmDoneMsg` の 1 つになり、`respApprovedMsg`・`reviewApprovedMsg` は無くした。
