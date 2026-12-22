# PR を出したあとのやりとりと、merge のあとの片付け (`pr-followup`)

振る舞いを変える変更。Issue #257 (PR を出したあとのやりとり) と #258 (merge のあとの片付け) に応える。

## なぜ

利用者は「このデザインカンプのとおりに動くようにしてほしい」と頼んだ。カンプは 11 画面で、PR を出したあとの流れ (コメントが来る → agent と相談して案を育てる → 返信と修正を送る → 2 回目のコメント → 承認 → merge と片付け) を描いている。

PR を出す前の流れは、承認済みの `review-layout` (#248・#249) で「スレッドで agent と会話して案を育て、`a` で受け入れる」形になる。PR を出したあとも同じ形にそろえたい。今の yugao では次が足りない。

- 新しいコメントが来ても、利用者が `s` か `@r` で渡すまで agent は動かない。
- 対応の画面 (GitHub のスレッドの `enter`) に、agent の対応案と版が出ない。相談 (`Q`) と案が別の場所にある。
- 何回目のやりとりか、前に送ってから何が変わったかが分からない。
- merge のあと、worktree・ローカルのブランチ・GitHub のブランチが残り、手で消している。agent は「この変更は終わった」と知る口がない。

## 何を変えるか

軸は「PR のあとも、スレッドが作業の単位」(design.md 1 章)。

1. **新しいコメントを見張りの agent に自動で頼む** (#257、design-respond.md 2 章): 設定で選んだときだけ、取り込みで入った関係者の新しいコメントのスレッドを、返信案の頼みごと (`reply`) にして積む。書き手は新しい `user:auto`。
2. **対応の画面を、スレッドの流れと案にする** (#257、design-respond.md 3〜5 章): 指摘・ローカルのやりとり・返信案・対応案を review-layout の部品 (`threadcard.go`) で出し、`a`・`e`・`D` で案を扱う。前の版との差 (`V`) と、GitHub のスレッドの「agent の返事待ち」を出す。
3. **ラウンドと前回の送信からの差分** (#257、design-respond.md 6・7 章): 送った回ごとの記録 (ラウンド) を概要に出し、差分の範囲に「前回の送信から」を足す。承認のあとの概要に merge できるかを出す。
4. **merge の片付け** (#258、design-merge.md): merge の確認の画面に「片付け」の段を足し、merge が GitHub で確かめられたあとに、worktree・ローカルのブランチ・`@f` の worktree を消し、GitHub のブランチを消し、base を早送りする。消せないものは残して、わけを出す。
5. **merge のあと** (#258、design-merge.md 5・6 章): ダッシュボードに結果を出し、残したものを `X` で片付け直せる。出来事に `kind: "merged"` を足し、見張りの agent が終わりを知る。

## やらないこと

- 対応案の中身を yugao がコードとして当てること (対応案は文。直すのは agent)。
- agent が merge・片付け・GitHub のブランチの削除をすること (人の承認だけ)。
- エディターなど、yugao の外のプロセスが worktree を開いているかを確かめること (design-merge.md 3.3)。
- 未コミットの変更がある worktree を消すこと (どのキーでも消さない)。

## 影響

- `internal/domain/actor` (`user:auto`)・`review` (GitHub のスレッドの会話の状態・ラウンド・片付けの決まり)・`outbox` (`delete_branch`)
- `internal/app` (取り込みのあとの自動の頼みごと・ラウンドの読み・片付け)、`internal/gitrepo` (worktree とブランチを消す・base の早送り)、`internal/ghsync`・`internal/github` (ブランチの削除)
- `internal/store` (マイグレーション 1 つ、28 以降の見込み)、`internal/readmodel`・`internal/mcpserver`・`internal/cli` (読むものを足す)
- `internal/tui` (対応の画面・概要・差分の範囲・merge の確認・ダッシュボード)、`internal/webui` (merge の承認の片付けの段)
- `internal/settings` (`[agent] auto_request`・`[merge] cleanup`)、文書 (`docs/tui.md`・`docs/agents.md`・`docs/mcp.md`・`docs/github.md`・`docs/web.md` と英語版)
