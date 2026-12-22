# 設計: merge と片付け (Issue #258、段 4〜6)

design.md の続き。今の merge の確認の画面 (`M`) は docs/tui.md の「merge」と `internal/app/merge.go`。

## 1. 今の merge

- 概要の `M` で、開くときに GitHub から読み直し、結び付き・番・head が同じ・送り出しが終わっている・変更の依頼が無い・`mergeStateStatus` がそろうときだけ開く。
- `y` で承認すると、`merge_pr` の承認 (操作 1 つ `merge_pr`、payload に head の oid と方法) を署名して積み、すぐ送る。merge できたら `recordMerged` が変更を閉じる。yugao の外で merge されたのを取り込みで知ったときも閉じる (`sync_plan.go`)。
- 「merge したあと、ブランチは消しません (GitHub の設定に任せます)」とだけ出す。worktree・ローカルのブランチ・`@f` の worktree は残る。

## 2. 確認の画面 (段 4・5)

```
 merge ─ acme/tasknote PR #31  feat/due-date → main ・ 開くときに GitHub から取り込みました
 GitHub     @you として merge する
 head       7d13b90 (GitHub と手元が同じ。この head のときだけ merge します)
 base       main (acme/tasknote)
 レビュー   承認済み (✓ github:octocat)    CI ✓ 成功    merge できる (CLEAN)
 方法       ( ) merge commit   (●) squash   ( ) rebase        1・2・3 で選ぶ
 ─ merge したあとの片付け ─ space 入れる/外す ───────────────────────────
▌[✓] worktree を消す           ~/src/tasknote/.worktrees/feat-due-date
       きれい ・ 未 push のコミットなし ・ 作業中の頼みごとなし
 [✓] ローカルのブランチを消す  feat/due-date (merge した head のときだけ)
 [✓] GitHub のブランチを消す   feat/due-date (リポジトリの設定: 自動では消さない)
 [✓] main を早送りする         ~/src/tasknote (main を開いている所、きれい)
 [ ] @f の worktree を消す     ─ ありません
 ─ 注意 ─────────────────────────────────────────────────────
   エディターやほかの端末がこの worktree を開いているかは確かめられません
   片付けは merge が GitHub で確かめられてから行います。片付けに失敗しても merge は戻しません
   ローカルのやりとり 4 件は、変更を閉じたあとも読めます
 y承認して merge   1-3方法   space片付けを入れる/外す   escやめる
```

- 行の順は、デザインカンプに合わせて worktree → ローカルのブランチ → GitHub のブランチ → base の早送り → `@f` の worktree (Web も同じ)。行う順は 3.7 のまま。初めの選びは設定 `[merge] cleanup` (既定は全部、Q7) で、下の確かめで消せないものは灰色の `[-]` で選べず、わけを 1 行出す (例: `[-] worktree を消す … まだコミットしていない変更が 1 ファイル (notes.md)`)。
- base の早送りがリポジトリの中の git の設定 (sandbox の agent が書ける) を使うときは、初めは外す。`space` で入れたときだけ行い、Web では選べない。
- 無視されたファイル (`.gitignore` に合うファイル) がある worktree は初めに外し、`⚠ 無視されたファイル 3 個も消えます (.env ほか)` と出す。`space` で入れたときだけ消す (Q9)。
- 片付けの選びは画面の中だけで、承認したときに payload に入る (D6)。
- 選べる行が 1 つも無いときは段を「片付けるものはありません」の 1 行にする。
- 設定:

```toml
[merge]
cleanup = ["gh_branch", "base", "worktree", "branch", "fix"]   # 既定は全部。[] で何も選ばない
```

## 3. 手元の片付け (段 4。base の早送りは段 5)

### 3.1 承認に入れるもの (D6)

`merge_pr` の操作の payload に `cleanup` を足す。指紋 (`Fingerprint.Digest`) に入り、署名される。

| 欄 | 中身 |
|---|---|
| `worktree` | 消す worktree の実のパス (画面を開いたときに git で読んだもの) と、その HEAD のブランチ |
| `branch` | 消すローカルのブランチの名前 |
| `fix` | `@f` の worktree のパスとブランチ (yugao が作ったもの) |
| `base` | 早送りする base のブランチ・それを開いている worktree の実のパス (無ければ空)・承認のときの手元の base の oid・つなぎ方 (今の `F` の `FFRequest` と同じ `URL`・`Allowed`・`Runs`。画面にも `F` と同じ行で出す) |
| `ignored` | 無視されたファイルも消してよいか (Q9) と、そのときの無視されたファイルの数と名前の一覧の digest (名前を並べたもの。1,000 個を超える worktree では入れられない) |
| `head` | merge する head の oid (今ある欄)。ローカルのブランチと GitHub のブランチを消すときの条件 |

- 何を消すかは署名した payload からだけ読む。store の行 (`merge_cleanups`) は結果を書くだけで、そこから読まない。sandbox が store に行を書き足しても、消す先は増えない。
- **片付けてよいかの確かめ** (H1)。今の `Verify` は、操作が全部 `done` になった承認を取り消しの一覧で断る (`sender_revoke.go` の `owedRevokes`) ので、そのままは使えない。取り消しを見ないだけにすると、捨てた merge の承認を sandbox が store で `done` に書き換えたときに区別できない。だから次の 3 つを全部求める:
  1. 署名: `approval_core.go` に `verifySigned` (新、署名と鍵だけを確かめる。`Verify` と同じファイルに置く今の決まりのまま) を足す。
  2. 捨てていない: merge の承認を捨てるときは、今の取り消しに加えて `RevokeID(approval, "cleanup")` も取り消しの一覧に入れる。送り終えたときは入れない。片付けはこの取り消しがあれば断る。
  3. merge が GitHub で済んだ: 送ったプロセスがすぐ行う片付けは、merge の答え (メモリの中の、merge した head と `mergeCommit`) で確かめる。`pending` のやり直しと `X` は、消す前に GitHub から PR を読み、`MERGED` で head が payload の head と同じことを確かめる。読めなければ (オフライン・上限) 何も消さずに `pending` のまま残す。
- `approval show`・`get_approval`・`list_approvals` には、片付けの種類だけを出し、手元のパスは出さない (今の「手元のパスを出さない」決まり)。TUI と Web の確認の画面と記録にはパスを出す。

### 3.2 worktree を消す確かめ (D8)

確認の画面を開くときと、消す直前の 2 回、同じ関数 (`gitrepo.CheckRemovable`、新) で確かめる。1 つでも外れたら消さず、わけの種類を `merge_cleanups.reason` に書く。

| 確かめ | 外れたときのわけ |
|---|---|
| メインの作業ツリーでも base を開いている worktree でもない、リンクした worktree (`.git` がファイルで、共通ディレクトリの `worktrees/<名>` を指す) | `outside` |
| `Lstat` でシンボリックリンクでなく、実のパスが、このリポジトリの登録の置き場所 (`repos.toml` の `worktrees`、書いていなければ既定の置き場所) の下で、payload のパスと同じ。登録していないリポジトリ・置き場所の分からないリポジトリでは消さない | `outside` |
| HEAD が payload のブランチで、そのコミットが merge した head と同じか、その祖先 (手元にだけあるコミットが無い) | `unpushed` |
| 変更・未追跡のファイルが無い (`git status --porcelain --untracked-files=all`) | `dirty` |
| 無視されたファイルが無い。または承認で `ignored` を入れていて、今の無視されたファイルの数と名前の digest が承認のときと同じ (あとから `.env.production` などが増えていれば消さない) | `ignored` |
| `git worktree lock` されていない・サブモジュールが無い | `locked` |
| この変更の頼みごとが `taken` でない。この変更に絞った見張りの記録 (`change` を付けた待ち) が 2 分以内に無い。レーン全体・リポジトリ全体の見張りでは残さない (常駐する見張りがいても片付けられるように。カンプ 10・11 の流れ) | `busy` |
| ほかの yugao の TUI がこの worktree を開いていない (3.8 の `tuiopen` の問い合わせ) | `busy` |
| リポジトリの中の設定に、コマンドを動かすもの (`core.fsmonitor` など。今の `@f` の確かめと同じ表) が無い | `settings` |

- git はフックとリポジトリの中の設定のコマンドを使わずに動かす (今の `RemoveFixWorktree` と `F` の早送りと同じ環境)。消すのは `git worktree remove <path>` (`--force` を付けない。git も汚れた worktree を断る)。
- 見張りの記録 (`agent-watch.json`) は agent の申告で確かめていないが、「消さない」側にだけ効かせる。
- 確かめてから消すまでの短い隙間 (ミリ秒) に無視されたファイルが増えると、git はそれを消す。隙間は文書に書く (未追跡のファイルは git が断るので消えない)。

### 3.3 開いているプロセス (Q8)

yugao が確かめられるのは、yugao の TUI (自分とほか。3.8)・この変更の頼みごと・この変更に絞った見張りの記録だけ。エディター・シェル・agent の作業のフォルダは確かめられないので、注意の段に「エディターやほかの端末がこの worktree を開いているかは確かめられません。消したあとも、その中にいたシェルは消えたフォルダに残ります」と必ず出す。カンプの「ここを開いているプロセスなし」は出さない。

### 3.4 ローカルのブランチ

- worktree を消せたあと (または worktree が無いとき) に、どの worktree もそのブランチを開いていないこと・base とリポジトリの既定のブランチでないこと・yugao のほかの開いた変更の base でないことを確かめ、`update-ref -d refs/heads/<b> <確かめたときの oid>` (条件付き) で消す。確かめたときの oid は merge した head と同じかその祖先 (3.2) でなければならない。ブランチが動いていたら消さない (`moved`)。
- worktree を残したときは、ブランチも残す (`kept`、わけは worktree と同じ)。

### 3.5 `@f` の worktree

今の `RemoveFixWorktree` を使う。書きかけ (`FixDirty`) があれば残す。修正のブランチ (`yugao/fix-<PR>`) のコミットが merge した head に含まれるときだけブランチも消す。

### 3.6 base の早送り (段 5、Q13)

- 早送りの先は merge の答えの `mergeCommit` (やり直しのときは GitHub から読み直した PR の `mergeCommit`) だけ。その後に base が進んでいても、そこまでは進めない。
- その oid を、payload のつなぎ方 (`URL`・`Allowed`・`Runs`、承認のときに画面に出したもの) で、今の早送り (`F`、ADR 0110) と同じく一時の bare リポジトリで取ってきて、pack だけを手元に移す。つなぎ方が今の設定と違えば飛ばす (`base_moved`)。
- 手元の base が承認のときの oid のままで、`mergeCommit` の祖先のときだけ進める (違えば `base_moved`、祖先でなければ `base_not_ff`)。base を開いている worktree があれば、きれいで・HEAD が base のときだけ、フックと設定のコマンドなしで早送りする (外れたら `base_dirty`)。
- base を開いている worktree が無ければ、`update-ref refs/heads/<base> <new> <old>` (条件付き) だけ。

### 3.7 順番と記録

順番は GitHub のブランチ → base の早送り → `@f` の worktree → worktree → ローカルのブランチ。

- merge の操作が `done` になった Tx で、選んだ段ごとに `merge_cleanups` に `pending` の行を書く。手元の片付けはその Tx の後、送ったプロセス (TUI か Web) で行い、段ごとに `done`・`kept` (わけつき)・`failed` (わけつき) を書く。
- **1 つのプロセスだけが行う**: 段を始める前に、条件付きの更新で `pending` → `running` (`owner` にプロセスの印、`lease_until` に 2 分後) にする。取れなかったプロセスは何もしない。期限を過ぎた `running` は `pending` と同じに扱う。`X` も同じ取り方をする。
- 途中でプロセスが止まって `pending` が残れば、その変更のリポジトリを開いている TUI か Web が、**merge から 10 分の間だけ** 3.1 の 3 と 3.2 から自動でやり直す (Q15)。10 分を過ぎたら自動では行わず、`⚠` の行と `X` に回す (5.3)。横断のダッシュボードの読みでは、ほかのリポジトリの片付けを行わない。MCP と CLI (agent のプロセス) では行わない。
- merge が失敗・保留したときは `merge_cleanups` を書かない (何も消さない)。

### 3.8 開いていた TUI を移す

- 消す worktree が、片付けを行う TUI の開いているリポジトリの作業ツリーなら、消す前に TUI をメインの作業ツリーへ移す。移すのは `cmd/yugao` のポート `Relocate(top)` (新) で、次を作り直す: wire でメインの作業ツリーの `gitrepo.Repo` (`repopath.Top`) とユースケースを開き直す (store は共通ディレクトリにあるので同じものを使う)・裏の読み (GitHub・`data_version`) を止めて始め直す・`tuiopen` のソケットの開く先の印を替える・プロセスの作業フォルダを替える。bare の形 (メインの作業ツリーが無い) ではダッシュボードへ戻る (リポジトリの画面を閉じる)。
- 移せなかったら worktree を消さない (`busy`)。
- **ほかの TUI**: `tuiopen` に「どの作業ツリーを開いているか」を聞く問い合わせ (`where`) を足し、TUI は作業ツリーの実のパスの印 (設定のフォルダの印 `HomeMark` と同じ作りの HMAC。パスそのものは答えない) を返す。片付けを行うプロセス (TUI でも Web でも) は、消す worktree の印と同じものを返す TUI が 1 つでもあれば消さない (`busy`)。その TUI には `⚠` の行が出て、移ってから `X` で消せる。Web で承認したときも、この確かめで同じに消す (Q14)。

## 4. GitHub のブランチを消す (段 5、D9)

### 4.1 操作 `delete_branch`

- merge の承認の 2 つ目の操作。payload は ref の名前と、merge した head の oid。merge の操作が `done` になってから送る (今の操作の順の決まり)。
- 送る前に GitHub で確かめる: PR の head が同じリポジトリ (fork でない)・ブランチが base とリポジトリの既定のブランチでない・ブランチの今の oid が payload の oid と同じ・**そのブランチを base か head にする開いた PR がほかに無い** (あれば消すとその PR が閉じるので消さない、`other_pr_base`)・保護のルールや削除を禁じる ruleset が無い (`protected`)。読めないものがあれば残す。
- 消す: GraphQL の ref の削除。確かめと削除の間に push されうる隙間は、条件付きの更新 (`updateRefs` の `beforeOid`) で閉じる。
- ブランチがもう無ければ `done`。確かめで見えなかった保護のルールで断られたら `failed` (`protected`)。どちらも merge は戻さない。
- 確かめの外れ: fork は `fork`、base・既定のブランチは `base_branch`、oid が違えば `moved`、ほかの PR の base は `other_pr_base`。外れたときは操作を `done` にして、わけを `merge_cleanups` に書く (承認を「失敗」にしない)。
- GitHub のエラーで送れなかったときは、操作が `failed` で残る。変更は閉じていて `M` は開かないので、概要の `r` で `delete_branch` だけを送り直し、`x` で捨てる。
- リポジトリの設定 `deleteBranchOnMerge` が真なら、行は「GitHub が消します (リポジトリの設定)」で選べず、操作を積まない。

### 4.2 outbox

`approval_kind = 'merge_pr'` に許す操作を `merge_pr`・`delete_branch` にする (段 4 のマイグレーション)。`opHandlers` に (`merge_pr`, `delete_branch`) を足す。

## 5. merge のあと (段 6)

### 5.1 ダッシュボード

```
 ✓ tasknote #31 を merge しました (squash → main 3e8a1f0) ・ 変更を閉じました
   merge ✓ → GitHub のブランチ ✓ → main を早送り ✓ → worktree ✓ → ローカルのブランチ ✓
   消した worktree: ~/src/tasknote/.worktrees/feat-due-date ・ この画面はメインの作業ツリーに移りました
 リポジトリ  PR   題                         GitHub
 api-gw     #88  ログインの失敗を数える      レビュー中
 tasknote   #31  期限のないタスクを最後に    ✓ merge 済み (たった今)        ← 灰色
 ⚠ worktree を残しました ・ tasknote #31 ・ まだコミットしていない変更が 1 ファイル (notes.md)
```

- merge を承認した TUI は、送り終えるとダッシュボードの `2 自分の PR` に戻り、上に結果の 3 行を出す (次のキーか 1 分で消える)。
- 進み具合の行は `merge_cleanups` から描く (`pending` は `…`、`kept` は `─ 残した`、`failed` は `✗`)。

### 5.2 merge 済みの行 (Q11)

merge で閉じた自分の変更は、閉じてから 24 時間、`2 自分の PR` に灰色の行で残る (`✓ merge 済み (n 時間前)`)。そのあとは出さない。カンプの「履歴 (gh) に移ります」は、`gh` が移動の履歴なので使わない。

### 5.3 残したもの と `X`

- `kept`・`failed` の手元の段 (worktree・ローカルのブランチ・`@f`) は、24 時間を過ぎても、その worktree かブランチがある間は `⚠` の行で残す (ダッシュボードの読みで `Lstat` だけ確かめ、無くなっていれば行を `done` にする)。
- `⚠` の行で `X`: 消すものとわけを足もとに出し (`worktree ~/src/…/feat-due-date とブランチ feat/due-date を消しますか (y/N)`)、`y` で 3.2〜3.5 を確かめ直して消す。消す先は署名した payload から読む (3.1)。未コミットの変更などが残っていれば消さず、同じわけを出す (どのキーでも未コミットの変更を消さない)。
- `⚠` の行の `enter` は変更を開く (閉じた変更の概要)。

## 6. agent の側 (D11、Q10)

- 出来事 `kind: "merged"` (新): 変更が merge で閉じるときに 1 回だけ (`CloseMerged` が真を返したとき)。yugao の merge で閉じたとき (`recordMerged`) と、取り込みで merge を知って閉じたとき (`sync_plan.go`) のどちらか一方だけが書く。送れたか分からなかった yugao の merge をあとの取り込みで知ったときは、その変更に `merge_pr` の操作があれば `approval: "merge_pr"` を付ける。欄は今の出来事と同じ (`change`・`at`・`approval` (yugao の merge なら `merge_pr`、外なら無し))。片付けの結果は出来事にしない。
- `get_review`・`yugao review show --json` に `merge` (`{ "state": "merged", "method": "squash", "merged_at": …, "by_yugao": true, "cleanup": [{ "step": "worktree", "state": "kept", "reason": "dirty" }] }`) を足す。パス・ファイル名は出さない。
- instructions の watch の組に 1 文: 「`merged` の出来事が来たら、その変更の作業を終える。worktree は人が片付ける」。
- 変更を閉じたときの頼みごと・会話の扱いは今のまま。

## 7. store (段 4、D10)

マイグレーション 1 つ。番号は review-layout 段 6 (27 の見込み) の後で、28 以降 (リーダーが決める)。

```sql
-- outbox: merge_pr の承認に delete_branch を許す (今の outbox の作り直しと同じ手順で、CHECK だけを変える。
--   手本の v7 より後のマイグレーション 25 で足した revoke_settled の列と outbox_unsettled の索引も引き継ぐ。
--   kind の CHECK があればそこにも delete_branch を足す)
--   OR (approval_kind = 'merge_pr' AND kind IN ('merge_pr','delete_branch'))
-- events: kind に 'merged' を足す (agent-watch の 26 と同じ作り直しの手順。seq と epoch を保つ)
CREATE TABLE merge_cleanups (
  change_id   TEXT NOT NULL REFERENCES changes(id),
  approval_id TEXT NOT NULL,
  step        TEXT NOT NULL CHECK (step IN ('gh_branch','base','fix','worktree','branch')),
  state       TEXT NOT NULL CHECK (state IN ('pending','running','done','kept','failed')),
  reason      TEXT CHECK (reason IS NULL OR reason IN ('outside','unpushed','dirty','ignored','locked','busy',
                'settings','moved','base_dirty','base_not_ff','base_moved','other_pr_base','protected',
                'fork','base_branch','gh_auto','failed')),
  owner       TEXT CHECK (owner IS NULL OR length(owner) <= 64),
  lease_until TEXT,
  updated_at  TEXT NOT NULL,
  PRIMARY KEY (change_id, step)
);
```

- 作り直す 2 つの表は、今の行をすべて写し、`events` の seq とカーソルの epoch が変わらないことをテストで確かめる。
- `merge_cleanups` にはパスを書かない (パスは署名した payload にだけある)。

## 8. テスト

- 段 4: マイグレーション (今の最後の版の store に行を入れて上げる。outbox と events の行と seq が残る。outbox の `revoke_settled` と索引が残る)・**捨てた merge の承認を store で `done` に書き換えて `pending` の行を足しても何も消えない**・**済んだ merge の承認では片付けが動く**・`pending` のやり直しで GitHub が読めなければ何も消さず `pending` のまま・TUI 2 つと Web が同時にやり直しても 1 つだけが行う (`running` の取り合い)・merge から 10 分を過ぎた `pending` は自動では行わない・無視されたファイルが承認のあとに増えたら消さない・見張りがレーン全体なら消し、この変更に絞った見張りなら残す・ほかの TUI がその worktree を開いていれば残す・`merged` は 1 回だけ・payload の `cleanup` が指紋に入る (選びを変えると指紋が変わる)・store の `merge_cleanups` を書き足しても消す先が増えない・署名の合わない payload では何も消さない・3.2 の表の各行 (シンボリックリンク・置き場所の外・メインの作業ツリー・未 push・汚い・未追跡・無視されたファイル・lock・作業中の頼みごと・見張りの記録・`core.fsmonitor`)・確かめと消す間に未追跡のファイルを足すと git が断る・merge が失敗したら何も消さない・ローカルのブランチが動いていたら消さない・TUI が開いている worktree は移ってから消す (bare はダッシュボードへ)・`pending` が残ったら TUI で開き直すとやり直す、MCP では行わない・出来事 `merged` (yugao の merge と外の merge)。
- 段 5: `delete_branch` (fork・base・既定のブランチ・oid が違う・ほかの PR の base・もう無い・保護で断られる・`deleteBranchOnMerge`)・merge が `done` になる前に送らない・base の早送り (きれい / 汚い / 祖先でない / base を開いた worktree が無い)・フックが動かない・Web の選びが `rev` に結ばれ、承認の payload に入る。
- 段 6: ダッシュボードの結果の行・24 時間の灰色の行・`⚠` の行と `X` (y で消える / 汚いままなら消さない / 署名した payload のパスだけ)・`get_review` の `merge` にパスが無い。
