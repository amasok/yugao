# 集約と不変条件

集約は「1 つのトランザクションで守る決まりのまとまり」。yugao では、ローカルのレビュー (変更・スレッド) はローカルが持ち主で、GitHub に送ったもの (PR・投稿) は GitHub が持ち主になる。ここで書くのは、ローカルの側で守る決まり: **承認なしに送らない、二重に作らない、書き手を偽らせない、位置を見失わない**。

第 1 段階で作るのは、変更・スレッド・送り出しの操作 (push と PR の作成)・ラウンドの 4 つ。第 2・第 3 段階で足すものは、最後の節に書く。

## 一覧

| 集約 | 根 (root) | 中に含むもの | 1 つのトランザクションの例 |
|---|---|---|---|
| 変更 | 変更 (`chg_…`) | リポジトリ、役割、base と head のブランチと oid、見た head、番、ラウンドの番号、題と説明、結び付いた PR | `StartReview`、`HandOff`、`RequestReview`、`Refresh` |
| スレッド | スレッド (`th_…`) | 位置 (元と今)、状態、コメントの列、修正コミットの結び付け | `AddComment`、`Reply`、`MarkAddressed`、`Resolve` |
| ラウンド | (変更, 番号) | 渡した時刻と見た head、頼んだ時刻と head | `HandOff` (作る)、`RequestReview` (閉じる) |
| 送り出しの操作 | outbox の 1 行 (`op_…`) | 種類、payload、承認 (書き手・時刻・指紋・viewer)、状態、印、試した回数、結果 | `Approve` (積む)、`BeginSend`、`Complete`、`MarkVerify` |

変更とスレッドは別の集約だが、`HandOff` (下書きを渡す・番を変える・ラウンドを作る) と `Complete` (PR の作成が送れた・変更に PR を結ぶ) では同じトランザクションで一緒に変える。SQLite の 1 つのファイルにあるので、それで足りる ([コンテキストマップ](context-map.md))。

id はすべて接頭辞と ULID の文字列。入り口ではそのまま、または末尾の 6 字 (乱数の部分。変更の中で一意なら) で指せる (先頭は時刻なので、同じ時刻に作ったものがぶつかる)。ID と印の乱数は app か store で作り、domain は引数で受ける。

## 変更

不変条件:

1. 役割が `mine` の変更は、head のブランチごとに、`open` か `published` のものが高々 1 つ (store がリポジトリごとなので、リポジトリの中で)。
1. 変更は始めたときの head (`start_oid`) を持つ。store はリポジトリごと (git の共通ディレクトリの下、ADR 0106) なので、変更はリポジトリの id を持たず、git の操作は store のある共通ディレクトリで行う (今のブランチだけは起動したディレクトリで読む)。
2. head のブランチは base のブランチと違う。始めるときに、head に base にないコミットが 1 つ以上ある。
3. `head_oid` と `base_oid` を変えるのは `Refresh` (git から読み直す) だけ。エージェントや入り口が oid を指定して書き換えない。head は `refs/heads/<head_branch>`、`base_oid` は base の remote 追跡の ref と head の merge-base。`Refresh` は読み始めたときの `head_oid` と同じであることを条件に書く (古い head で上書きしない)。
4. **番の移り方**:
   ```
   (StartReview: エージェント) ──▶ user ──HandOff (user:tui)──▶ agent ──RequestReview (エージェント)──▶ user
                                    │                                                                 
                                    └──Approve (user:tui)──▶ 送り出しへ (番は user のまま)
   ```
   - `HandOff` は番が `user` のときだけ、ユーザーの下書きか `needs_agent` のスレッド (開いていて、最後のコメントがユーザーのもの) が 1 つ以上あるときだけできる。下書きをまとめて渡し (状態を `draft` から `sent_local` に)、`reviewed_oid` を今の `head_oid` にし、ラウンドを 1 つ進める。これらは 1 つのトランザクション。
   - `RequestReview` は番が `agent` のときだけできる。その前に `Refresh` して、頼んだときの head を記録する。
   - `TakeBack` (取り戻す) は番が `agent` のときに `user:tui` だけができ、番を `user` に戻してラウンドを閉じる (エージェントが止まったとき)。
   - ユーザーは番が `agent` のときも下書きを書ける (次の `HandOff` で渡る)。エージェントは番が `user` のときも返信できる (番は変わらない)。
5. 状態は `open`・`published` (PR を出した)・`closed`。`published` の変更は PR に結び付いている (PR の番号と node id がある)。PR の結び付けは、作成が送れたことの記録と同じトランザクションで書く。`Close` (閉じる) は `user:tui` だけができ、終わっていない送り出しの操作があるときはできない。閉じた変更のスレッドは残り、編集できない。
6. 題は空でなく 1 行の 256 字まで、説明は 65,000 バイトまで (GitHub の PR の本文の上限 65,536 から印の分を引いた値)。
7. ブランチの名前は `git check-ref-format --branch` を通り、`-` で始まらず、termsafe に通しても変わらないものだけ (表示のために洗っても、値が変わらないように)。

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

## ラウンド

1. ラウンドの番号は変更ごとに 1 から数える。`HandOff` で作り、`RequestReview` で閉じる。閉じていないラウンドは高々 1 つ。
2. 「前回から」の差分は、直前に閉じたラウンドの見た head (`reviewed_oid`) から今の head まで。見た head が今の履歴にない (rebase した) ときは、その旨を表示し、全体の差分を出す。

## 送り出しの操作

ここが「承認なしに GitHub に書かない」を守る場所 ([ADR 0100](adr/0100-local-first-approval-gate.md))。

不変条件:

1. **操作は必ず承認を持つ**。操作を積むのは `Approve` だけで、`Approve` を呼べるのは書き手が `user:tui` のときだけ。承認には、書き手・時刻・送り先・承認したときの GitHub の viewer・指紋 (`digest`) を記録する。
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
7. **順番**: 順番は承認 (`approval_id`) の中で数え、積んだ順に 1 つずつ送る。前の操作が `done` でなければ、後ろを送らない (例: push が済むまで PR を作らない)。`done` と `discarded` が終わり。送るのは 1 つのプロセスだけ (送り出しのロック)。
   - 終わっていない操作 (`pending`・`sending`・`held`・`failed`) がある変更と、`published` の変更には、新しい承認を作らない (2 つの TUI から承認しても 1 つだけ)。例外は `held`・`failed` からの「承認し直す」で、`pending`・`sending` がなければ、古い承認の残りを `discarded` にするのと同じトランザクションで新しい承認を作る。
8. **push**: push の操作は、`git push <承認した push 先の URL> <承認した oid>:refs/heads/<ブランチ>` で送る。`--force` は使わない (第 1 段階)。送ったあと、リモートのブランチが承認した oid であることを確かめて `done` にする。リモートが既に承認した oid なら、送らずに `done`。PR の作成の前にも、リモートのブランチが承認した oid のままか確かめ、違えば `held` (承認していないコミットを PR に入れない)。
9. 試した回数は、届いていないと分かったときは数えない。合わせて 5 回で `failed`。

## ログイン

1. GitHub のトークンは `gh auth token` から、使うたびに借りる。保存しない。
2. 承認したときの viewer (login と node id) を操作に記録する。送るときに viewer を確かめる (送り出しの不変条件 3)。

## 第 2・第 3 段階で足すもの (概要)

詳しい不変条件は、その段階の openspec の変更で書く。

| 段階 | 足すもの | 主な決まり |
|---|---|---|
| 2 | スレッドの取り込み (`Origin = github`、GitHub の node id) | GitHub が持ち主の値 (他者のコメント、解決の状態、outdated) は取り込みで GitHub に合わせ、ローカルの下書きと修正コミットの結び付けは消さない |
| 2 | 返信の下書き (エージェントが書き、ユーザーが承認する GitHub 向けのコメント) | 承認の指紋に本文と結ぶコミットの oid を入れる。送る順番は「push → 返信 → (選べば) 解決 → レビューの再依頼」 |
| 2 | merge の操作 | `mergePullRequest` に承認した head の oid (`expectedHeadOid`) を渡し、違えば GitHub が断る。merge の方法 (merge / squash / rebase) は承認の指紋に入れる |
| 3 | 他者の PR の変更 (`Role = theirs`) | head はチェックアウトせず `refs/yugao/pr/<番号>` に取る。エージェントの下書きは GitHub 向けの `draft` で、ユーザーが 1 つずつ「送る / 送らない」を決める |
| 3 | レビューの作成の操作 | `addPullRequestReview` を 1 回呼び、種類 (Comment / Approve / Request changes)・全体の本文・行のコメントをまとめて送って提出する。指紋に全部を入れる |
