# ADR 0105: コードの位置は GitHub の review comment と同じ形にし、head が変わったら行を写して outdated を決める

- 状態: 採用
- 日付: 2026-12-04
- 関係: [集約と不変条件](../aggregates.md) の「スレッド」の 2・3

## 背景

- 行のスレッドは「どのファイルの、どの行か」を覚える。エージェントが修正コミットを積むと行番号がずれ、指していた行そのものが変わることもある。
- GitHub の review comment は `path`・`side` (LEFT / RIGHT)・`line`・`start_line`・`start_side`・`commit_id` で位置を表し、指していた hunk が変わると outdated になる。
- 第 3 段階では、ローカルの下書きの位置をそのまま GitHub に送る。

## 決めたこと

1. **位置の形は GitHub と同じ**: `path` (head の側のパス。消したファイルは base の側のパス)・`side`・`line`・`start_line` (1 行なら `line` と同じ)・`commit_oid` (作ったときの head)。`start_side` は `side` と同じに限る (GitHub は違う side をまたげるが、第 1 段階では作らない)。
2. **差分の中の行だけを指せる**: `commit_oid` の差分 (merge-base…commit_oid) の hunk の中の行 (足した行・消した行・前後の行) だけを指せる。GitHub と同じ決まりで、第 3 段階でそのまま送れる。範囲の行は同じ hunk の中に限る。
3. **元の位置は変えない**。head が変わったら (`Refresh`)、元の位置から今の位置を計算して書く:
   - `RIGHT` の行: `commit_oid` → 新しい head の、そのファイルの差分 (`git diff commit_oid head -- path`、改名は `-M` で追う) を使って行番号を写す。指していた範囲の行のどれかが変わった・消えたら outdated。範囲の外だけが変わったら、ずらした行番号を今の位置にする。
   - `LEFT` の行: base の側の行で、merge-base が変わらなければそのまま。merge-base が変わった (base を取り込んだ) ら、古い merge-base → 新しい merge-base の差分で同じように写す。
   - 写した行が今の差分の hunk の外に出たら (前後の行でなくなった)、outdated。
   - ファイルが消えた・バイナリになった ら outdated。
4. **outdated は戻らない**。一度 outdated になったスレッドは、head が戻っても outdated のまま (GitHub と同じ)。表示は元の位置 (`commit_oid` の差分) で行い、「outdated (元のコミット abc1234)」と出す。
5. **写す判断はドメインの関数**: `anchor.Map(a Anchor, hunks []Hunk) (Anchor, outdated bool)` は git を呼ばず、gitrepo が解析した hunk (古い行の範囲 → 新しい行の範囲) を受ける。表で境界 (範囲の端の行、hunk の始めと終わり、消した行だけの hunk、改名) をテストする。

## 理由

- GitHub と同じ形にすると、第 2 段階の取り込みと第 3 段階の送り出しで翻訳が要らず、ユーザーが GitHub で見たときと同じ場所を指す。
- 行の単位で写すと、GitHub より outdated になりにくい (同じ hunk の別の行が変わっただけなら、ずらして残る)。ローカルの往復では修正コミットが何度も積まれるので、hunk の単位だと指摘がすぐ outdated になってしまう。
- 「戻らない」にすると、head が行ったり来たりしたときに表示がちらつかない。

## 結果

- 第 2 段階で取り込む GitHub のスレッドの outdated は、GitHub の値 (`isOutdated`) を正とし、ローカルの計算で上書きしない。ローカルのスレッドだけを `anchor.Map` で計算する。
- 行の単位の写しは GitHub の判定と一致しないことがある (GitHub が outdated にした行を、ローカルではずらして残す)。第 3 段階で送るときは、今の head の差分の中にあることを確かめ直し、なければ送る前にユーザーに知らせる。
