# ADR 0109: 返信・解決・再依頼・merge も送り出しの操作で送り、承認の種類を足す

- 状態: 提案 (第 2 段階の設計のレビュー中)
- 日付: 2026-12-04
- 関係: [ADR 0100](0100-local-first-approval-gate.md)・[0102](0102-one-fix-one-commit.md)・[0103](0103-github-api.md)、第 2 段階の design (`openspec/changes/review-response/design.md`) の 3.3・6 章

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
   | スレッドへの返信 | `addPullRequestReviewThreadReply` | 不可 | スレッドの最近の 100 のコメントから、viewer の、同じ下書きの操作の印を持つもの |
   | PR へのコメント (会話の返事) | `addComment` (`subjectId` は PR) | 不可 | PR の最近の 100 のコメントから、同じ決まりで |
   | スレッドの解決 | `resolveReviewThread` | 可 | — |
   | レビューの再依頼 | `requestReviews` (`union: true`、User だけ) | 可 | — |
   | merge | `mergePullRequest` (`expectedHeadOid`・`mergeMethod`) | 読み直してから可 | PR を読み直し、承認した head で merge 済みなら済み |

3. **返信の本文に、yugao が修正コミットのリンクを足す**。スレッドに結んだ修正コミット (ADR 0102 の trailer か明示) のうち、承認する head の履歴にあるものを、`repo_meta` と PR の番号と oid から作った URL で足す。GitHub から来た文字列で URL を作らない。リンクも指紋に入る。
4. **push を返信より先に送る**。手元の head が GitHub の head より先なら、`respond_pr` の初めに push を必ず入れる (fast-forward だけ。ADR 0102 の 3)。GitHub のブランチに手元にないコミットがあるときは承認させない (ユーザーが取り込む)。
5. **merge は承認した head でだけ**。指紋に head の oid を入れ、`expectedHeadOid` で GitHub にも確かめさせる。確認の画面は、GitHub が merge できると言い、変更の依頼が残っておらず、CI が成功か CI がないときだけ開く。merge のあとのブランチの削除はしない。
6. **outbox の表を 1 回だけ作り直す**。`approval_kind` の列と、`kind` の CHECK の 5 つの種類 (merge を含む) を、1 つの移行 (新しい表を作り、写し、古い表を消し、名前を変える) で足す。移行の前に `backups/` に写しを取り、行の数が同じことを確かめてから commit する。
7. **署名は種類ごとに並びを変える**。新しい種類の行は `yugao-approval-v2` (承認の種類を含める) で署名する。第 1 段階の行は v1 の並びのまま確かめ、移行で署名を作り直さない (鍵で作り直すと、DB に書き足された行にも署名を付けてしまうため)。

## 理由

- 経路を 1 つのままにすると、「承認なしに GitHub に書かない」の確かめ (指紋・署名・archtest) を広げるだけで済み、新しい抜け道ができない。
- 承認の種類を列で持つと、送る前に作り直す指紋の中身を種類ごとに決められ、v2 の署名に含めることで、ある種類の承認の行を別の種類として送らせることができない。
- 作り直しを 1 回にすると、移行の危うさ (表の写し) が 1 回で済む。merge は第 2 段階の範囲なので、先回りではない。

## 結果

- 1 回の承認で送る操作は 20 まで (ADR 0103 の 6)。返信が多いときは分けて承認する。
- 返信の本文の末尾に印 (`<!-- yugao:op=… -->`) と修正コミットのリンクが残る。
- GitHub の保護のルールは、yugao の条件のあとでも GitHub が確かめる (断られたら `failed`)。
- `mergeStateStatus` の値と、返信できないスレッドへの返信の断り方は、段 3・4 の最後に本物で確かめる ([要件](../../requirements.md) の「未確認」)。
