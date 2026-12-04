# ADR 0109: 返信・解決・再依頼・merge も送り出しの操作で送り、承認の種類を足す

- 状態: 提案 (第 2 段階の設計のレビュー中)
- 日付: 2026-12-04
- 関係: [ADR 0100](0100-local-first-approval-gate.md)・[0102](0102-one-fix-one-commit.md)・[0103](0103-github-api.md)、第 2 段階の design (`openspec/changes/archive/2026-12-04-review-response/design.md`) の 3.3・6 章

## 背景

- 第 1 段階の送り出し (outbox) は、push と PR の作成の 2 つの操作を、承認 (指紋と署名) で積み、送れたか分からないときは印で照合する。
- 流れ 2 では、返信・PR へのコメント・スレッドの解決・レビューの再依頼・merge を GitHub に書く。返信は修正コミットを指すので、push のあとに送る必要がある。
- `outbox.kind` には CHECK があり、SQLite では `ALTER` で変えられない。
- 第 1 段階の承認の行の署名は、決まった並び (`yugao-approval-v1`) で作ってある。

## 決めたこと

1. **同じ送り出しに操作の種類を足す**。別の経路を作らない。承認の種類 (`approval_kind`) を 3 つにする: `publish_pr` (第 1 段階)・`respond_pr` (push → 返信 → PR へのコメント → 解決 → 再依頼)・`merge_pr`。順番・前が済むまで後ろを送らない・回数・`held` と `failed` と承認し直し・送り出しのロック・`revoked-approvals` は第 1 段階のまま。
2. **mutation** (ADR 0103 の 5 の表の第 2 段階の行に、PR へのコメントを足す):

   | 操作 | mutation | 再送 | 照合 |
   |---|---|---|---|
   | スレッドへの返信 | `addPullRequestReviewThreadReply` | 不可 | **送る前に必ず** (verify がなくても)、スレッドの最近の 100 のコメントから、viewer の、同じ送り先のまだ済んでいない操作 (`discarded` を含む) の印を持つもの |
   | PR へのコメント (会話の返事) | `addComment` (`subjectId` は PR) | 不可 | 同じ決まりで、PR の最近の 100 のコメントから |
   | スレッドの解決 | `resolveReviewThread` | 可 | — |
   | レビューの再依頼 | `requestReviews` (`union: true`、User だけ) | 可 | — |
   | merge | `mergePullRequest` (`expectedHeadOid`・`mergeMethod`) | 読み直してから可 | 指紋より先に PR を読み直し、承認した head で merge 済みなら済み |

   返信は、PR の作成と違って GitHub が同じものを 2 つ作るのを止めないので、照合を verify のときだけにせず毎回行う。応答が切れたあとに承認し直した・捨てた操作の印も探すので、承認し直しで二重に返信しない。DB で済んだ操作を戻されても、印が見つかって二度は送らない。
3. **返信の本文に、yugao が修正コミットのリンクを足す**。スレッドに結んだ修正コミット (ADR 0102 の trailer か明示) のうち、承認する head の履歴にあるものを、PR の結び付き (署名を確かめたもの、ADR 0108 の 7) と oid から作った URL で、`Fixed in [短い oid](URL)` の形で足す。GitHub から来た文字列で URL を作らない。リンクも指紋に入る。
3a. **指紋は操作ごと、送り先は GitHub で確かめる**。`respond_pr`・`merge_pr` の各行の指紋は「承認の全体で変わってはいけないもの」と「その操作だけのもの」で作る。前の操作が済んだこと (push で GitHub の head が進んだ、前の下書きが送れた) で後ろを `held` にしない。指紋と画面の GitHub の値 (PR・スレッドの node id・レビューする人) は、画面を開くときに GitHub から読んだもので作り、返信と解決を送る前ごとに、送り先のスレッドが承認した PR のものかを GitHub で確かめる (sbx の sandbox が DB の node id を書き換えて、別のリポジトリに書かせるのを防ぐ)。送っている途中の下書きは直せない。
4. **push を返信より先に送る**。手元の head が GitHub の head より先なら、`respond_pr` の初めに push を必ず入れる (fast-forward だけ。ADR 0102 の 3)。GitHub のブランチに手元にないコミットがあるときは承認させない (ユーザーが取り込む)。
5. **merge は承認した head と base でだけ**。指紋に head の oid と base のブランチとリポジトリを入れ、`expectedHeadOid` で GitHub にも確かめさせ、送る前に base も読み直して比べる。確認の画面は、GitHub の merge の判定 (`mergeStateStatus`) が `CLEAN`・`HAS_HOOKS`・`UNSTABLE` (警告つき) で、変更の依頼が残っていないときだけ開く。merge のあとのブランチの削除はしない。
6. **outbox の表を 1 回だけ作り直す**。`approval_kind`・`target` の列と、`(approval_kind, kind)` の組の CHECK (merge を含む) を、1 つの移行 (新しい表を作り、写し、古い表を消し、名前を変える) で足す。移行の前に `backups/` に写しを取る。行の数と値が同じことは、第 1 段階の store を移行するテストで確かめる。
7. **署名の並びは `(approval_kind, kind)` の組で決める**。`publish_pr` の行は、第 2 段階で積むものも含めて第 1 段階の並び (v1) のまま。`respond_pr`・`merge_pr` の行は `yugao-approval-v2` (承認の種類と送り先を含める) で署名する。移行で署名を作り直さない (鍵で作り直すと、DB に書き足された行にも署名を付けてしまうため)。

## 理由

- 経路を 1 つのままにすると、「承認なしに GitHub に書かない」の確かめ (指紋・署名・archtest) を広げるだけで済み、新しい抜け道ができない。
- 承認の種類を列で持つと、送る前に作り直す指紋の中身を種類ごとに決められ、v2 の署名に含めることで、ある種類の承認の行を別の種類として送らせることができない。
- 作り直しを 1 回にすると、移行の危うさ (表の写し) が 1 回で済む。merge は第 2 段階の範囲なので、先回りではない。

## 結果

- 1 回の承認で送る操作は 20 まで (ADR 0103 の 6)。返信が多いときは分けて承認する。
- 返信の本文の末尾に印 (`<!-- yugao:op=… -->`) と修正コミットのリンクが残る。
- GitHub の保護のルールは、yugao の条件のあとでも GitHub が確かめる (断られたら `failed`)。
- `mergeStateStatus` の値 (preview の扱いか) と、返信できないスレッドへの返信の断り方は、段 3・4 の最後に本物で確かめる ([要件](../../requirements.md) の「未確認」)。
- 返信を送るたびに、GitHub への読み取りが 1 回増える (照合と送り先の確かめを同じ問い合わせで行う)。
- 移行 5 のあとの store は、第 1 段階のバイナリでは開けない (新しい版のストアは断る)。
