# 設計: 自分の PR の取り込みの案と、確認の画面 `link_pr`

Issue #169。決まったこと (Issue のコメントの質問 1〜9、すべて推奨案) はそのまま入れる。入り口の形・画面のモック・出力・文書・テストは design-ui.md。

## 1. 流れ

```
エージェント (MCP start_review {pr: N})
   │ GitHub を 1 回読む (今の theirs の読み、エージェントの読みに数える)
   │ 作者が viewer → 断らずに「取り込みの案」へ (theirs は作らない)
   ▼
changes (role = mine, open, pr_number は空) + link_proposals (未承認の行)
   │ 承認の前: 手元の読みと相談だけ。sync_reviews は断る。publish_pr は開かない
   │ ユーザーが TUI の L (または yugao web) で画面を開く
   ▼
確認の画面 link_pr: GitHub から PR を読み直し、値と指紋を作る
   │ y (Web は本人確認) → 承認の直前に読み直して指紋を比べる
   ▼
今の L と同じ署名で結ぶ (published) + 案の行に承認を書く → すぐ取り込む
```

- GitHub には何も書かない。refs も書かない (fetch しない、質問 3)。
- 番 (user・agent) は問わない (決めること 2)。結び付きはコードに触れず、何も送らないので。

## 2. データ (マイグレーション 14)

`internal/store/schema.go` の末尾に 1 つ足す。今の最後は 13 (#166)。15 は #168 (`review_proposals`) が予約済み。outbox は作り直さない (15 と CHECK はぶつからない)。

```sql
-- 14: 自分の PR の取り込みの案 (openspec/changes/link-own-pr design.md 2 章)。
-- 変更ごとに 1 行。approved_* が NULL の間は未承認の案。承認した後は記録として残す。
CREATE TABLE link_proposals (
  change_id   TEXT PRIMARY KEY REFERENCES changes(id),
  repo        TEXT NOT NULL CHECK (length(repo) BETWEEN 3 AND 200),
  pr_number   INTEGER NOT NULL CHECK (pr_number BETWEEN 1 AND 1000000000),
  pr_node_id  TEXT NOT NULL CHECK (length(pr_node_id) BETWEEN 1 AND 200),
  head_branch TEXT NOT NULL CHECK (length(head_branch) BETWEEN 1 AND 255),
  base_branch TEXT NOT NULL CHECK (length(base_branch) BETWEEN 1 AND 255),
  head_oid    TEXT NOT NULL CHECK (length(head_oid) IN (40, 64)),
  author      TEXT NOT NULL CHECK (length(author) BETWEEN 1 AND 39),
  title       TEXT NOT NULL CHECK (length(title) <= 256),
  proposed_by TEXT NOT NULL CHECK (length(proposed_by) BETWEEN 1 AND 200),
  proposed_at TEXT NOT NULL,
  approval_id TEXT,
  approved_by TEXT CHECK (approved_by IS NULL OR approved_by IN ('user:tui','user:web')),
  approved_at TEXT,
  fingerprint TEXT CHECK (fingerprint IS NULL OR length(fingerprint) = 64),
  CHECK ((approved_by IS NULL) = (approved_at IS NULL)
     AND (approved_by IS NULL) = (fingerprint IS NULL)
     AND (approved_by IS NULL) = (approval_id IS NULL))
);
CREATE INDEX link_proposals_pr ON link_proposals(pr_number);
-- Web の承認の記録に種類と指紋 (質問 6)。今の行は outbox の承認 (fingerprint は NULL)。
ALTER TABLE web_approvals ADD COLUMN kind TEXT NOT NULL DEFAULT 'outbox' CHECK (kind IN ('outbox','link_pr'));
ALTER TABLE web_approvals ADD COLUMN fingerprint TEXT CHECK (fingerprint IS NULL OR length(fingerprint) = 64);
```

- **生きている案** は「`open` の変更の、`approved_at` が NULL の行」と 1 か所 (`review.LinkProposal.Live(c)`) で決め、出力・`LiveLinkProposalsOfPR`・`kindsOf`・`gatesOf`・`opsState.linkAwaiting`・spec の文はこれを使う。今の `L`・`N` で変更が `published` になったときは、`s.link` が同じトランザクションでその変更の未承認の案を消す (`Tx.DeleteLinkProposal`)。
- `pr_number` の一意は表で持たない。閉じた変更の案は数えず、「閉じていない変更の未承認の案と、閉じていない変更の結び付きに、同じ番号は 1 つ」を書き込みのトランザクションの中で app が確かめる (3.2)。
- `web_approvals` の `link_pr` の行の `approval_id` は `link_proposals.approval_id` (今の承認の id と同じ作り方、`outbox.PrefixApproval`)。outbox の行は無い。
- store の driver は読んだ TEXT を termsafe に通す。`title`・`author` は GitHub から来た文字列で、見せるだけ (比べるのは番号・node id・ブランチ・oid)。
- store は sandbox から書ける (ADR 0100 の結果)。案の行は信用しない: 画面は GitHub を読み直して作り、案の値とは「同じ PR を指すか」を比べるだけにする (4.2)。

## 3. 案を作る (エージェント)

### 3.1 入口

MCP の `start_review` に `pr` を渡したときの道 (`app.Sync.StartTheirs` → `startTheirs`) で、読み (`readTheirs`) の後に `t.ViewerDidAuthor` なら:

- 書き手がエージェントのとき: `s.proposeLink(ctx, by, m, read)` へ (新、`internal/app/link_propose.go`)。fetch はしない。
- `user:tui` のとき (今の TUI の「ほかの人の PR」から番号で始める道): 今のまま `review.ErrOwnPR`。
- `theirs` の数の上限 (`MaxOpenTheirs`) は、自分の PR には当てない。今は読みの前に見ているので、読みの後の `theirs` の道へ移す。
- 登録のリポジトリでの読み・休み・エージェントの読みの回数 (1 時間 30 回、`sync_reviews` と分け合う) は今の `startTheirs` のまま。
- CLI には GitHub のトークンがないので、入口を作らない (質問 9)。

### 3.2 `proposeLink` の判定 (上から順に、最初の 1 つで断る)

読んだ値: `read.Snapshot` (番号・node id・state・head の oid・base)、`read.Theirs` (head のブランチ・head のリポジトリ・コミットの数・題・作者)。

| 条件 | 振る舞い |
|---|---|
| 読んだ値の形が違う (`NewLinkProposal` の確かめ: head・base は `ValidRef`、oid・node id・login の形。git に渡す前に確かめる) | 断る (何も書かない) |
| head のリポジトリが空か、登録の `owner/name` と違う (`EqualFold`。fork、fork が消えた PR) | 断る `ErrLinkFork`「fork からの PR は取り込めません」 |
| コミットが `MaxPRCommits` (1,000) を超える | 断る `review.ErrPRTooLarge` |
| head と base が同じ | 断る `ErrLinkSameBranch` |
| 手元に head のブランチが無い (`git.CheckBranch`・`BranchOID`) | 断る `MineStartError{MineNoBranch}` (今の `N` と同じ文、質問 3) |
| 閉じていない変更がこの PR に結ばれている | その変更が同じ head の自分の変更で署名が合うなら、何もせずその変更を返す。違えば断る `ErrLinkedElswhere` |
| 閉じていない変更の未承認の案がこの PR を指す | 同じ変更なら次の行へ進み、同じ head の変更として確かめ直す (base が PR と同じなら、その案の head の oid と題だけ読みの値に更新して返す。GitHub で base が変わっていれば `ErrLinkBaseDiffers` で断る: 古い base の案を返すと承認の画面で必ず止まるため)。違う変更なら断る `ErrLinkProposedElsewhere` |
| 同じ head の閉じていない変更がある (質問 4) | `open` の自分の変更で base が PR と同じ: 案を付ける (下)。base が違えば断る `ErrLinkBaseDiffers`「変更の base は develop、PR の base は main です」。ほかの PR を指す未承認の案があれば断る `ErrLinkProposedElsewhere`。`published` (署名が合う・合わない): 断る `ErrLinkHeadLinked`「この head は PR に結ばれています。結び直すのは TUI の L です」 |
| 無い | 変更を作り、案を付ける (下) |

- 変更を作るのは今の `start_review {head, base}` と同じ組み立て (`prepareStart`・`insertStart`、書き手はエージェント、題は PR の題を `ValidateTitle` に通し、だめなら `PR #N`)。案の行と同じトランザクションで書く。`prepareStart` の `inputErr("head"/"base")` と `ErrNoCommits` は、案の道では `pr` の引数のエラーに包み直す (`ErrLinkCannotStart`「PR #42 の head fix-cache から変更を作れません: …」)。
- 書き込みのトランザクションの中で、`repo_meta` が登録と同じか・上の表の「結ばれている」「案がある」「同じ head の閉じていない変更」をもう一度確かめる (読みとの間にほかの書き込みや同時の呼び出しがありうる。同時に 2 回呼ばれて 2 回目が `ExistsError` になったときは、表の「同じ head」の行として扱い直す)。
- `review.NewLinkProposal` (新、`internal/domain/review/link.go`) が値の形 (番号の範囲・node id・ブランチは `ValidRef` の形・oid は 40 か 64 の 16 進・作者は login の形・題は `MaxPRTitle` で切る) を確かめる。表の 1 行目で、git に渡す前に呼ぶ。
- 返すのは `ChangeResult` (design-ui.md 4 章: `link_proposal` と `next_action`)。

### 3.3 案がある変更でできること (質問 2 の A)

| 操作 | 振る舞い |
|---|---|
| `get_review`・`get_diff`・`list_threads`・ローカルのコメント・返信・`request_review`・`update_description` (PR を出す前の題と本文) | 今の `open` の変更のまま |
| `sync_reviews` | 断る `ErrLinkAwaiting`「取り込みの承認待ちです。TUI の L か yugao web で承認してください」。GitHub に問い合わせず、回数に数えない |
| GitHub のスレッドへの `draft_reply` | スレッドがまだ無い (今のまま「GitHub のスレッドではありません」) |
| PR を出す画面 `publish_pr` (TUI の `P`・Web・`approval show`・`approval list`) | 開かない。わけは `ErrLinkAwaiting` |
| 閉じる (`X`) | 今のまま。案は閉じた変更とともに残り、数えない |

- `canApprove` (`internal/app/publish.go`) は純粋な関数のまま、`opsState` に `linkAwaiting bool` を足して判定する。`readOps` が案の表を同じトランザクションで読んで埋め、`approval list` の `candidateOps` は store の `ApprovalCandidates` の新しい列から埋める (`gatesOf` を共有するため)。
- `sync_reviews` の判定は `Sync.syncPR` の入口 (署名を確かめる前): `open` で未承認の案があれば `ErrLinkAwaiting`。

## 4. 確認の画面 `link_pr`

### 4.1 GitHub の読み

新しい問い合わせ `github.Client.PullRequestForLink(ctx, owner, name, number) (LinkPull, error)` (`internal/github/link.go`)。query 1 回:

```graphql
query LinkPR($o: String!, $n: String!, $num: Int!) {
  viewer { id login }
  rateLimit { remaining resetAt cost }
  repository(owner: $o, name: $n) {
    nameWithOwner
    pullRequest(number: $num) {
      id number state title headRefName baseRefName headRefOid
      isCrossRepository viewerDidAuthor author { login }
      commits { totalCount }
    }
  }
}
```

- 値はすべて形を確かめる (`PullRequestHead` と同じ: node id・ブランチ・oid・login の形、題は 256 文字で切って termsafe)。PR が無いときは `*APIError`。
- `internal/ghsync` の adapter が `review.LinkRead` (新) に写す。`app` のポート `PRReader` (`internal/app/sync.go`) に `ReadLinkPR(ctx, owner, name, number) (review.LinkRead, review.GitHubRate, error)` を足す。上限の休み (`paused`) は今の `readTheirs` と同じに扱う。

### 4.2 開く (`app.Sync.PrepareLink(ctx, by, changeRef) (readmodel.LinkPreview, error)`)

書き手は `actor.OpApproveLink` (user だけ、5.1)。store を読む段 (純粋な関数 `linkGate`、`approval_gate.go`) と GitHub を読む段の 2 つ。開かないときは `LinkBlockedError{Reasons}` で、わけを全部並べる (`whyNot` が展開する)。

**読む先** (GitHub を読む前): `repo_meta` の `owner/name` が、`user:web` で範囲 (`WithScope`) があればその範囲と、無ければ登録のリポジトリ (`Sync.WithRegisteredRepo`。TUI と web の `Sync` にも配線する) と同じときだけ読む。登録が無いときは `ErrLinkUnregistered`、違うときは `LinkBlockedError` (このリポジトリは案の PR のリポジトリと違います) で開かない。`repo_meta` と案の行は sandbox から書けるので、それだけで読む先を決めない。下の「登録」は、この確かめた `owner/name` を指す。

store の段 (`approval show` と `approval list` も同じ判定):

- 変更に生きている案がある (無ければ `ErrNoLinkProposal`)
- `repo_meta` の `owner/name` が案の `repo` と同じ (大文字小文字を問わない)
- 終わっていない送り出しが無い (`unfinishedOps`)
- 案の head・base が変更の head・base と同じ

GitHub の段 (`ReadLinkPR` の値):

| 条件 | わけ |
|---|---|
| state が `OPEN` でない | `ErrPRClosed` |
| `isCrossRepository` か `nameWithOwner` が登録と違う | `ErrLinkFork` |
| `viewerDidAuthor` が偽 (作者が自分でない) | `ErrLinkNotYours`「PR の作者があなたではありません」 |
| node id・head・base のどれかが案と違う | `ErrLinkPRChanged`「PR が案のときと違います。エージェントに start_review をやり直してもらってください」 |
| コミットが 1,000 を超える | `review.ErrPRTooLarge` |
| 手元に head のブランチが無い | `MineNoBranch` の文 |
| ほかの閉じていない変更がこの PR に結ばれている | `ErrLinkedElswhere` |

- Issue の受け入れ条件の「head が変わっていれば承認できない」は、head のブランチが違う (上の表) か、画面を開いた後に oid が変わった (4.3 の指紋) ときと読む。
- head の oid が案のときと違うだけなら開く。画面に「案の後に push されています (案 abc1234 → 今 def5678)」の注記を出す (決めること 1)。
- 返す `LinkPreview` (`internal/readmodel/link.go`、新): 変更の id・リポジトリ・番号・node id・題 (`termsafe.Text`)・head・base・head の oid・案のときの oid・作者の login・viewer の login と id・案の書き手と時刻・注記・指紋 (4.3)。

### 4.3 指紋 (質問 5)

`review.LinkFingerprint(LinkSeen) string` (`internal/domain/review/link.go`): 次の JSON の SHA-256 (16 進、64 文字)。

```
["yugao-link-pr/v1", <repo の小文字>, <番号>, <node id>, <head>, <base>, <head の oid>,
 <viewerDidAuthor (真偽)>, <viewer の id>, <変更の id>]
```

- 値は GitHub の読みと store の変更から作る (案の値ではない)。案の行を書き換えても、指紋は人が見た GitHub の値のまま。
- viewer の id を含むので、トークンの持ち主が変わると承認できない。

## 5. 承認

### 5.1 書き手 (ADR 0101 の表、`internal/domain/actor/actor.go`)

| Op | user:tui | user:web | agent:* |
|---|---|---|---|
| `propose_link` (新、案を置く) | × | × | ○ |
| `approve_link` (新、画面を開く・承認・案を捨てる) | ○ | ○ (本人確認つきの承認と、その画面を作る読みだけ) | × |
| `link_pr` (今の `L`・`N`・横断の始め) | ○ | × | × |

- `approve_link` を `webOps` に足す。`link_pr` は足さない (Web は今の `FindLink`・`LinkPR`・`StartFromPR`・`StartMine` を呼べないまま)。
- 案を捨てる (`DiscardLinkProposal`) は `user:tui` だけ (ADR 0112 の 2: 捨てるのは TUI)。中で `by != actor.UserTUI` を断る。
- 両方とも `mineOnly` に入れる (ほかの人の PR の変更では `ErrTheirs`)。

### 5.2 共通の核 (`app.Sync.approveLink(ctx, by, pv, want string, record func(Tx, approvalID string, at time.Time) error) error`)

`want` は比べる指紋 (TUI は `pv.Fingerprint`、Web は challenge の値)。核は結ぶだけで、取り込みはしない。

1. 読む先を 4.2 のとおり確かめ、`ReadLinkPR` で読み直し、4.2 の GitHub の段をもう一度確かめ、指紋を作り直す。`want` と違えば `ErrChanged` (何も書かない)。
2. 署名する `review.OpenPR` (番号・node id・head・base・題) は、1 の GitHub の読み (指紋と同じ値) から作る。案の行の値からは作らない。
3. 書き込みのトランザクションで: 変更・案・`repo_meta` を読み直し、変更の id・head・base と `repo_meta` が指紋の値と同じこと、生きている案があり、その番号・node id・head・base が指紋の値と同じこと (違えば `ErrChanged`)、閉じていない変更の結び付きを確かめ、今の `s.link(tx, c, m, pr)` (署名して `SetPRLink`、`published` に) を呼ぶ。案の行に承認の id・書き手・時刻・指紋を書く (`Tx.ApproveLinkProposal`)。`record` があれば同じトランザクションで呼ぶ。

取り込み (`syncPR`) は核の外で呼ぶ (5.3・5.4)。取り込みが失敗しても結び付きは残る。

### 5.3 TUI (`app.Sync.ApproveLink(ctx, by, pv) (readmodel.SyncResult, error)`)

- `by` は `user:tui` だけ (Web は 5.4 の口から)。核を `record` なしで呼び、結べたら `syncPR` で取り込む (今の `LinkPR` と同じ)。取り込みのエラーは結べた後のものとして返す (TUI は今の `L` の後と同じに出す)。

### 5.4 Web (`Publish.ApprovalDigests`・`ApproveVerified` の `readmodel.LinkPreview`)

- `opOf` は `OpApproveLink`。`planOf` (outbox の計画) には入れず、`ApprovalDigests` と `ApproveVerified` の先頭で `LinkPreview` を分けて `p.sync` に渡す (`p.sync` が nil なら画面を開かない)。
- `ApprovalDigests`: store の段を確かめ、`ChallengeItem{Change, Kind: "link_pr", Fingerprint: pv.Fingerprint}` を返す (GitHub は画面を作るときに読んだ。読み直さない)。`screenKinds` に `link_pr` を足す。
- `ApproveVerified`: 今と同じ順で、本人確認の結果・challenge・自分の部分・`repo_meta` の範囲を確かめ、`proof.take(scope, change, "link_pr")` の指紋を核の 1 の比べに使う (`pv.Fingerprint` ではなく challenge の値と比べる)。`record` で `web_approvals` に `kind = 'link_pr'`・`fingerprint`・`approval_id` (案の承認の id)・今と同じ本人確認の値と `challenge_input` を書く。返す outbox の操作は空。
- 承認の後の取り込みは、webui が `ApproveVerified` の成功の後に、新しい口 `Publish.SyncLinked(ctx, user:web, change) (readmodel.SyncResult, error)` (中で `p.sync.syncPR`、`OpSync` は `webOps` にある。承認済みの案があり `published` の変更だけを受け、ほかは断る: Web の同期は承認とその準備だけ) を呼ぶ。webui の `Publisher` interface に足す。失敗しても承認は済んだものとして出し、その画面に「結びました。取り込みに失敗しました: …」を出す。
- webui の `repoOf(preview)` (`internal/webui/approve.go`) に `LinkPreview` の分岐 (`pv.Repo`) を足す。無いと `begin` で画面が外れる。

### 5.5 記録 (`approval show` の `recorded`)

- 変更の最後の承認が案の承認 (案の `approved_at` が outbox の最後の承認より後) なら、`recorded` は `kind: "link_pr"`・`approved_by`・`approved_at`・`fingerprint` (案の行の値)・`ops: []`。版 1 では今のまま outbox の最後の承認を出す。
- 今の `L`・`N` (案なし) は記録を残さない (今のまま)。

## 6. 上限と信用しないもの (セキュリティ)

- **エージェントは結べない**: 署名を書く `s.link` を呼ぶのは `LinkPR`・`startFromPR`・`approveLink` だけ (`internal/archtest` に表を足す)。`approveLink` は `OpApproveLink` を確かめ、表でエージェントを断る。MCP・CLI の面 (`AgentSync`) に `PrepareLink`・`ApproveLink`・`DiscardLinkProposal` を出さない (`agentface_test.go`)。
- **読む先 (エージェント)**: エージェントの読みは登録の `owner/name` だけ (今の `startTheirs`)。案の行の `repo` から読む先を決めない。
- **案の行は信用しない**: 2 章の最後。案を DB で書き換えても、画面は GitHub の値で作り、番号・node id・head・base が案と GitHub と変更の 3 つで同じときだけ開く。DB に直に足した結び付き (署名なし) は今と同じく使わない。
- **人が見たものだけを承認**: 指紋に head の oid と viewer の id を含め、開くときと承認の直前の読みで比べる (Web は challenge の指紋と)。署名する PR は承認の直前の GitHub の読みから作り、トランザクションの中で案の行を書き換えられても、指紋と違えば結ばない (5.2)。
- **読む先**: 承認の画面の読みは、範囲か登録のリポジトリと `repo_meta` が同じときだけ (4.2)。Web が一覧を作るたびに読むので、sandbox が書いた `repo_meta` で読む先を変えさせない。
- **GitHub の文字列**: 題と作者は termsafe を通し、題は 256 文字、作者は login の形。エラーの文に出す値も termsafe (`Visible`)。
- **大きさ**: 読みは query 1 回、コミットは数だけを読む。案は変更ごとに 1 行、エージェントの読みの回数の上限で増え方が決まる。
- **refs**: 承認の前も後も、エージェントの入口から refs を書かない。ブランチを動かすのは人 (質問 3)。
- **トークン**: 今の `github.Client` (api.github.com だけ) を使う。

## 7. ADR 0117 (質問 7)

`docs/design/adr/0117-agent-proposed-pr-link.md` (新)。「関係」に ADR 0101・0108・0112 を書き、それぞれの「状態」に「一部を 0117 で改めた」を足す。

- 決めたこと: (1) エージェントは自分の PR の取り込みの案を置ける。結び付きへの署名は人の承認だけ (5.1 の表で ADR 0101 の表に 2 行足す)。(2) ADR 0112 の表の「取り込み」を「本人確認つきの `link_pr` の承認だけ ○」に。今の `L`・`N` は TUI だけのまま。(3) ADR 0108 の 7 は変えない: 案の間は GitHub を読む取り込みをしない。エージェントの最初の読みは、ほかの人の PR を始めるときと同じ扱い。
- 理由: 承認の場所を 1 つにする。読む先を人が承認した結び付きだけにする守りを崩さない。
- 結果: 承認の記録の種類が 2 つになる (outbox・`link_pr`)。#168 の ADR 0116 (Web の選び) も ADR 0112 の表の別の行を改める。

## 8. ほかの設計との関係と順番

| 相手 | 前提 | ぶつかるところ |
|---|---|---|
| pr-edit (#166、取り込み済み) | 版 2、マイグレーション 13 | 版 2 はまだリリースしていない (v0.5.0 は版 1)。`link_pr` を版 2 に足す (質問 8)。`gatesOf`・`kindsOf` に行を足す |
| #168 (`review-proposal-web-picks`) | マイグレーション 15、ADR 0116 | 14 が先。後半 (Web の選び) の `WebPicks` は `link_pr` の画面に選びを持たない (選べる値が無い) |
| mcp-repos | `start_review` の `repo` | 許したほかのリポジトリでの `start_review {pr}` も同じ道 (登録の `owner/name` がその repo の)。先に入った方に合わせる |

## 9. 段

| 段 | 中身 | ブランチ |
|---|---|---|
| a | マイグレーション 14・ドメイン (`LinkProposal`・`LinkRead`・指紋・エラー)・actor の Op・store・GitHub の読み (`PullRequestForLink`・fakegithub・ghsync) | `fix-169-a` |
| b | エージェントの案 (`proposeLink`)・案がある間の断り (`sync_reviews`・`publish_pr`)・読む出力 (`get_review`・`approval show`・`approval list` の版 2) | `fix-169-b` |
| c | 画面と承認の核 (`PrepareLink`・`approveLink`・`ApproveLink`・`DiscardLinkProposal`)・TUI の `L` の画面 | `fix-169-c` |
| d | Web の `link_pr` (`ApprovalDigests`・`ApproveVerified`・記録)・`recorded`・文書・ADR 0117・偽の GitHub を通す受け入れ | `fix-169-d` |

段 a〜d はどれも store・承認・セキュリティにまたがるので、tester と reviewer の両方を呼ぶ。

## 10. 決めること (Issue で決まっていないもの)

決めたこと (2026-12-15 ユーザー): 1:A・2:A。

1. **案の後に head が push されたとき**: A: 画面は開き、注記を出す。承認できるのは画面を開いた時の oid のまま (推奨。人が自分の端末で push しただけで、エージェントにやり直させずに済む)。B: 案の oid と違えば開かない (エージェントが `start_review` をやり直す)。
2. **番**: A: 番を問わず `link_pr` を開く (推奨。何も送らず、コードに触れない。エージェントが始めた変更は番がエージェントのことが多い)。B: ユーザーの番だけ。
