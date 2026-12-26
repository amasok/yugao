# 集約と不変条件

集約は「1 つのトランザクションで守る決まりのまとまり」。yugao では、ローカルのレビュー (変更・スレッド) はローカルが持ち主で、GitHub に送ったもの (PR・投稿) は GitHub が持ち主になる。ここで書くのは、ローカルの側で守る決まり: **承認なしに送らない、二重に作らない、書き手を偽らせない、位置を見失わない**。

第 1〜第 3 段階 (自分の PR を出す・受けたレビューへの対応と merge・他者の PR のレビュー) と、横断の画面・Web の承認までが実装済み (2026-12-11 の main)。集約の決まりを書く場所は `internal/domain/review` と `internal/domain/outbox` で、ユースケース (`internal/app`) は「読む → 集約のメソッドで確かめて変える → 書く」だけにするのが目標。今のコードで app や store に決まりが漏れている所は、各節の「直す先」に書く。リファクタリングの段との対応は [ADR 0006](adr/0006-refactoring-with-aggregates-and-acl.md) にある。

## 一覧

store (リポジトリごとの SQLite、ADR 0106) の中の集約:

| 集約 | 根 (root) | 中に含むもの | 決まりの場所 | 1 つのトランザクションの例 |
|---|---|---|---|---|
| 変更 | 変更 (`chg_…`) | リポジトリ、役割 (`mine`・`theirs`)、base と head のブランチと oid、見た head、番、ラウンドの番号、題と説明、結び付いた PR とその署名 (`pr_link_sig`) | `review.Change` (review.go・github.go・theirs.go) | `StartReview`、`HandOff`、`RequestReview`、`Refresh`、`LinkPR`、`Close` |
| ラウンド | (変更, 番号) | 渡した時刻と見た head、頼んだ時刻と head | `review.Round` (review.go) | `HandOff` (作る)、`RequestReview`・`TakeBack` (閉じる) |
| スレッド | スレッド (`th_…`) | 位置 (元と今)、状態、コメントの列、修正コミットの結び付け、GitHub の写し (`GHThread`: node id・返事がまだ・渡さない)、返信の下書き (`gh_replies`) | `review.Thread`・`Comment`・`FixLink` (thread.go・addressed.go・fixlink.go・github.go・reply.go) | `AddComment`、`Reply`、`MarkAddressed`、`Resolve`、`WriteDraft`、`SetHold` |
| PR の写し | 変更 (`pr_snapshots` は変更ごとに 1 行) | PR の状態・draft・head・レビュー・checks。取り込みの休み (`gh_backoff`) は store に 1 行だけで、変更をまたぐ | `review.PRSnapshot` (github.go) | `SyncPR` の反映 (スレッドと一緒に書く) |
| 承認と送り出しの操作 | 承認 (`approval_id`) と、その中の outbox の行 (`op_…`) | 承認の種類 (`publish_pr`・`respond_pr`・`merge_pr`・`review_pr`)、操作の種類・payload・状態・印・試した回数・結果、承認の署名、Web の承認の記録 (`web_approvals`) | `outbox.Op`・`Approval`・`New*Approval` (outbox.go・respond.go・review.go・merge.go・request.go・fastforward.go・tasklink.go・webapproval.go) | `Approve` (積む)、`BeginSend`、`Succeed`・`NotReached`・`Unknown`・`Refuse`・`Hold`、`Recover`・`FoundSent`、`Retry`、`Discard` |
| 送るものの「見た」 | 変更と、送るもの 1 件の名前 (`send_seen`) | 見た中身の指紋・見た時刻・署名 (`mac`) | 名前は `review.SendItemName`、確かめは `app.Publish.allSeen` と `internal/app/seen_proof.go` | `MarkSendSeen`、`ApproveAll` (いま送る中身と比べて読む)。署名が合わない行は無いものとして扱う。変更を消すと消える |

store の外 (ホストの設定と状態のフォルダ) の持ち物。リポジトリをまたぐので store のトランザクションには入らず、ファイルのロック (`internal/filelock`) で守る:

| 持ち物 | 置き場所 | 決まりの場所 | 主な決まり |
|---|---|---|---|
| 登録 | `$XDG_CONFIG_HOME/yugao/repos.toml` (無い間は `folders.toml` を読むだけ) | `internal/workspace` (registry.go・folders.go)、ポートは `app.Registry` | 1,000 件・1 MiB まで、`owner/name` は登録のときに決めて読み直さない、書くのは TUI と、端末で確かめる `yugao repos` (予定、`openspec/changes/archive/2026-12-14-ghq-anywhere/` の 6.2) だけ ([ADR 0111](adr/0111-cross-repo-view.md)・[0113](adr/0113-global-registry-and-bare-worktrees.md)) |
| 承認の鍵と取り消し | `approval.key`・`revoked-approvals` | `internal/approvalkey`、ポートは `app.Signer`・`LinkSigner` | 承認と PR の結び付きに署名する。store の状態はサンドボックスから書けるので、取り消しはホストの側に持つ ([ADR 0100](adr/0100-local-first-approval-gate.md) の 7) |
| Web の承認の鍵 | `web-credentials.json` | `internal/approvalkey` (webcreds.go)、ポートは `app.WebCredentials` | 承認の鍵の HMAC つき、sign count は下げない ([ADR 0112](adr/0112-web-approval-with-user-verification.md)) |
| GitHub の読みの回数 | `agent-sync.json`・`others-read.json` (状態のフォルダ) | `internal/approvalkey` (agentsync.go・othersgate.go) | エージェントの読みは 1 時間 30 回、`status --reviews` は 60 秒の間隔。時刻だけを書く |

store の外の持ち物は、集約ではなく「ホストの設定」として扱い、決まりは adapter (`workspace`・`approvalkey`) が持つ。domain に移さない (ファイルとロックが決まりと切り離せないため)。

変更・スレッド・送り出しの操作は別の集約だが、`HandOff` (下書きを渡す・番を変える・ラウンドを作る) と、送れたときの記録 (`Succeed` と同じトランザクションで、PR の作成なら変更に PR を結ぶ、解決ならスレッドを解決にする) では同じトランザクションで一緒に変える。SQLite の 1 つのファイルにあるので、それで足りる ([コンテキストマップ](context-map.md))。

id はすべて接頭辞と ULID の文字列。入り口ではそのまま、または末尾の 6 字 (乱数の部分。変更の中で一意なら) で指せる (先頭は時刻なので、同じ時刻に作ったものがぶつかる)。ID と印の乱数は app か store で作り、domain は引数で受ける。

## 変更

不変条件:

1. 役割が `mine` の変更は、head のブランチごとに、`open` か `published` のものが高々 1 つ (store がリポジトリごとなので、リポジトリの中で)。役割が `theirs` の変更は、PR の番号ごとに `open` のものが高々 1 つ。どちらも store の一意のインデックス (`changes_live_head`・`changes_live_pr`) で守る。
2. 変更は始めたときの head (`start_oid`) を持つ。store はリポジトリごと (git の共通ディレクトリの下、ADR 0106) なので、変更はリポジトリの id を持たず、git の操作は store のある共通ディレクトリで行う (今のブランチだけは起動したディレクトリで読む)。
3. head のブランチは base のブランチと違う。始めるときに、head に base にないコミットが 1 つ以上ある。
4. `head_oid` と `base_oid` を変えるのは `Refresh` (git から読み直す) だけ。エージェントや入り口が oid を指定して書き換えない。head は `refs/heads/<head_branch>`、`base_oid` は base の remote 追跡の ref と head の merge-base。`Refresh` は読み始めたときの `head_oid` と同じであることを条件に書く (古い head で上書きしない)。
5. **番の移り方**:
   ```
   (StartReview: エージェント) ──▶ user ──HandOff (user:tui)──▶ agent ──RequestReview (エージェント)──▶ user
                                    │                                                                 
                                    └──Approve (user:tui・user:web)──▶ 送り出しへ (番は user のまま)
   ```
   - `HandOff` は番が `user` のときだけ、ユーザーの下書きか `needs_agent` のスレッド (開いていて、最後のコメントがユーザーのもの) が 1 つ以上あるときだけできる。下書きをまとめて渡し (状態を `draft` から `sent_local` に)、`reviewed_oid` を今の `head_oid` にし、ラウンドを 1 つ進める。これらは 1 つのトランザクション。
   - `RequestReview` は番が `agent` のときだけできる。その前に `Refresh` して、頼んだときの head を記録する。
   - `ReturnTurn` (自動で戻す) は、`open` の自分の変更で番が `agent` のとき、返事待ちのローカルのスレッドが 0 になったら、答えや解決の書き込みと同じトランザクションで番を `user` に戻してラウンドを閉じる。`reviewed_oid` は動かさず、頼まれた head も書かない (承認の画面の「頼まれていないコミット」の印が残る)。
   - `AddRequest` は、自動で戻したラウンドに、あとから来た頼みの head とまとめを 1 回だけ書く (番は動かない)。次のラウンドを渡したあとに届き、まだ返事待ちがあるときも、前のラウンドに書く。
   - `TakeBack` (取り戻す) は番が `agent` のときに `user:tui` だけができ、番を `user` に戻してラウンドを閉じる (エージェントが止まったとき)。`P`・`S`・`s` から確かめて取り戻すとき (`TakeBackRound`・`HandOffAgain`) は、聞いたときのラウンドの番号が同じことを条件にする。`HandOffAgain` は取り戻しと次の `HandOff` を 1 つのトランザクションで行い、`reviewed_oid` を動かさない。
   - ユーザーは番が `agent` のときも下書きを書ける (次の `HandOff` で渡る)。エージェントは番が `user` のときも返信できる (番は変わらない)。
6. 状態は `open`・`published` (PR を出した)・`closed`。`published` の変更は PR に結び付いている (PR の番号と node id がある)。PR の結び付けは、作成が送れたことの記録と同じトランザクションで書く。`Close` (閉じる) は `user:tui` だけができ、終わっていない送り出しの操作があるときはできない (保留・失敗の `put_artifact` は数えない)。閉じた変更のスレッドは残り、編集できない。
7. 題は空でなく 1 行の 256 字まで、説明は 65,000 バイトまで (GitHub の PR の本文の上限 65,536 から印の分を引いた値)。
8. ブランチの名前は `git check-ref-format --branch` を通り、`-` で始まらず、termsafe に通しても変わらないものだけ (表示のために洗っても、値が変わらないように)。
9. **PR の結び付き**: `published` (theirs は `open`) の変更だけを取り込む (`Change.CheckSyncable`)。結び付きはユーザーが結んだとき (PR を作った・`L` で結んだ) に承認の鍵で署名し、署名が合わない結び付きは「未確認」として取り込み・送り出しに使わない ([ADR 0108](adr/0108-pr-sync-ownership.md))。theirs の変更は始めたときに結び、あとから結び直さない (`CheckLinkable`)。1 つの PR は、生きている (`open`・`published`) 自分の変更 1 つにだけ結ぶ。
10. **他者の PR** (`theirs`): 自分の PR だけの操作 (`actor.MineOnly`) を断り、ほかの人の PR のレビューの承認は theirs だけ (`Change.CheckOp`)。GitHub で merge・close されたら閉じる (`CloseTheirs`)。

### 直す先 (変更)

- **状態を `published` に移すのが SQL の中にある**。結んでよいかの確かめは `review.Change.CheckLinkable` にあり、app/sync.go の `link` が呼ぶ。しかし移す操作そのものは `store.Tx.SetPublished` (store/outbox.go、PR の作成が送れたとき) と `SetPRLink` (store/github.go、`L` で結んだとき) の `UPDATE changes SET state = 'published' … WHERE state …` で、domain の型を通らない。→ `review.Change` に `Publish(pr, now)`・`Link(pr, sig, now)` を置いて移し方を持たせ、store はできた行を書くだけにする。SQL の `WHERE state` は二重の守りとして残してよい。
- **「1 つの PR は生きている自分の変更 1 つにだけ結ぶ」(不変条件 9) が app にしかない**。app/sync.go の `link` が `tx.LiveChangesOfPR` で確かめるだけで、一意のインデックスはない (`changes_live_pr` は theirs だけ)。→ `Link` の引数に「同じ PR に結んだほかの生きた変更」を渡して domain で確かめる。インデックスを足すかはマイグレーションが要るので、段 4 の PR で決める。
- **承認してよいかの確かめが 4 か所に写してある**。app/publish.go (`publish_pr`、open だけ)・respond.go の `canRespond` (`respond_pr`、published だけ)・review_send.go の `canReview` (`review_pr`、theirs の open だけ)・merge.go の `canMergeChange` (`merge_pr`、published が前提で形が違う) が、それぞれ状態と `c.Turn != review.TurnUser` と「終わっていない操作」を並べて確かめる。app/webscreens.go にも似た判定がある。→ `review.Change.CheckApprovable(kind)` (状態と番を承認の種類ごとに) と、送り出しの側の確かめ (下の「直す先 (承認と送り出しの操作)」) の 2 つに分けて、app はそれを呼ぶだけにする。
- **app/cross.go が状態を文字列で比べる** (`row.State != "published"`)。→ `review.StatePublished` の定数で比べる (readmodel の行に入れる型を合わせる)。

## スレッド

不変条件:

1. スレッドはコメントを 1 つ以上持つ。ただ 1 つの下書きを消すと、スレッドも消える。
2. **位置**: 行のスレッドは元の位置 (`path`・`side`・`start_line`・`line`・`commit_oid`) を持ち、あとから変えない。作るときに、その行が `commit_oid` の差分 (base_oid…commit_oid) の hunk の中にあることを確かめる。`start_line ≤ line`、両方とも同じ side。全体のスレッドは位置を持たない。
3. 今の位置と outdated は、`Refresh` で head が変わったときに `anchor.Map` で計算し直して書く。outdated になったスレッドは、head が戻っても outdated のまま (GitHub と同じ。元の位置で表示する)。詳しくは [ADR 0105](adr/0105-anchor-and-outdated.md)。
4. **状態の移り方**:
   ```
   open ──MarkAddressed (エージェント)──▶ addressed ──Resolve (user:tui)──▶ resolved
     ▲                                      │                                │
     └────── Reply / Reopen (user:tui) ─────┴──────── Reopen (user:tui) ─────┘
   ```
   - 解決 (`Resolve`) と開き直し (`Reopen`) はユーザーだけ。エージェントは解決できない。
   - ユーザーが `addressed` か `resolved` のスレッドに返信すると `open` に戻る。エージェントの返信は状態を変えない。
5. **コメント**:
   - ユーザーのコメントは `draft` で作り、`HandOff` で `sent_local` になる。エージェントは `draft` を読めない (MCP・CLI の読み取りに出ない)。
   - エージェントのコメントは作ったときから `sent_local`。
   - `draft` は書いた本人だけが直せて消せる。`sent_local` のコメントは直さない (直したいときは返信を足す)。
   - 本文は空でなく 65,536 バイトまで。書き手は入り口が決めた値で、本文や引数から取らない。
6. **修正コミットの結び付け** (`FixLink`):
   - 結ぶコミットは、結ぶときに変更の範囲 (`base_oid..head_oid`) にあり、merge のコミットでない。
   - 結び方は 2 つ: コミットメッセージの trailer `Yugao-Thread: th_…` (`Refresh` で読む) と、`mark_addressed` で oid を渡す (明示)。
   - 履歴を書き換えて oid が変わったとき (PR を出す前の rebase)、trailer の結び付けは `Refresh` で新しい oid に付け直す。明示の結び付けで、oid が範囲から消えたものは `lost` の印を付けて残す (消さない)。
   - `MarkAddressed` は、修正コミットの結び付けか返信のどちらかが 1 つ以上あるときだけできる (「何もせず対応済み」にさせない)。
7. **GitHub のスレッド** (`Origin = github`、[ADR 0108](adr/0108-pr-sync-ownership.md)): GitHub が持ち主のもの (他者のコメント、解決の状態) は取り込みで GitHub の値に合わせ、ローカルの `Resolve`・`Reopen` では変えない (`ErrResolveGitHub`)。解決は送り出しの `resolve_thread` が送れたときに写す。会話のスレッドは解決できず、他者の新しいコメントで開き直す。
8. **数と一意**: スレッドは変更ごとに `review.MaxThreadsPerChange` (2,000) まで。GitHub のスレッドの node id は変更の中で 1 つ (`threads_gh`)、会話のスレッドは変更ごとに高々 1 つ (`threads_conversation`)、GitHub のコメントの node id はスレッドの中で 1 つ (`comments_gh`)。いずれも store の一意のインデックスで守る。
9. **返信の下書き** (`gh_replies`、reply.go): スレッドごとに `draft` は高々 1 つ (store の一意のインデックス `gh_replies_live`)。渡さない (`Hold`) の移り方は `Hold.Next`。送るのは承認 (`respond_pr`・ほかの人の PR のレビュー) からだけ。
   - **取り下げ** (`withdrawn_drafts`、withdraw.go、[ADR 0121](adr/0121-agent-withdraws-stale-line-drafts.md)): ほかの人の PR の行の案だけの、もう 1 つの行き先。受け入れ待ち (`gh_replies` の `draft`) → `WithdrawDraft` (書いたエージェントが、頼まれた見直しの中で) → 取り下げ (`withdrawn_drafts` の行。送り出しは読まない) → `RestoreDraft` (`user:tui` だけ) → 受け入れ待ち。同じ id で移し、1 つの下書きはどちらか一方の表にだけある。戻した印のある案はもう取り下げられない。人が受け入れる・捨てる道は変わらない。
   - **取り下げの提案** (`withdraw_suggestions`、suggestion.go、[ADR 0122](adr/0122-suggest-withdrawing-accepted-drafts.md)): 人が受け入れて送っていない案に、書いたエージェントが付ける印。1 つの下書きに 1 行だけで、下書きは動かない。効いているかは保存せず、今の下書きと比べて決める (`SuggestionStands`)。答えるのは `user:tui` だけ: 取り下げる (`TakeSuggestions`、「取り下げ」に移す) か残す (`KeepSuggested`)。画面が見せていない提案があれば、承認と送り直しは断る。

### 直す先 (スレッド)

- **取り込みの反映が、スレッドの状態を直接書く所が残っている**。既にあるスレッドは `review.Thread.SyncState` (github.go) を通るが、app/sync.go の `apply` は新しい GitHub のスレッドを `th.State = review.ThreadResolved` で、会話のスレッドを `ThreadOpen` に戻す分岐で、メソッドを通さずに書く。→ `SyncState` を新しいスレッドと会話のスレッドにも広げ、`apply` を純粋な計算 ([ADR 0006](adr/0006-refactoring-with-aggregates-and-acl.md) の段 5) にするときに一緒に移す。
- **送れたあとのスレッドの書き換えが、集約のメソッドを通らない**。決まりは 2 つあり、どちらも app が状態を直接書く。(a) app/respond_send.go: `resolve_thread` が送れたら、GitHub のスレッドを解決にし、`ResolveOnSend`・`Awaiting`・`LocalAt` をまとめて書く。(b) app/review_send.go: ほかの人の PR のレビューで行のコメントを送ったら、もとの手元の下書きのスレッドを解決にする。→ それぞれ `review.Thread` のメソッド (例: `ResolvedOnGitHub(at, now)`・`SentAsReview(now)`) にし、段 4 の種類の表の終わりの処理から呼ぶ。

## ラウンド

1. ラウンドの番号は変更ごとに 1 から数える。`HandOff` で作り、`RequestReview`・`TakeBack`・`ReturnTurn` で閉じる。`ReturnTurn` で閉じたラウンド (`closed_by` が `request` で `requested_oid` が空。`Round.Returned`) は、あとから来た頼みを 1 回だけ受ける (`AddRequest`)。閉じていないラウンドは高々 1 つ。
2. 「前回から」の差分は、直前に閉じたラウンドの見た head (`reviewed_oid`) から今の head まで。見た head が今の履歴にない (rebase した) ときは、その旨を表示し、全体の差分を出す。

## 送り出しの操作

ここが「承認なしに GitHub に書かない」を守る場所 ([ADR 0100](adr/0100-local-first-approval-gate.md))。

不変条件:

1. **操作は必ず承認を持つ**。操作を積むのは承認 (`Approve` と、Web の `ApproveVerified`) だけで、呼べるのは書き手が `user:tui` か、本人確認を通った `user:web` のときだけ (store の CHECK も `approved_by IN ('user:tui','user:web')`)。承認には、書き手・時刻・送り先・承認したときの GitHub の viewer・指紋 (`digest`) を記録する。
2. **指紋**: 指紋は、確認の画面に出した値 (第 1 段階は、操作の種類・リポジトリ・push 先の URL・base のブランチと oid・head のブランチと oid・題・本文・draft・viewer。中身の一覧は第 1 段階の design の 7.1) を決まった順に並べた SHA-256。
   - 承認 (`Approve`) は画面に出した値を引数で受け、トランザクションの中で今の DB と git の値と比べ、違えば積まずに画面を出し直させる (画面を開いてから承認するまでの書き換えを通さない)。
   - `BeginSend` の前に、今の git (`rev-parse`・`remote get-url --push`) と DB から指紋を計算し直し、承認のものと違えば送らずに `held` (承認し直しが要る) にする。例: 承認のあとにエージェントがコミットを足した、PR の本文を直した、push 先を変えた。
3. **viewer**: 送るときの GitHub の viewer が承認したときと違えば、送らずに `held` にする。
4. **状態の移り方**:
   ```
   pending ──BeginSend──▶ sending ──成功──▶ done (結果を記録。変更に PR を結ぶ)
      ▲                      │
      │                      ├──届いていない──▶ pending (試した回数を数えない)
      │                      ├──分からない────▶ pending + verify ──照合──▶ done / pending / failed
      │ retry (user:tui)     ├──断られた──────▶ failed
      └──────────────────────┤
                             └──内容・viewer が違う──▶ held ──承認し直す (user:tui)──▶ discarded (+ 新しい承認の操作を pending で積む)
                                                         └──捨てる (user:tui)──▶ discarded
   ```
   `sending` のまま残った操作 (プロセスが落ちた) は、次に送る前に `pending + verify` に戻す。`verify` の付いた作成は、指紋と viewer の確かめより先に照合する (照合は読むだけ。指紋が変わっていても、yugao が作った PR を見失わない)。`failed` から「もう一度」(retry) で `pending` に戻すときも、`verify` は消さない。
5. **再送してよくない操作** (作成: PR の作成、第 2 段階からの返信の投稿・レビューの作成) は、届いたか分からないまま再送しない。`verify` の付いた作成は必ず照合から始め、見つかれば `done`、探し切って見つからなければ再送、探し切れなければ次に回す (asagao の照合と同じ)。
6. **印**: 作成の操作は、作るときに乱数 22 字の印を決めて payload に書き、本文の末尾に `<!-- yugao:op=<印> -->` を入れて送る。照合では、書き手が viewer のものだけを見て、同じ変更のどれかの作成の操作 (`discarded` を含む) の印を探す。送る本文に紛れた偽の印は送る前に取り除き、印がちょうど 1 つになるようにする。
7. **順番**: 順番は承認 (`approval_id`) の中で数え (store の `UNIQUE (approval_id, seq)`)、積んだ順に 1 つずつ送る。前の操作が `done` でなければ、後ろを送らない (例: push が済むまで PR を作らない)。`done` と `discarded` が終わり。送るのは 1 つのプロセスだけ (送り出しのロック)。
   - 終わっていない操作 (`pending`・`sending`・`held`・`failed`) がある変更には、新しい承認を作らない (2 つの TUI から承認しても 1 つだけ)。変更の状態は承認の種類ごとに決まる: `publish_pr` は `open` の自分の変更だけ、`respond_pr` と `merge_pr` は `published` の自分の変更だけ、`review_pr` は `open` の theirs の変更だけ。例外は `held`・`failed` からの「承認し直す」で、`pending`・`sending` がなければ、古い承認の残りを `discarded` にするのと同じトランザクションで新しい承認を作る。
8. **push**: push の操作は、`git push <承認した push 先の URL> <承認した oid>:refs/heads/<ブランチ>` で送る。`--force` は使わない (第 1 段階)。送ったあと、リモートのブランチが承認した oid であることを確かめて `done` にする。リモートが既に承認した oid なら、送らずに `done`。PR の作成の前にも、リモートのブランチが承認した oid のままか確かめ、違えば `held` (承認していないコミットを PR に入れない)。
9. 試した回数は、届いていないと分かったときは数えない。合わせて 5 回で `failed`。
10. **承認の署名と取り消し**: 承認の操作には承認の鍵で署名し、送る前に確かめる。`discarded`・`done` にした承認は、ホストの側の取り消しの記録 (`revoked-approvals`) にも書き、store の状態を書き戻されても送らない ([ADR 0100](adr/0100-local-first-approval-gate.md) の 7)。
11. **承認の種類と操作の種類**: どの承認にどの操作が入ってよいかは `outbox.KindOf` が決める (`publish_pr` は push・PR の作成・レビューの依頼、`respond_pr` は push・返信・PR へのコメント・解決・依頼・pending review・review の本文、`merge_pr` は merge、`review_pr` は返信・解決・レビューの提出・pending review・行のスレッド・review の本文)。同じ対応と承認できる書き手は、store の outbox の CHECK 制約にも二重に書いてある (操作の種類を足すときはマイグレーションも要る)。承認できる書き手は `user:tui` と、本人確認を通った `user:web` ([ADR 0112](adr/0112-web-approval-with-user-verification.md))。

### 直す先 (承認と送り出しの操作)

- **「終わっていない操作があれば新しい承認を作らない」(不変条件 7) の確かめが app に散っている**。app/publish.go の `opsState`・`unfinished()`、sync.go の `unfinishedOps`、review.go・respond.go・merge.go・fastforward.go がそれぞれ呼び、「承認し直す (`again`)」の例外も各所で書く。→ `outbox` に「変更の操作の一覧と `again` から、新しい承認を作ってよいか」を返す関数を置き、app はそれだけを呼ぶ。
- **送る操作の種類ごとの分岐が 6 ファイルに散っている** (`outbox.Kind` との比べが app/publish.go・review_send.go・respond.go・respond_send.go・reviewers.go と ghsync/respond.go に約 65 か所、2026-12-11 の見直しの数え)。→ 段 4 で、種類ごとの処理 (送る・照合する・終わったときの写し) を表にまとめる。
- **「署名を確かめた操作だけを送る」が、`sendOne` の中の順番だけで守られている**。`Remote` の書くメソッドは素の `outbox.Op` を受ける。→ 段 4 で、確かめた操作だけが作れる型を Remote に渡す ([ADR 0006](adr/0006-refactoring-with-aggregates-and-acl.md) の「決めてほしいこと」の 1)。
- **レビュアーの案を使い切る決まりが store にある**。store/outbox.go の `UpdateOp` が、レビューの依頼 (`request_reviews`) が `done` になったときに `useProposals` (store/reviewers.go) で案を空にする (「案は 1 回だけ使う」)。→ 段 4 の種類の表の `request_reviews` の終わりの処理に移し、store は書くだけにする。
- store の `UpdateOp` は状態を確かめずに書く。移り方は `outbox.Op` のメソッド (`BeginSend`・`Succeed`・`Retry`・`Discard` など) が確かめるので、app がメソッドを通さずに `Op.State` を書かないことを守る (今は通している。段 4 で種類の表に移すときに崩さない)。

## ログイン

1. GitHub のトークンは `gh auth token` から、使うたびに借りる。保存しない。
2. 承認したときの viewer (login と node id) を操作に記録する。送るときに viewer を確かめる (送り出しの不変条件 3)。

## PR の写し

1. 取り込み (`SyncPR`) は GitHub を読むだけで書かない。GitHub の PR・レビュー・スレッドを `review.PRRead` (domain の型。GitHub の JSON からの翻訳は `internal/ghsync`) で受け、PR の写し (`pr_snapshots`) とスレッドを 1 つのトランザクションで書く。
2. 書く前に、変更が今も取り込める状態 (`CheckSyncable`) で、結び付き (署名・番号・node id・役割) が読み始めたときと同じことを確かめる。違えば書かない (`ErrLinkUnverified`)。
3. GitHub の上限に当たったら、休み (`gh_backoff`、store に 1 行) を記録し、その間はその store のどの変更も読まない。
4. GitHub で merge された自分の PR の変更は閉じる (`CloseMerged`)。ただし終わっていない送り出しの操作があれば閉じずに知らせる (保留・失敗の `put_artifact` は数えない)。

### 直す先 (PR の写し)

- **merge されたら閉じる決まりが 2 か所にあり、条件が違う**。app/sync.go の反映は終わっていない操作があれば閉じないが、app/merge.go の `recordMerged` (merge の操作が送れたとき) はその確かめなしに `CloseMerged` を呼び、`snap.State = review.PRMerged` を直接書く。→ `review.Change` か `PRSnapshot` のメソッド 1 つ (「merge された」を当てる) にまとめ、両方から呼ぶ。段 4 の種類の表 (`merge_pr` の終わり) と段 5 の反映で一緒に直す。

## 第 2・第 3 段階と、その後に足したもの

詳しい不変条件は、その段階の openspec の変更 (archive) と ADR にある。

| 足したもの | 集約 | 主な決まり |
|---|---|---|
| 取り込み (GitHub のスレッド・会話のスレッド・PR の様子)・返信の下書き・PR の結び付きの署名 | スレッド・PR の写し・変更 | [ADR 0108](adr/0108-pr-sync-ownership.md) |
| 返信・PR へのコメント・解決・再依頼・merge の送り出しの操作 | 承認と送り出しの操作 | [ADR 0109](adr/0109-respond-and-merge-outbox.md) |
| 早送り (GitHub にだけあるコミットの取り込み) | 変更 (head の読み直し) | [ADR 0110](adr/0110-fast-forward-without-repo-commands.md)、`outbox.FF*` |
| 他者の PR の変更 (`Role = theirs`) とレビューの提出 | 変更・スレッド・承認と送り出しの操作 | head はチェックアウトせず `refs/yugao/pr/<番号>` に取る。エージェントの下書きはユーザーが 1 つずつ「送る / 送らない」を決める。提出は 1 つの承認にまとめ、指紋に全部を入れる |
| 横断の画面・`status --reviews`・ほかの人の PR の一覧 | (集約なし。登録と、各リポジトリの store の読み) | [ADR 0111](adr/0111-cross-repo-view.md)・[0113](adr/0113-global-registry-and-bare-worktrees.md)。ほかの人の PR は GitHub から読むだけでメモリに持ち、store に書かない |
| Web の承認 (`user:web`) | 承認と送り出しの操作 (`web_approvals` は振り返りの記録) | [ADR 0112](adr/0112-web-approval-with-user-verification.md) |
| レビュアーの案 (`propose_reviewers`)・Asana のタスクの結び付け | 変更 (案は送らない)・承認 (`publish_pr` の本文) | `review.ParseReviewers`、`outbox.ValidTaskLink` |
