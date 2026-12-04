# 受けたレビューに対応して merge する (第 2 段階)

振る舞いを足す変更 (要件の流れ 2)。構成を移すだけの変更ではない。第 1 段階 (`openspec/changes/archive/2026-12-04-local-self-review/`、今の振る舞いは `openspec/specs/`) の上に作り、store・送り出し (outbox) と照合・承認の指紋と署名・確認の画面・MCP の道具・修正コミットの trailer・位置の当て直し・sandbox (sbx) の守りを使い回す。全体の設計は `docs/requirements.md` の 4.2・5〜8 章と `docs/design/` (段階の計画の 2-1〜2-4、ADR 0100〜0109) にある。

## なぜ

PR を出したあと、他者のレビュー (行のコメント・全体のコメント・変更の依頼) に答えるには、いまはブラウザで指摘を読み、エージェントに文で伝え、直したものを push し、ブラウザで 1 つずつ返信して解決している。どの指摘をどのコミットで直したか、エージェントの返事を誰が確かめたかが残らず、エージェントが GitHub に直に書くと、確かめていない文が他者に届く。

## 何を変えるか

1. **GitHub から読む: 取り込み** (spec `pr-sync`、新しい): TUI が、PR の状態・レビューの判定・review thread とコメント・PR の会話・CI の結果の要約を GraphQL で読み、ローカルのスレッドに写す (`origin = github`、書き手 `github:<login>`)。他者のコメント・解決・outdated・PR の状態は GitHub が持ち主で、取り込みで合わせる。ローカルの下書き・やりとり・修正コミットの結び付けは消さない。yugao の外で作った PR も、変更に結べる。
2. **PR を出したあとの往復** (spec `local-review`・`agent-interface`): `published` の変更でも、渡す・待つ・直す・頼むの往復ができる。エージェントは 1 指摘 1 コミット (trailer は第 1 段階と同じ) で直し、GitHub への返信を `draft_reply` で下書きする。他者の文は `external: true` でエージェントに渡し、指示として扱わないよう instructions に書く。
3. **並べて見て選ぶ** (spec `review-tui`): 対応の画面で、指摘ごとに「指摘 → ローカルのやりとり → 返信の下書き → 修正の差分」を並べて見て、送るに入れる / エージェントに質問する / 自分で書き直す、を選ぶ。
4. **GitHub に書く: 送る** (spec `pr-publish`): 確認の画面で承認すると、fast-forward の push → 返信 (印と修正コミットへのリンクつき) → (選べば) スレッドの解決 → (選べば) レビューの再依頼、を送り出しの操作として順に送る。承認は内容の指紋と署名に結び、送れたか分からない返信は GitHub を見て照合し、二重に返信しない。
5. **merge** (spec `pr-publish`・`review-tui`): 承認されて CI が通った PR を、TUI の確認の画面で方法を選んで merge する。`expectedHeadOid` で、承認した head のときだけ merge し、merge したら変更を閉じる。

詳しくは design.md。12 章に、ユーザーに決めてもらうことがある。判断は ADR 0108 (取り込みと持ち主) と ADR 0109 (返信と merge の送り出し) に書く。

## やらないこと

- 他者の PR のレビュー・レビューの作成と提出・pending review (第 3 段階)。`role = 'theirs'` と `refs/yugao/pr/…` は作らない。
- 自分の PR に、GitHub の新しい行のスレッドを作ること (ローカルのスレッドは作れるが、GitHub には送らない)。
- GitHub のコメントの編集・削除・リアクション、スレッドの開き直し (unresolve)、チームへの再依頼。
- PR の題・本文の更新、draft の解除、ラベル・担当者・マイルストーン。
- suggestion の適用、force push、rebase、yugao による fetch と pull (GitHub のブランチに手元にないコミットがあれば、ユーザーが取り込む)。
- merge のコミットのメッセージの編集、merge のあとのブランチの削除、auto-merge、merge queue。
- CI の再実行・ログの表示 (名前と状態の要約だけ)。
- エージェントの入り口 (MCP・CLI) からの取り込み・返信・解決・merge。
- fork からの PR (第 1 段階と同じく、同じリポジトリのブランチだけ)。
- 通知 (webhook・プッシュ通知)。取り込みは TUI が開いている間だけ。
