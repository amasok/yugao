# 設計 (人の操作と承認): 承認の組と理由

design.md 1 章で決めたことのうち、件の状態・まとめての承認・外す・戻す・捨てる・単独の承認を止めること・送った数を書く。中身の指紋は design-store.md 2 章。

## 1. 件の状態

| 状態 | 意味 | 判じ方 |
|---|---|---|
| `waiting` | まとめての承認を待つ | 外しておらず承認しておらず、store の段で画面が開き、中身の指紋が件の `digest` と同じ |
| `excluded` | 人が外した | `excluded_at` がある |
| `changed` | 組を作ったあとに中身が変わった | 指紋が違う (一覧は store の head が件の `head_oid` と違うとき) |
| `blocked` | 画面が開かない (エージェントの番・送る途中など) | store の段 (`gatesOf`) の誤り |
| `sending`・`sent`・`held`・`failed` | 承認したあと | `approval_id` の操作の状態: 全部 done なら `sent`、`held` があれば `held`、`failed` があれば `failed`、ほかは `sending`。`link_pr` は承認した時点で `sent` |
| `gone` | もう無い | 変更を閉じた・画面が無くなった・承認を捨てた (操作が `discarded`) |

- 組の画面・`approval show` は中身の指紋で、一覧 (`approval list`・ダッシュボードの件の行) は store の head で判じる (design.md 6 章)。
- **まとめての承認に入る件**: `waiting` の件。ただし、同じ `label` に `changed`・`blocked`・`gone` の件があれば、その label の `waiting` の件も入れない (画面に「一緒の件が変わったので入れません」)。
- **組を一覧に出す**: 捨てておらず、`waiting`・`changed`・`blocked` か、`sending`・`held`・`failed` の件があるあいだ。全部が `sent`・`excluded`・`gone` になったら出さない。
- 見出しの「送った k/m」: m は承認した件 (`sending` 以降、`gone` を除く) の数、k は `sent` の数。`held`・`failed` があれば「失敗 n」も出す。

## 2. まとめての承認

### 2.1 TUI (`Publish.ApproveGroup`)

1. 組の画面で 1 回目の `y`: 承認に入る件ごとに、今の確認の画面と同じく `Prepare*` で画面を作る (書き手は `user:tui`。人が組の画面を開いて承認しようとしたときだけ GitHub を読む)。件を `enter` で開いて選びを変えていれば、その選びを使う。足もとに件ごとの要点 (PR の題・返事の数と先頭・書き換えの前と後・レビューの種類) を並べ、「もう一度 y で承認」と出す。
2. 2 回目の `y`: `Publish.ApproveGroup(ctx, by, groupID, rev, previews []any)` を呼ぶ (画面の種類ごとの preview。`planOf` と同じ受け方)。`rev` は画面を作ったときの組の版。
3. 断られたら、何件目がなぜかを出し、組の画面を作り直す。

### 2.2 1 つの Tx (`approvalCore.queueGroup`)

`approvalCore.queueGroup(ctx, by, groupID, rev, plans []groupPlan) ([]outbox.Op, error)` は、1 つの `store.Update` の中で次を行う。

1. 組と件を読み直し、組の `rev` が渡された値と同じか (外す・戻す・捨てる・ほかの承認が入っていないか) を確かめる。違えば `ErrGroupChanged`。
2. 渡された件の集まりが、今の「承認に入る件」(1 章) とちょうど同じかを確かめる。
3. 件ごとに: 中身の指紋 (`GroupDigest`) が件の `digest` と同じか (違えば `ErrGroupChanged` で件の番号を言う)。画面の値で build し (今の `queue` と同じく、画面の値が store と git の今と違えば `ErrChanged`)、前の未完の操作を捨て・下書きを決め・署名して入れる。`link_pr` は `link_approve.go` の承認の store の部分を同じ Tx で行う。
4. 件に `approved_at`・`approval_id` を書き、組の `rev` を 1 増やす。
5. どこかで断られたら Tx ごと戻り、何も承認しない。

Tx のあとで、`link_pr` の件は今のとおり `SyncLinked` で取り込み、ほかは今のとおり送る (変更ごと)。

選び (TUI の画面の値・web の picks) は送る中身を変えるが、中身の指紋はエージェントの置いたものだけから作るので、人が選びを変えても組から外れない。

### 2.3 web (`ApproveVerifiedGroup`)

- begin に `group` と `rev` を足す。組とほかの画面を混ぜた begin は断る。選んだ画面の集まりが、その時点の「承認に入る件」とちょうど同じでなければ断る (減っても増えても)。
- challenge は今の v2 のまま (組は 1 リポジトリなので部分は 1 つ)。確かめのダイアログに件ごとの要点を並べる (TUI の 1 回目の `y` と同じ)。
- finish で `Publish.ApproveVerifiedGroup(ctx, by, groupID, rev, previews, proof)` を呼び、各件を `proof.take` で確かめてから 2.2 の Tx で承認する。begin のあとに組の `rev` が変わっていれば (TUI が外した・戻したなど) 何も承認しない。

## 3. 外す・戻す・捨てる

- **外す** (`Groups.Exclude(ctx, by, groupID, rev, n)`、`actor.OpExcludeGroupItem`: `user:tui`・`user:web` だけ): 件 n と同じ `label` の件をすべて外す (`excluded_at`・`excluded_by`)。承認した件は外せない (`ErrGroupApproved`)。組の `rev` を 1 増やす。
- **戻す** (`Groups.Restore`、同じ op): 件 n と同じ `label` の件を戻す。戻した件の指紋が今と違えば `changed` のまま。`rev` を 1 増やす。同じ変更・種類・指紋の件がほかの生きている組で待っていれば `ErrInGroup`、戻すと生きている組が 50 を超えるなら `ErrGroupFull` で、何も書かない。
- 外してある件を外す・戻してある件を戻すのは何もせず、`rev` も上げない。組を作る途中で承認が入った件は `ErrGroupApproved`。
- **捨てる** (`Groups.Discard(ctx, by, groupID, rev)`、`actor.OpDiscardGroup`: 人だけ): 1 つの Tx で、組の `rev` が画面のときと同じかを確かめ、`waiting` の件 (Tx の中で中身の指紋が同じもの) のエージェントの案だけを捨てる: `edit_pr` は書き換えの案、`link_pr` は取り込みの案、`review_pr` はレビューの種類と送り方の案 (`Review.DiscardEdit`・`Sync.DiscardLinkProposal`・`Review.DiscardReviewProposal` の中身を Tx の中で呼べる形に分けて使う)。下書きは捨てない。ほかの件 (`changed`・`excluded`・`publish_pr`・`respond_pr`・`merge_pr`) は単独の承認待ちに戻るだけ。組に `discarded_at` を書く。
- `rev` が違えば `ErrGroupChanged` で何もしない (確かめを出してから押すまでに人が外した・戻した、など)。エージェントが案を替えても `rev` は変わらないが、Tx の中で中身の指紋を比べるので、替えた件の案は捨てない。
- 外す・戻す・捨てるのあと、web は進んでいる challenge を捨て、画面を作り直す。

## 4. 単独の承認を止めることと、承認し直し

- **止める**: 単独の承認 (`approvalCore.queue`・`ApproveVerified`・`Sync.ApproveLink`・web の link の承認) は、Tx の中で `Tx.WaitingGroupItem(change, kind)` を引き、生きている組で外しておらず承認しておらず、中身の指紋が同じ件があれば `ErrInGroup` (組の id) で断る。TUI・web の画面は帯で知らせ、承認の口を組の画面へ替える (design-ui.md 1.4・2.2)。
- **承認し直し**: 承認した件 (`approved_at` がある、外していない) と同じ `(change, kind)` を単独で承認し直したら (送れなかった件など)、同じ Tx で件の `approval_id` を新しい承認の id に書き換える。状態はいちばん新しい承認から読むので、送れれば「失敗」が消える。
- 外した件・`changed` の件は止めない (今のまま単独で承認できる)。
