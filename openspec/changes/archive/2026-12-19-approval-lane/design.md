# 設計: 承認待ちを、依頼のときに付けたレーン (lane) で絞って開く (Issue #221)

この文書は、asagao とのそろえ方・レーンの形・付ける道・store・読む道・守り・段階・受け入れ条件を書く。画面 (TUI・外から開く・web) は design-ui.md、`--name` を `--lane` に置き換える話は design-rename.md。

## 0. asagao とそろえたもの・違えたもの

### 0.1 そろえたもの (asagao #303、`openspec/changes/approval-name/`)

| 項目 | 決め |
|---|---|
| 呼び名 | `lane` (画面は「レーン」/「Lane」)。TUI の名前も `--lane` にし、別名を残さない |
| 形 | `^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`。大文字と小文字は別、正規化しない (前後の空白も断る)。空は「レーンなし」 |
| 合わない値 | 切らず・直さずに断る。入る所すべてで確かめ、store から読むときだけ「レーンなし」に読む |
| 既定 | MCP の起動 `yugao mcp --lane <レーン>` (無ければ環境変数 `YUGAO_LANE`) |
| 1 回ごとの上書き | 承認待ちにしうる道具の引数 `lane` |
| CLI | 全体のフラグ `--lane` (無ければ `YUGAO_LANE`)。フラグが勝つ |
| 目印だけ | 承認できるか・送る中身・指紋・署名・組のまとめての承認・単独の承認の止め方に効かない |
| 絞りの見せ方 | レーンを付けた TUI・`/l/<レーン>` の web は、そのレーンで絞って始まる。「2/5 件 ・ ほかに 3 件」。TUI はキー 1 つで外せ、web は「全部を見る」で外す (TUI のキーは 0.2) |
| レーンの無い承認 | 絞っていないときだけ出る (絞っているときは「ほかに N 件」に数える) |
| 外から開く | `tui open --approvals [--approvals-lane]`・`open_in_tui` の `approvals`・`approvals_lane`・`web open --lane` (`/l/<レーン>`) |
| `open_in_tui` との関係 | MCP の起動のレーンは、渡す TUI の選び方に使わない。`approvals` の絞りの既定にだけ使う |
| 出さない所 | 出来事 (`events`) |

### 0.2 違えたもの

| 項目 | asagao | yugao | わけ |
|---|---|---|---|
| どこに持つか | 承認の行 (`approvals.lane`) | 変更 (`changes.lane`) と組 (`approval_groups.lane`) | yugao の承認待ちは積んだ行ではなく、変更の状態から決まる画面 (2 章)。承認の行は人が承認したときに初めてできる |
| 決まる時 | 積んだときに決まり、変わらない | 変更: 承認待ちにする呼び出しのたびに、その呼び出しのレーン (空なら今のまま)。組: 作ったときに決まり、変わらない | 決めること 1。yugao の 1 回の「頼む」が asagao の 1 回の「積む」。頼み直すと新しいレーンになる |
| 組 | (組の中の件ごとに承認の行のレーン) | 組で待っている件は組のレーンで絞る | 決めること 2 |
| TUI の絞り | 承認の段の新しいキー `n` と選ぶ画面 | ダッシュボードの絞り込み (`/`・`f`・`F`) に 4 承認待ちだけの語 `lane:` を足す | yugao にはセクションごとの絞り込みがもうある。同じ上の行に出し、同じ `F` で外す |
| TUI のタブの数 | 状況の行はいつも全部の数 | 4 の絞りに `lane:` があるときタブを `4 承認待ち 2/5` にする | yugao のタブは絞った後の数の決まり。レーンだけは全部の数も並べ、1〜3 を見ている間も隠れた件に気づけるようにする |
| 選んだものを外す | TUI と web | web だけ | yugao の TUI の 4 承認待ちには複数の選びが無い (承認は確認の画面と組の画面で 1 つずつ) |
| `--approval <id>` が絞りで隠れるとき | 絞りをその件のレーンに変える | 変えない | yugao の `--approval` は変更の確認の画面を直に開き、一覧を通らない |
| 形の誤りの終了コード | 1 | 2 | yugao の CLI は形の誤りを 2 にしている (`tui open` と同じ) |
| CLI のフラグを意味の無いコマンドで | 黙って無視 (`asagao web` だけ断る) | 終了コード 2 で断る | 決めること 3 |
| 人が作った承認待ち | (無い。作るのはいつもエージェント) | 頼みごとの行と結果は絞らない。レーンを付けた TUI の人の操作は、変更のレーンが空ならその TUI のレーンを付ける | 決めること 4 |
| 読まないコマンドの `ASAGAO_LANE`/`YUGAO_LANE` の誤り | stderr に 1 行 | 黙って読まない | yugao では読まないコマンドは環境変数に触れない。誤りは読むコマンドで初めて出る |

## 1. 決めたこと

- 利用者の決定 (2026-12-19、リーダー経由): `yugao tui --name`・`yugao tui open --name`・外から開くときの `name` (MCP の `open_in_tui`・ソケットの名前 `n-<鍵>.sock`) は廃止して `lane` に置き換える。別名は残さない (asagao と同じ)。
- 利用者の決定 (2026-12-19): proposal.md の決めること 1 は案 A、2・3・4・6 は推しの案どおり (TUI の絞りは `lane:` の語)、5 は版を上げない (`v` は 1 のまま `name` を `lane` に置き換えるだけ)。
- そのほかは asagao の決まり (0.1) にそろえ、違えたところは 0.2。

## 2. 今の仕組み (調べたこと)

- **承認待ちは画面**。`approval list` の件は、変更の状態から決まる確認の画面 (`publish_pr`・`respond_pr`・`merge_pr`・`review_pr`・`edit_pr`・`link_pr`) で、`app.approvalItems` が store だけで判じる。件の `created_by` は変更を作った書き手。
- **承認待ちにする呼び出し** は `internal/app/events_write.go` の `approvalQueued` を通る 5 か所:

| 呼び出し (MCP / CLI) | app | 画面 |
|---|---|---|
| `request_review` / `review request` | `Review.RequestReview` | `publish_pr`・`respond_pr`・`merge_pr` (`turnApproval`) |
| `update_description` / `review describe` | `proposeEdit` | `edit_pr` |
| `propose_review` / `review propose` | `Review` の `ProposeReview` (`review_proposal.go`) | `review_pr` |
| `start_review` の `pr` (他人の PR) / (CLI は断る) | `Sync.startTheirs` | `review_pr` |
| `start_review` の `pr` (自分の PR) / (CLI は断る) | `Sync.proposeLink` | `link_pr` |

  ほかに、承認の組を作る `group_approvals` / `approval group` (`app/groups.go`、`InsertGroup`)。
- 人 (TUI・web) が変更を人の番にすることもある。そのときは書き手が `user:*` で、レーンは付かない。
- **CLI** にルートの persistent フラグは無い。`YUGAO_*` の環境変数は `YUGAO_LANG` などだけ。
- **TUI の `@`** はエージェントを起動せず、頼みごとの行 (`agent_requests`、書き手 `user:tui`) を store に書くだけ (エージェントは `wait_for_request`・`take_request` で受ける)。
- **TUI の 4 承認待ちの行** は `ReadOnly.CrossSummary` (`store/readonly.go`、列の確かめ `crossColumns`) の自分の変更・ほかの人の変更・頼みごと・組から `readmodel/dash.go` が作る。`ApprovalCandidates` (`approval list`) とは別の読み。
- **TUI** の名前は `readmodel.ValidTUIName` (`^[A-Za-z0-9._-]{1,64}$`) と `tuiopen` のソケット `n-<鍵>.sock`・`n-<鍵>.lock`。
- 最後のマイグレーションは 23 (`approval_groups`)。

## 3. レーンを付ける道

### 3.1 形 (`internal/domain/review/lane.go`)

- `type Lane string`、`ValidLane(s string) bool` (`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)、`ErrBadLane`。決まりはここ 1 か所。`readmodel.ValidTUIName` はこれを呼ぶ (名前を `ValidLane` に替える。design-rename.md)。
- **TUI の名前の形が狭まる**: 今まで通った `.x`・`-x`・`_x` は断る (終了コード 2)。名前は起動のたびに渡すもので、保存されたものはない。
- 最初の文字が英数字なので、`.`・`..` (ブラウザがパスとして畳む) と `-` (TUI の `lane:-`、design-ui.md 1.2) はレーンにならない。
- この形には制御文字・向きを変える文字・見えない文字・`/`・`%`・空白が入らない。

### 3.2 MCP

- **起動**: `yugao mcp --lane <レーン>`。無ければ `YUGAO_LANE` (空の値は無いのと同じ)。形が違えば起動を断る (終了コード 2、「--lane の形が違います: <値> (英数字で始まり、英数字と - _ . の 64 字まで)」。値は termsafe と 80 字)。`--read-only` でも受ける。
- **1 回ごと**: 次の道具の入力に `lane` (任意) を足す: `start_review`・`request_review`・`update_description`・`propose_review`・`group_approvals`。あれば起動のレーンより勝つ。形が違えば、承認待ちになるかどうかによらず引数のエラー (`InputError{Field: "lane"}`) にし、何も書かない。確かめは面を開く前、ほかの引数の確かめと同じ所。
- 入力の型は道具ごとの構造体なので、埋め込む `LaneArg` (`RepoArg` と同じ形) を作り、上の 5 つの入力の型にだけ入れる。読む道具には出ない。
- `list_approvals` の `lane` は絞り (5 章) で、起動のレーンを既定にしない (エージェントがほかのレーンの承認を見ても困らない。見えないと誤って二重に頼む)。
- `open_in_tui` の `lane` は TUI を選ぶもの (design-rename.md)。`approvals_lane` は絞り (design-ui.md 2.2)。
- 説明: `lane` の説明は「承認待ちに付ける目印 (英数字で始まる 64 字まで)。省くと yugao mcp --lane。利用者の TUI と web の絞りにだけ使い、承認には効かない。確かめていない目印」。MCP の instructions に 1 行。

### 3.3 CLI

- ルートに persistent フラグ `--lane <レーン>` を 1 つ置く。コマンドごとの意味:

| コマンド | `--lane` の意味 | `YUGAO_LANE` を読むか |
|---|---|---|
| `review request`・`review describe`・`review propose`・`approval group` | 承認待ちに付けるレーン | 読む (フラグが無いとき) |
| `mcp` | 起動のレーン (3.2) | 読む |
| `approval list` | 絞り (5 章) | 読まない |
| `yugao` (TUI)・`tui` | その TUI のレーン (design-rename.md) | 読まない |
| `tui open` | 渡す TUI を選ぶ (design-rename.md) | 読まない |
| `web open` | `/l/<レーン>` を開く (design-ui.md 3.2) | 読まない |
| ほか全部 (`web`・`status`・`review start`・`thread`・`events` など) | 無い。付けたら終了コード 2 (「--lane はこのコマンドでは使えません」) で、何もしない | 読まない |

- 意味のあるコマンドは cobra の annotation (`yugao.lane`) で印を付け、ルートの `PersistentPreRunE` が印の無いコマンドで `--lane` が `Changed` なら断る。`yugao web` は人の入り口なのでフラグを断る (asagao と同じ)。
- 形の誤り (フラグも環境変数も) は、読むコマンドでは何もせずに終了コード 2。環境変数を読まないコマンドは、環境変数の誤りに触れない (direnv で置いたフォルダでも TUI を開ける)。
- git のフック (`post-commit` など) からの CLI にはフラグが届かないので、文書では環境変数を勧める。

### 3.4 人が作った承認待ち (決めること 4)

- **頼みごとの行と結果の行は絞らない**: 4 承認待ちの頼みごと (`@` で人が作ったもの) の行と、その下の結果の行は、`lane:` の絞りによらずいつも出す。「見えている数 / 全部」と「ほかに N 件」は承認待ちの件と組だけを数える。
- **人の操作にその TUI のレーン**: レーンを付けた TUI は、承認待ちにしうるユースケースの呼び出し (ほかの人の PR のレビューを始める `StartTheirsOf`・書き換えの `E` の `proposeEdit` を通るものなど、`approvalQueued` に届くもの。人が番を取る `TakeBack` は `approvalQueued` を通らないので対象にせず、それでできる承認待ちは変更のレーンが空ならレーンなしのまま) に自分のレーンを渡す。`approvalQueued` は、書き手が人のときは変更のレーンが空のときだけ付ける (エージェントが付けたレーンは変えない)。レーンの無い TUI と web は空を渡す。

## 4. store

### 4.1 マイグレーション 24 (番号はリーダーが決める)

```sql
-- 24: 承認待ちのレーン (#221)。絞りと表示の目印だけ。指紋・署名・承認に入れない
ALTER TABLE changes ADD COLUMN lane TEXT NOT NULL DEFAULT ''
  CHECK (lane = '' OR (length(lane) BETWEEN 1 AND 64
         AND lane GLOB '[A-Za-z0-9]*' AND lane NOT GLOB '*[^A-Za-z0-9._-]*'));
ALTER TABLE approval_groups ADD COLUMN lane TEXT NOT NULL DEFAULT ''
  CHECK (lane = '' OR (length(lane) BETWEEN 1 AND 64
         AND lane GLOB '[A-Za-z0-9]*' AND lane NOT GLOB '*[^A-Za-z0-9._-]*'));
```

- 今までの変更と組は `''` (レーンなし)。あとからは付かない (変更は、次に承認待ちにする呼び出しが来たとき)。索引は足さない (一覧は 1 リポジトリ 200 件まで読み、絞るのは読んだ後)。
- 前の版の yugao はこの store を「新しい版」として断る (今のとおり)。

### 4.2 書く

- **変更**: `approvalQueued(tx, by, lane, now, id, kind)` (引数を 1 つ足す)。`lane != ""` のとき、書き手がエージェント (`agent:*`) なら `tx.SetChangeLane(id, lane)` (決めること 1 の案 A)、人なら変更のレーンが空のときだけ付ける (3.4)。空のレーンは何もしない。`start_review` の `pr` で、ほかの人の PR の変更がもうあるときは `approvalQueued` を通らずに今の変更を返す (`theirs.go`) ので、レーンも変わらない (承認待ちにし直していないため)。5 か所の呼び出しは、それぞれの公開の関数の引数 `lane review.Lane` から渡す。`proposeEdit` が案を消すだけ (空) のときは `approvalQueued` を呼ばないので、レーンも付かない。
- `SetChangeLane` は `UPDATE changes SET lane = ? WHERE id = ?` だけ。もう一度 `ValidLane` で確かめ、合わなければ `review.ErrBadLane` (Tx ごと何も書かない)。`UpdateChange` は `lane` を書かない (読んだ値を書き戻して他の書き込みと競らないよう、レーンを書くのは `SetChangeLane` だけ)。
- **組**: `group_approvals` の解いたレーン (引数 > 起動 > 空) を `review.Group.Lane` に入れ、`InsertGroup` が INSERT する (同じく確かめ直す)。組はあとから変えない。件の変更のレーンは変えない (決めること 2)。
- **指紋・署名に入れない**: `readmodel.ApprovalFingerprint`・`outbox.Fingerprint.Digest`・`app.GroupDigest`・`web_approvals` にレーンを入れない。レーンを変えても承認の中身は変わらない。
- **出来事に入れない**: `events` の表は今のまま。

### 4.3 読む

- `scanChange` (`store/review.go`) と `ReadOnly.ApprovalCandidates` (`readonly_approval.go`) と `approvalGroups` が `lane` を読み、`ValidLane` に合わなければ `""` (ストアを直に書き換えたもの。CHECK があっても、ファイルごと差し替えれば入る)。
- `review.Change.Lane`・`review.ApprovalCandidate.Lane`・`review.Group.Lane`。
- **TUI のダッシュボードの読み**: `ReadOnly.CrossSummary` (`readonly.go`) の自分の変更・ほかの人の変更・頼みごと・組の SELECT と `crossColumns` に `lane` を足し、`review.CrossChange`・頼みごと・組の読みに `Lane`、`readmodel.CrossRow`・`DashRow` に `Lane` を入れる。件の見えるレーンは、どちらの読みからも同じ純粋な関数 `review.ItemLane(groupLane string, inGroup bool, changeLane string)` で決める (5.1)。

## 5. 読む道

### 5.1 件の「見えるレーン」

1 つの承認待ちの件 (画面) のレーンを、次の 1 つに決める (TUI・web・CLI・MCP で同じ関数 `review.ItemLane`。材料の読みは `approval list` と TUI で別 (4.3)):

1. 組で待っている件 (今の一覧の `group_id` が付く件: 外しておらず・承認しておらず・head が同じ) → 組のレーン。
2. ほか → 変更のレーン。

頼みごとの行 (TUI の 4 承認待ち) とその結果の行は絞らない (3.4)。

### 5.2 出す所

| 道 | 足すもの |
|---|---|
| `approval list --json`・`list_approvals` | 件に `lane` (5.1、レーンなしは `""`、いつも出す)。`groups[]` に `lane`。版は 2 のまま (足すだけ) |
| 同 (絞り) | `approval list --lane <レーン>`・`list_approvals {lane}`: 件は 5.1 のレーンが完全一致するもの、`groups[]` は組のレーンが一致するもの。`repos[].approvals` は絞る前の数のまま |
| `approval show --json`・`get_approval` | 上に `lane` (変更のレーン)、`approval_group.lane` |
| `approval list` (文字) | 件の行の頭に `[prj-security]` (レーンがあるときだけ)。組の見出しにも |
| `approval show` (文字) | 見出しの書き手の前に `レーン prj-security` |
| 変更を返す答え (`get_review`・`review show --json`・書く道具の答えの `change`) | `change.lane` (レーンがあるときだけ) |
| `group_approvals`・`approval group --json` の答え | `lane` (あるときだけ) |

```
$ yugao approval list
acme/api
  [prj-security]  PR を出す (publish_pr)        ログインの上限を足す       agent:mcp:claude-code  12/19 10:02  承認待ち
  [prj-billing]   返事を送る (respond_pr)       請求書の締め日            agent:mcp:claude-code  12/19 10:05  承認待ち
                  レビューを送る (review_pr)    Fix header layout         user:tui               12/18 22:20  承認待ち
```

- 絞りの形が違えば、CLI は何も読まずに終了コード 2、MCP は引数のエラー。`--lane` と `--repo` は一緒に使える。
- 一覧は 1 リポジトリ 200 件まで読んでから絞る。読めなかった件は絞りから漏れるので、絞っているときも `repos[].more` を出し、文字の出力でも「ほかに読んでいない N 件」を出す。
- 文書 (`docs/cli.md`・`docs/mcp.md`) に書くこと: 件の `lane` は見えるレーン (組で待っている件は組のレーン) で、`approval show` の上の `lane` は変更のレーン。`repos[].approvals` は絞る前の数。`lane` (承認待ちのレーン) と組の件の `group` (外せない組の目印) は別のもの。
- レーンなしだけを読む絞りは CLI・MCP に足さない (`lane == ""` で外で分けられる。決めること 6)。

## 6. 守り (レーンは信用できない入力)

- **自称の目印**: レーンはエージェントが名乗るもので、確かめられない。ほかのプロジェクトのレーンを名乗れば、その TUI の絞りに出る。そのうえで:
  - 承認には今までどおり中身を見て `y` (または passkey) が要る。レーンで承認を飛ばす・まとめる道は作らない。
  - レーンは書き手 (`created_by`) と並べて出し、出どころの証として出さない (文書に「確かめていない目印」と書く)。
  - 絞りは隠すだけで、隠した数はいつも出す (TUI の上の行・web の帯)。どの絞りからも `F`・「全部を見る」で全部に戻れる。
  - web の複数の選びは、絞りを変えると外す (見ていない件をまとめて承認しない)。
  - 変更のレーンを頼み直しで変えられる (案 A) が、変わるのは表示と絞りだけ。承認の中身・組・指紋は変わらない。
- **形**: 入る所すべて (MCP の起動・引数、CLI のフラグ・環境変数、TUI の起動、ソケットの要求、web のパス、store の書き・CHECK、store からの読み) で `ValidLane`。合わない値は断り (読むときだけ「レーンなし」)、何も書かない。
- **端末とブラウザ**: 形が制御文字を許さないうえ、TUI と CLI の表示は今の termsafe を通し、web は `textContent`。`/l/<レーン>` のパスは形がそのまま URL の安全な字。
- **大きさ**: 64 バイト。ソケットの要求 (1 KiB)・web のソケット (1 KiB) に収まる。
- **書き手の詐称**: レーンは `created_by` を変えない。`actor` の表も変えない (レーンを書けるのは承認待ちにできる書き手と同じ)。
- **store を書き換えられたとき** (sandbox は `.git` を書ける): 足されたレーンは表示と絞りが変わるだけ。形の違う値は読むときに捨てる。

## 7. 層ごとの変え方

| 層 | 変えるもの |
|---|---|
| `internal/domain/review` | `lane.go` (`Lane`・`ValidLane`・`ErrBadLane`)、`Change.Lane`・`ApprovalCandidate.Lane`・`Group.Lane` |
| `internal/store` | マイグレーション 24、`SetChangeLane`、`scanChange`・`ApprovalCandidates`・`approvalGroups`・`InsertGroup` |
| `internal/app` | `approvalQueued` と 5 か所、`Groups` の作る口、`ItemLane`、`ApprovalList` の絞り、面 (`agent.go`) のメソッドの引数 |
| `internal/readmodel` | `ApprovalItem.Lane`・組の `Lane`・`ApprovalShow` の `lane`・変更の `lane`、`ValidTUIName` → `review.ValidLane` |
| `internal/mcpserver` | `LaneArg`、5 つの道具と `list_approvals`、`Server` の起動のレーン、`open_in_tui` (design-ui.md・design-rename.md) |
| `internal/cli`・`cmd/yugao` | ルートの `--lane`・annotation・`YUGAO_LANE`、`mcp --lane`、`approval list --lane`、文字の出力、`tui`・`tui open`・`web open` |
| `internal/tuiopen`・`internal/tui` | design-ui.md 1・2 章、design-rename.md |
| `internal/webui` | design-ui.md 3 章 |

## 8. 段階

1. **記録と書く道・読む道** (3・4・5 章): domain・store・app・MCP・CLI の書き込みと読み、`approval list|show`。文書の `agents.md`・`mcp.md`・`cli.md`。
2. **`--name` を `--lane` に、TUI の絞り、外から開く** (design-rename.md、design-ui.md 1・2 章、3.4 の人の操作のレーン)。文書の `tui.md`・`cli.md` (tui open)・`mcp.md` (open_in_tui)。
3. **web** (design-ui.md 3 章)。文書の `web.md`。

段階 2 を 1 より先にしない (レーンの形 `review.ValidLane` は段階 1 で作る)。

## 9. 受け入れ条件 (テスト)

1. `yugao mcp --lane prj-a` で `request_review` を呼ぶと、変更の `lane` が `prj-a` になり、`list_approvals` の件の `lane` が `prj-a`。`lane: "prj-b"` を渡すと `prj-b`。そのあと `lane` を渡さずに起動のレーンの無いサーバーで頼み直しても `prj-b` のまま。
2. 形の違うレーン (`"a b"`・65 字・`"\x1b[31m"`・`"ｐｒｊ"`・`" prj"`・`"."`・`".."`・`"-x"`・`"_x"`・`"a/b"`) は、MCP の起動・引数、CLI のフラグ・環境変数、ソケット、web のパスのどれでも断り、store は何も変わらない (変更の状態・下書き・案・組も)。
3. 人 (TUI・web) が変更を人の番にしても、レーンは変わらない。
4. レーンは指紋に入らない (レーンだけ違う 2 つの変更の同じ中身の画面で、`ApprovalFingerprint`・`GroupDigest` が同じ)。レーンを書き換えても、承認した操作は送れる。
5. マイグレーションの前の変更と組は `lane == ""` で読め、`--lane` の絞りに出ない。
6. ストアに直に書いた形の違うレーン (CHECK を外した表に入れたもの) は「レーンなし」として読む。
7. `group_approvals` を `lane: "prj-a"` で作ると、組の件 (変更のレーンが `prj-b` でも) は `approval list --lane prj-a` に出て、`--lane prj-b` には出ない。組を外れた件 (中身が変わった・外した) は変更のレーンで出る。
8. `yugao status --lane x` は終了コード 2 で何も読まない。`YUGAO_LANE='-x' yugao status` は今までどおり動く。`YUGAO_LANE='-x' yugao review request` は終了コード 2 で何も書かない。
9. `yugao tui --lane prj-a` の TUI でほかの人の PR のレビューを始めると、その変更のレーンは `prj-a` で、4 承認待ちに出る。エージェントが `prj-b` を付けた変更で人が番を取っても `prj-b` のまま。`@` の頼みごとの行は `lane:prj-b` の絞りでも出る。
10. design-ui.md・design-rename.md の受け入れ条件。

## 10. 先の案 (#221 には入れない)

- レーンをプロジェクト・登録したリポジトリにも結び付け、レーン付きの TUI のダッシュボードの 1〜3 も既定で絞る (asagao の先の案と同じ)。
- 出来事 (`events`) に `lane` を足し、hub がレーンで開く TUI を選べるようにする。
