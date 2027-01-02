# 段階の計画

yugao を 3 つの段階で作る。段階は [要件](../requirements.md) の 3 つの流れに対応する。各段階は、下の表の 1 行を 1 つの Issue にし、1 つの Issue を 1〜2 つの PR にする。どの PR も `go build ./... && go vet ./... && go test -race ./...` が通る単位にする。

詳しい仕様 (openspec の変更) を書くのは、その段階に入るときだけ。いま詳しく書いてあるのは第 1 段階 (`openspec/changes/archive/2026-12-04-local-self-review/`) と第 2 段階 (`openspec/changes/archive/2026-12-04-review-response/`) で、第 3 段階はここの概要と、[集約](aggregates.md) の最後の節だけ。

## 第 1 段階: 自分のエージェントの実装をローカルでレビューする (流れ 1)

openspec の変更: `local-self-review`。tasks.md の 1〜6 がこの表の 1-1〜1-6 にあたる。前提として、土台 (段 0: Go の骨組み・CLAUDE.md・openspec の設定・ADR 0001〜0005・archtest) が別の PR で入っていること。

| Issue | 範囲 | 終わったと言える条件 |
|---|---|---|
| 1-1 ローカルレビューの核 | `domain/review`・`domain/actor`・`domain/anchor` (位置の検証だけ)、store (リポジトリごとの置き場所と守り、ADR 0106) と移行 (repo_meta・changes・threads・comments・rounds)、CLAUDE.md の store の場所の記述を直す、`gitrepo` (差分の解析・ブランチと oid・merge-base)、app のユースケース (`StartReview`・`AddComment`・`Reply`・`HandOff`・`TakeBack`・`RequestReview`・`Resolve`・`Close`)、CLI (`review`・`thread` のコマンド、`--json`) | CLI だけで、始める → コメント → 渡す → 返信 → 頼む → 解決、が通る。書き手の表のテストが通る |
| 1-2 位置の当て直しと修正コミット | `anchor.Map` と outdated、`Refresh` (head・merge-base の読み直し、当て直し)、trailer の読み取りと `FixLink`、`mark_addressed`、「前回から」と「修正コミットごと」の差分 | 修正コミットを積むと、スレッドの位置がずれて付き直り、変わった行のスレッドが outdated になる。trailer でスレッドに修正コミットが結ばれる |
| 1-3 MCP サーバー | `yugao mcp` (stdio)、10 の道具、`wait_for_review`、instructions、出力の上限と termsafe | 偽のクライアントのテストで、道具の一覧・入出力の型・書き手 (`agent:mcp:<名前>`)・承認の道具がないこと、を確かめる |
| 1-4 TUI | 変更の一覧・概要・差分 (unified)・行の選択とコメント・スレッドの表示・渡す・解決・番の表示・取り戻す | teatest で主な画面の流れが通る。他プロセス (MCP) の書き込みが 1 秒ほどで画面に出る |
| 1-5 PR を出す (承認の関門と送り出し) | `internal/github` (asagao から持ってくる client と `createPullRequest`・viewer)、`domain/outbox` (指紋・状態・印)、store の outbox の移行、`ghsync` の送る部品 (push → 作成 → 照合)、TUI の確認の画面 | 偽の GitHub と手元の bare リポジトリで、承認 → push → PR の作成、承認のあとの書き換えで `held`、応答が切れたときの照合で二重に作らない、が通る |
| 1-6 Markdown の整形とプレビュー | `internal/mdrender` (glamour、描く前後の洗い、リンク・画像・HTML の扱い、上限)、コメント・説明・本文の整形と `m` の切り替え、入力欄の `ctrl+p`、Markdown のファイルのプレビュー (ブロックと元の行の範囲、ブロックへのコメント、ADR 0107) | 攻撃のテスト (OSC 8・52、文字と URL の違うリンク、画像、HTML、深い入れ子、大きいファイル) が通り、プレビューで付けたスレッドが差分の画面の同じ行に出る |

## 第 2 段階: 受けたレビューに対応して merge する (流れ 2)

openspec の変更: `review-response` (`openspec/changes/archive/2026-12-04-review-response/`)。tasks.md の 1〜4 がこの表の 2-1〜2-4 にあたる。下の表は概要で、詳しい範囲は変更の design.md にある。

| Issue | 範囲 (概要) |
|---|---|
| 2-1 PR のレビューの取り込み | PR の状態・レビュー (APPROVED / CHANGES_REQUESTED)・スレッド (`isResolved`・`isOutdated`・位置)・コメント・CI の結果の要約を GraphQL で取り、ローカルのスレッドに写す (`Origin = github`、`github:<login>`、`External`)。取り込みの頻度と手での取り込み。他者の文は信用できない入力として表示とエージェントへの出力で示す |
| 2-2 返信の下書きと修正の見比べ | エージェントが GitHub のスレッドに返信の下書きを書き、修正コミットを結ぶ (trailer は第 1 段階と同じ)。TUI で指摘ごとに「指摘 → 下書きの返信 → 修正の差分」を並べて見る。ユーザーは承認 / エージェントに質問 (ローカルの返信で番を渡す) / 自分で書き直す |
| 2-3 送る | 承認した返信をまとめて送る: fast-forward の push → 返信 (印つき、修正コミットへのリンク) → (選べば) スレッドの解決 → (選べば) レビューの再依頼。送れたか分からない返信の照合 |
| 2-4 merge | approve されて CI が通った PR を、TUI で merge する。merge の方法を選び、`expectedHeadOid` で見た head のときだけ merge する。merge したら変更を閉じる |

## 段階のあいだ: 横断の画面 (#15)

リポジトリでないフォルダ (org のフォルダ) で開くと、登録したリポジトリの変更を 1 つの一覧に出す。一覧は読むだけで作り、書くのは自分の PR の取り込みと、利用者が確かめた版の古い store の移行だけ。ほかの人の開いている PR を、依頼のされ方で分けて出す (表示だけ。レビューは第 3 段階)。もとは「段階をまたいで後回しにしたもの」にあった (store がリポジトリごと。ADR 0106)。設計は `openspec/changes/archive/2026-12-05-cross-repo-view/`、判断は [ADR 0111](adr/0111-cross-repo-view.md)。

## 第 3 段階: 他者の PR をレビューする (流れ 3)

openspec の変更は `openspec/changes/archive/2026-12-06-review-others/` (段 1〜4)。段 4 (自分のスレッドを確かめて解決する) まで入った (#26・#29)。

| Issue | 範囲 (概要) |
|---|---|
| 3-1 他者の PR を取ってくる | 済み (段 1・2)。横断の画面の行の `enter` と一覧の `O` で始める、PR の head を `refs/yugao/pr/<番号>/` に取る (チェックアウトしない、一時のリポジトリでフックと中の設定を使わない)、`role = theirs` の変更 (移行 8)、結び付きの署名 v2、push の追従と閉じたときの片付け、MCP の `start_review` の `pr` |
| 3-2 エージェントの下書き | エージェントが行・全体の下書きを書く (`draft`、GitHub 向け)。ユーザーは下書きごとに質問・修正の依頼・送る / 送らないを決め、自分でも書き足す。種類 (Comment / Approve / Request changes) を選ぶ |
| 3-3 レビューを送る | `addPullRequestReview` 1 回で作成と提出。送る前に、今の head の差分の中に位置があるかを確かめ直す。pending review がぶつかったときの案内。照合 |

## 段階をまたいで後回しにしたもの

- 分割表示 (side-by-side) の差分 (TUI の差分のタブには入った。`openspec/changes/archive/2027-01-02-side-diff/`。ブラウザの画面にはまだ無い)
- force push (ADR 0102 の 4 で形だけを決めた)
- PR を出す前の autosquash の整理 (ADR 0102 の 5)
- 人が CLI でユーザーとして書くこと (ADR 0101 の 2)
- Web UI (別リポジトリ)
