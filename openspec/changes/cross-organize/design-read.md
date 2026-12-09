# 設計 (読み方と始める流れ): 自分の PR とチームを、今の問い合わせの中で読む

design.md の 4・5・6 章のための、自分の PR から始める流れ (8 章)、GitHub の読み方・上限・信用できない入力。今の読み方は #15 の design 6 章と `internal/github/others.go`・`internal/ghsync/others.go` (`Importer.OthersPRs`)。

## 1. 問い合わせの回数を増やさない

今の 1 回の読み (開いたとき・`g`・5 分ごと。60 秒以内はくり返さない。`status --reviews`・`get_status` は `others-read.json` の 60 秒と、エージェントの 1 時間 30 回):

| 問い合わせ | 回数 | 中身 |
|---|---|---|
| `OthersPRs` (リポジトリの一覧) | 登録 10 個ごとに 1 回 | 各リポジトリの開いた PR の新しい 30 件と、その依頼 10 件 |
| `OthersSearch` | owner ごとに 1 回 | 検索 `direct` と `any` |
| `Viewer` | プロセスで 1 回 | viewer の login |

この変更は、**同じ問い合わせに項目を足すだけ**で、回数は変えない。

| 足すもの | どこに | 使い道 |
|---|---|---|
| `headRefName baseRefName isCrossRepository` | 両方の PR の項目 (`pullFields`) | #109 の行の head・base と fork の見分け |
| 検索 `mine` (`is:pr is:open author:@me user:<owner> sort:updated-desc`, first: 100) | `OthersSearch` | #109 の、一覧の 30 件の外の自分の PR |
| `reviewRequests(first: 10)` の Team | `OthersSearch` の `any` の PR だけ | #111 の、一覧の 30 件の外の PR のチーム |
| `org: organization(login: $owner) { teams(first: 100, userLogins: [$viewer]) { nodes { combinedSlug } } }` | `OthersSearch` | #111 の、viewer の入っているチーム |

- GitHub の点数 (`rateLimit.cost`) は増える。見積もり: `any` に依頼 10 件を足して 1 回あたり +10 点ほど、`mine`・`org` で +2 点ほど。リポジトリの一覧 (10 個 × 30 件 × 10 件) はもとから 30 点ほど。1 時間 12 回 (5 分ごと) と `g` でも、5,000 点のうち数百点。今の「残りが 2 割を切ったら読まない」「上限で休む」はそのまま効く。
- `OthersSearch` に変数 `$owner`・`$viewer` を新しく宣言する (`org` のため)。`$viewer` は今の `Viewer` の結果。検索の文字列は今のとおり、`ValidLogin` で確かめた owner を値に連結して変数 `$direct`・`$any`・`$mine` で渡す (問い合わせの文には埋めない)。依頼を読む fragment は `any` の検索だけに別に作り、`direct`・`mine` は今の `pr` の fragment のまま。
- `org` が断られたときの読み直し (4 章の 4) は、同じ 1 回の読みの中で行い、エージェントの GitHub の読み (1 時間 30 回) と 60 秒の間隔には 1 回と数える。

## 2. 自分の PR (#109)

### 2.1 集め方 (`ghsync`)

1. リポジトリの一覧の PR のうち、作者が viewer のもの (今は捨てている) を `mine` に集める。
2. 検索 `mine` の PR のうち、`repository.nameWithOwner` が登録のもの (大文字小文字を問わない) を足す。番号が同じなら一覧のほうを使う。
3. `isCrossRepository` が真のもの (fork から) は行にせず、リポジトリごとの数 (`MineFork`) にだけ数える。
4. `headRefName`・`baseRefName` は `github.ValidRef` に合わなければその PR を捨てる (始められないため)。`head == base` も捨てる (`StartCandidates` と同じ)。
5. 上限: 1 回の読みで 100 件 (`maxMine`)。超えたときと、検索の `issueCount` が 100 を超えたとき (登録していないリポジトリの PR も数えられるので数は出さない) は `MinePartial` を立て、「一部だけ出しています」と出す。
6. 検索 `mine` が失敗したら、一覧から拾えた分だけを出し、`MineNote` (「一部の自分の PR を読めませんでした」) を付ける。ほかの検索とは別に扱い、`direct`・`any` の結果は変えない。

結果は `review.OthersRead` に `Mine []MinePR`・`MineFork map[repo]int`・`MineMore`・`MineErr` を足して返す。保存しない。

### 2.2 結ばれているか (`store`・`app`)

- 同じ `owner/name` を 2 つの名前で登録したとき (クローンが 2 つ) は、その名前すべての `Linked` の和で決める (片方で結んだ PR を「まだ」と出さない)。どれかの store が読めなければ「確かめられない」。
- `store.ReadOnly.CrossSummary` の同じ読み取りのトランザクションで、`SELECT DISTINCT pr_number FROM changes WHERE state != 'closed' AND pr_number > 0 LIMIT 1000` を足し、`readmodel.CrossRepo.Linked map[int]bool` (`json:"-"`) に入れる。今の `Theirs` と同じ置き方。値は 1〜2^31-1 だけを使う。1000 を超えたら `LinkedFull` を立て、そのリポジトリの自分の PR は「確かめられない」に数える (結ばれた PR を「まだ」と出さないため)。
- 決まりは `StartCandidates` と同じ (閉じた変更は結ばれていないとみなす)。
- 合わせるのは `readmodel.UnlinkedMine(others, repos)`: 状態が `ok` で `Linked` にないもの、`nodata` のもの全部を行に、ほかの状態は数 (`MineNotes`) にする。TUI・`status`・`get_status` はこの 1 つの関数を使う。
- `get_status` (リポジトリの中) は、そのリポジトリの store の同じ読みから `Linked` を作る。

### 2.3 PR 予定との重なり

`readmodel.UnlinkedMine` の後に、同じリポジトリの PR 予定の行のブランチが自分の PR の head と同じなら、PR 予定から外して自分の PR の行の `worktree` に入れる。PR 予定を読んでいない (`--planned` なし) ときは何もしない。

## 3. viewer の login

`review.OthersRead.Viewer` (ghsync が持っている login) を `readmodel.Others.Viewer` に写す。`ValidLogin` に合うものだけ。TUI の `/@<login>` を「自分」とみなすのと、JSON の `reviews.viewer` に使う。

## 4. 入っているチーム (#111)

1. `OthersSearch` の `org` が読めたら、その owner の viewer のチームの `combinedSlug` (今の `teamSlug` の正規表現に合うものだけ、100 件まで) を集める。
2. `org` が null で、エラーの種類が `NOT_FOUND` (owner が個人) なら、その owner には「チームなし・分かった」とする (個人のリポジトリにチームの依頼はない)。
3. path つきの `INSUFFICIENT_SCOPES`・`FORBIDDEN` などで `org` だけ読めなければ、その owner は「分からない」。チームの一覧が空なのに、その owner の PR にチームへの依頼があるとき (fine-grained のトークンで空が返る、など) も「分からない」。
4. `read:org` がないと、GitHub は data を null にして問い合わせ全体を断ることが多い (`c.Query` が `*APIError` を返す形と、`errors` に path のない形の両方がある)。このどちらかで、型が `INSUFFICIENT_SCOPES` か `FORBIDDEN` のときだけ、`org` を外した今の問い合わせで同じ読みの中で 1 度だけ読み直す。5xx・時間切れ・401・上限では読み直さない (今のまま失敗)。読み直したら、その owner を「分からない」とし、次の読みから `org` を付けない期間を覚える。覚え方は入り口で違う:
   - TUI (`app.Cross`): 今の間隔と同じくメモリにだけ持ち、そのプロセスの間は付けない。`g` のときは付けて試す (`gh auth refresh -s read:org` のあとすぐ効かせるため)。`others-read.json` には触らない。
   - CLI・MCP (`app.Status`): 呼ぶたびに新しいプロセスなので、`others-read.json` (`approvalkey.OthersGate`) に入り口ごとの「`org` を断られた時刻」だけを書き (owner・login・チームは書かない)、24 時間は付けない。ファイルを確かめられない・書けないときは今のとおり `unavailable`。
   - 層: ghsync は approvalkey を import しない。app が `OthersPRs` に「`org` を付けるか」を渡し、結果の「`org` を断られた」を受け取って、gate に書く (CLI・MCP だけ)。wire は今のまま `Status` にだけ gate を渡す。
   偽の GitHub で 3 つの形 (path つき・path なし・data が null の全体の断り) を試す。
5. 各 PR の `ViewerTeams` = 依頼されたチーム (一覧の依頼、なければ `any` の依頼) のうち、viewer のチームにあるもの。`TeamsKnown` はその owner が「分かった」か。

`ReviewPR` (JSON) には `viewer_teams` (分かったときだけ。最大 10)、`reviews.viewer_teams_known` (読んだ owner のすべてが分かったときだけ真) を足す。

## 5. 層

- `github`: 項目と検索と `org` を足す。値は GitHub のまま返す。
- `ghsync`: 形を確かめる (`ValidLogin`・`teamSlug`・`ValidRef`・番号の範囲・題の termsafe と 256 文字)。
- `store`: `Linked` の 1 文を足すだけ。マイグレーションなし。
- `readmodel`: `MinePR`・`UnlinkedMine`・`FilterCross`・`Others.Viewer`・`ViewerTeams`。
- `app`: `Status` が `UnlinkedMine` と `FilterCross` を呼ぶ。`Cross` は今のまま `Others` を渡す。
- import の向きは変えない (`archtest` の表は変えない)。

## 6. 上限と信用できない入力

- **GitHub から来た文字列**: 題は今の `otherOf` と同じく termsafe・`Visible`・空白の詰め・256 文字。login は `ValidLogin` に合わなければ `?`。チームは `teamSlug` に合わなければ `?` (小見出しにはしない)。ブランチは `ValidRef` と `termsafe.Visible` で、合わなければ PR を捨てる。どれも段の id・行の `key()` に入るが、`\x00` は形の決まりで入らない。表示は今の `fit`・`cut` を通す。
- **応答のリポジトリ**: 検索の PR は、登録の `owner/name` と違えば捨てる (今のまま)。`mine` も同じ。
- **数**: 自分の PR 100 件、チームの小見出しは 1 つの読みで 50 個まで (超えたら「どのチームか分かりません」にまとめる)。viewer のチーム 100 件。JSON は今の `MaxReviewPRs`・`MaxReviewsJSON` の中に `mine` も数える。
- **store**: `Linked` は sandbox が書き換えうる。書き換えられて「結ばれている」と出ても、行が隠れるだけ。「結ばれていない」と出ても、始めるときに `StartCandidates` が store を読み直して確かめる。
- **始める流れ**: 横断の画面で読んだ head・base は確かめの画面に出すだけで、始めるときは GitHub を読み直した値を使い、違えば始めない (design.md 4.2)。読む先は登録の `owner/name` で、`.git/config` の remote ではない。結果のリポジトリが登録と違えば始めない。
- **CLI・MCP の引数**: `--repo` は登録の名前 (100 文字まで、`termsafe.Visible` で変わらない) と同じでなければ「登録にないリポジトリです」で止める。`--author`・`author` は `@me` か `ValidLogin` に合うもの (39 文字まで) だけで、ほかは止める (MCP は引数のエラー)。どちらも GitHub に送らない (読んだあとに絞るだけ)。
- **利用者の入力**: `/@…` は今の絞り込みの入力 (100 文字・termsafe) のまま。
- **トークン**: 送り先は今のまま api.github.com だけ。

## 7. テスト (偽の GitHub)

1. 問い合わせの回数: 登録 25 個・owner 1 つで、届く query がリポジトリ 3 回・検索 1 回のまま (今のシナリオ)。`mine`・`org`・項目は検索の 1 回の中。
2. `org` が `NOT_FOUND` (path つき)・`INSUFFICIENT_SCOPES` (path つき)・path なしの全体のエラー・data が null の全体の断り・5xx の 5 つで、チームの分けと読み直し (読み直すのは全体の断りの 2 つだけ、1 度だけ) と `others-read.json` が 4 章のとおり。続けて `status --reviews` を 2 回 (61 秒あけて) 動かすと 2 回目は `org` を付けない。TUI は 5 分ごとの読みでは付けず、`g` では付け、`others-read.json` がシンボリックリンクでもほかの人の PR を読む。
3. 自分の PR: 一覧の 30 件の外 (検索だけ)、fork、`head == base`、制御文字のブランチ、閉じた変更に結ばれた PR、`Linked` 1001 件の store、同じ `owner/name` の 2 つの登録の片方で結んだ PR。
4. 題・login・チームに制御文字・向きを変える文字を入れても、画面と JSON に出ない。

## 8. 自分の PR の行から始める (design.md 4.2)

```
 yugao の PR #98「Add cross view docs」のレビューを始めますか

   head  docs-98
   base  main
   題    Add cross view docs (PR の題)

 yugao に yugao のデータを作ります (.git/yugao)        ← データなしのときだけ

 GitHub で PR を読み直してから始め、取り込みます。GitHub には書きません。
 ──
 y で始めて yugao の画面に入る ・ n やめる
```

1. 確かめの画面は PR 予定 (`planAsk`) と同じ作り。版の古い store では出さず「先に enter で移してください」。
2. `y` で、変更の行と同じ組み立てでそのリポジトリの画面に入る (`enterReq{mine: n, head, base, expect, create}`)。`create` のときは、PR 予定と同じく git で始められることを確かめてから store を作るが、base は既定のブランチでなく PR の base を使う (`app.CheckStart` に base を渡せるようにする)。
3. 入ったあと、リポジトリの画面が `L` と同じ `FindOpenPRs(owner, name, head, base)` で GitHub を 1 回読む (`N` の `StartCandidates` は新しい 50 件しか見ないため、開いた PR の多いリポジトリで始められなくなる)。`owner/name` は store の `repo_meta`、なければ git の remote で、登録の `owner/name` と違えば始めない。
4. 読んだ中に同じ番号があり、viewer のもので fork からでなく、store の閉じていない変更に結ばれていなければ (`StartCandidates` と同じ確かめを 1 つの PR に)、もう聞かずに `StartFromPR` (書き手 `user:tui`) で始めて概要を開く。
5. 始めないときのわけ (リポジトリの一覧に出す):
   - 読み直しに無い・閉じた: 「PR #98 は開いていません」
   - head か base が違う: 「PR #98 が変わりました。N で選び直してください」
   - もう結ばれている: 「PR #98 はもう yugao の変更に結ばれています」(その変更があれば概要を開く)
   - 手元に head のブランチが無い (別の PC で出した・消した): 「手元に docs-98 のブランチがありません (git fetch と git switch docs-98 のあとで始めてください)」。`StartFromPR` の `checkBranches` のエラーを型で見分ける。
   - base との merge-base が無い: 今の `StartFromPR` のわけのまま。
6. 取り込み中・送り出し中の扱い、戻り方は、今の変更の行の `enter` と同じ。GitHub には書かない。
