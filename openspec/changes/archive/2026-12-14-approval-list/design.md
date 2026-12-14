# 設計: `yugao approval list` と MCP の `list_approvals` (承認待ちを横断で読むだけで出す)

proposal.md の 1〜6 の作り。出力の形・文・例・テストは design-output.md。

## 1. 入り口

| 入り口 | 読む範囲 | 書き手 |
|---|---|---|
| `yugao approval list [--json] [--repo <鍵>]` (リポジトリの外) | 全体の登録 (`repos.toml`。無い間は `folders.toml` から作ったもの) のすべて。`mode: "folder"` | なし |
| 同 (リポジトリの中・作業ツリーの中) | そのリポジトリだけ。`mode: "repo"` | なし |
| MCP `list_approvals` (引数なし) | サーバーのリポジトリだけ。`mode: "repo"` | なし |

- 場所の決め方は `status` と同じ `wire.Locate`。bare の中 (作業ツリーなし) は `status` と同じく断る (`gitrepo.ErrBare`)。
- `--repo` は `status` と同じもの (登録の鍵か、ほかと重ならない名前) に加えて、`scope` (`owner/name`、大文字と小文字を区別しない) を受ける。重なった `scope` は「登録が重なっています」で断る。断るときは何も読まず終了コード 2 (`status` の `ExitUsage`)。リポジトリの中で `--repo` を付けると、`status` と同じく断る (`ErrStatusRepoInRepo` にあたるエラー、終了コード 2)。
- 読めない登録や store があっても終了コード 0 (`status` と同じ。`repos[].status` に出す)。1 つのリポジトリの読みで出たエラーは、呼び出し全体の ctx が取り消されたときのほかは、どれもそのリポジトリの `unreadable` にして続ける (sandbox が 1 つの store を壊しても一覧の全体は止まらない)。1 は場所を決める git が失敗したときだけ。
- MCP の `list_approvals` は引数を持たない (パス・フォルダ・リポジトリを受けない)。`get_status`・`get_approval` と同じく読むだけで、書き込みの回数に数えない。#170 が入れば「サーバーが許したリポジトリ」も読む (そのときは #170 の設計で引数を決める)。

## 2. 外に出すリポジトリの鍵 `scope` (spec `repo-scope`)

### 2.1 決まり

- `scope` は、全体の登録の項目の `github` (`owner/name`、`workspace.ValidRepoGitHub` を通るもの) だけから作る。store の `repo_meta`・`.git/config`・remote の URL からは作らない (sandbox が書き換えうる)。
- 比べるときは大文字と小文字を区別しない (GitHub と同じ)。出すときは登録に書いた形のまま。
- 同じ `scope` の項目が 2 つ以上あれば、どの項目も使わない。一覧には、その `scope` の行を 1 つだけ `status: "duplicate"` で出し、理由は「登録が重なっています」だけにする (どちらのパスかは出さない。直すのは TUI か `yugao repos` で)。同じ共通ディレクトリを指す 2 項目 (`Entry.Duplicate`、ADR 0113 の 2) も、その `scope` を同じく `duplicate` にする。
- `github` のない項目 (パスだけの登録) は一覧に出さず、数だけ (`unscoped`) を出す。名前 (フォルダの名前) も出さない。
- 手元のパス (`Entry.Key()`・`Path`・共通ディレクトリ・ホーム) は、JSON・MCP・`web_path`・`reason` に出さない。`reason` は決まった文 (組) だけで作り、store や OS のエラーの文 (パスを含みうる) を入れない (design-output.md 3 章)。
- リポジトリの中・MCP では、`scope` はそのリポジトリが登録のどれか 1 つに当たるとき (`wire.registeredRepo` の照らし合わせ: 作業ツリーの確かめ・共通ディレクトリの `os.SameFile`) の、その項目の `github`。上の重なりの決まりも当てる。当たらない・重なるときは `scope: ""` で、`web_path` を出さない (`repos[0].status` は store の状態のまま、`note` に「登録していないリポジトリです」)。
- **store の `owner/name` と比べる**: `scope` があるリポジトリで、store の `repo_meta` の `owner/name` (送り先) が `scope` と違う (大文字と小文字を区別せずに比べる) ときは、その変更を出さず、リポジトリの行を `status: "mismatch"`・「GitHub の名前が登録と違います。TUI で開いて確かめてください」にする。sandbox が `repo_meta` を書き換えて、ダッシュボードに「`acme/api` の PR を出す」と見せながら別の送り先にさせないため (横断の画面が同じ場合に断るのと同じ)。`repo_meta` がまだ無い store (PR を出す前で読んでいない) は比べずに出す。web-anywhere は `/c/<scope>/…` から store を引くときに同じ比べをする。

### 2.2 1 か所に置く

- 決まりの関数は `internal/workspace/scope.go` の `Entries.Scopes() Scopes` (登録を読んだ結果から、`scope` → 項目 (重ならないものだけ)・重なった `scope` の集合・`github` のない数) と、`ScopeKey(github) string` (比べる形)。wire はこれだけを使い、ほかで `strings.EqualFold` などを書かない。
- `web_path` は `readmodel.WebPath(scope, changeID)` (bare の形 1〜3 の登録は、web も TUI も作業ツリーなしでは開かないので、ghq-anywhere の段 8 までは出さない): `"/c/" + url.PathEscape(scope) + "/" + url.PathEscape(changeID)` (例 `/c/acme%2Fapi/c_8h2kq9`)。`scope` が空なら空。サーバー (web-anywhere) は Go の `ServeMux` の `/c/{scope}/{change}` で受け、`%2F` は区切りにならずに `scope` に戻る。
- #170 の `list_repos` と ghq-anywhere の段 6 の `repos list --json` は、この spec を指して `scope` を足す (`repos list` の `key`・`path` は利用者の端末に出すものとして今の設計のまま残し、ダッシュボードには `scope` を使うよう docs に書く)。この変更ではその 2 つを書き換えない。

## 3. 読み方 (何も書かない・git を動かさない)

- 登録: `workspace.Book.Load` (今の横断の画面・`status` と同じ。`Lstat` と小さな読みだけ)。`Refused` (他人が書ける `repos.toml` など) なら読まずに `note` に出す。
- 形と store の場所: `workspace.FindRepo(e.Path)` の共通ディレクトリ (git を動かさない)。bare の形 1〜3 も store は共通ディレクトリの下なので読む (`repos[].bare: true`)。手元にない (`path` なし・`Lstat` で無い) ものは `missing`。
- store: 各リポジトリで `store.OpenReadOnly`。作らない・移さない・直さない。無ければ `nodata`、版が違えば `older`/`newer`、大きすぎる値・形の崩れ・忙しい・時間切れは `unreadable`。どれも決まった文を添え、ほかのリポジトリは読み続ける。
- **一覧のための読み口** (store に足す。マイグレーションなし): `ReadOnly.ApprovalCandidates(ctx, max)`。`CrossSummary` と同じ作りで、`CrossTimeout` (2 秒) の締め切り・列の確かめ (`ErrShape`) つき。読むのは `role IN ('mine','theirs') AND state IN ('open','published')` の変更を、待ちはじめた時刻 (4.3 の `created_at`) の古い順に `max` (200) 件と超えた数。1 件は、変更の判定に要る列 (本文を除く。題と本文の 1 行目は SQL で 256 文字に切る)・最後の承認の操作の状態 (1 変更 50 件まで)・取り込んだ PR の状態と head と時刻 (`pr_snapshots` の 1 行だけ。スレッドとコメントは読まない)・開いているラウンドの渡した時刻。`ReadTx.Changes()` (閉じた変更と本文も読む) は使わない。
- 全体の時間: 1 回の呼び出しで 20 秒まで。超えたら残りのリポジトリを `unreadable` (時間切れ) にして返す。store は 1 つずつ開いてすぐ閉じる。
- git: 起動したフォルダで場所を決める `Locate` の git (`rev-parse` と `config`。外かどうかを決めるのに要る) と、リポジトリの中の `checkOwnTree` (今の `status` と同じ) のほかに git を動かさない。登録したリポジトリ (外のとき) では git を一度も動かさない。`approval show` のような head の読み直し・push の設定の読みはしない。
- 理由の文: 一覧の store の adapter (wire の `listStore`) は、エラーの種類 (sentinel・型) から決まった文の組を選ぶ。今の `readOnly`・`storeState`・`unreadable(err)` はエラーの文 (パスを含みうる) を入れるので使わない。gate (4.2) の読みのエラーも `why_not` にせず、そのリポジトリの `unreadable` にする。
- 触れないもの: GitHub (client を作らない)・`gh`・`approval.key`・`web-credentials.json`・`revoked-approvals`・state のフォルダ。書くファイルは無い (SQLite が既にある `.git/yugao` の中に作る `-shm`・`-wal` のほか)。`wire` の一覧の組み立て (`approval_list.go`) は `github`・`ghsync`・`approvalkey`・`gitrepo` と store の書く口を import しない (archtest)。リポジトリの中の分の `Locate` は `approval.go` 側に置く。

## 4. どの変更と画面を出すか

### 4.1 変更

- 自分の変更: 横断の画面の **● あなたの番・⏸ 保留・✗ 失敗** の行 (`readmodel.CrossRowOf` の `Mark` が `user`・`held`・`failed`。`status` の `totals.needs_you` に数える行) と同じ。⇡ 送り出し中・◆ エージェント・✗ PR 閉じた・閉じた変更は出さない。同じ判定を 2 つ書かないよう、mark の決め方 (`CrossRowOf` の switch) を `readmodel.MarkOf(c review.CrossChange) string` に出して両方で使う。
- ほかの人の変更 (レビューを始めた PR): 開いていて、ユーザーの番か、最後の承認に保留・失敗の操作があるもの (同じ `MarkOf` を当てて `user`・`held`・`failed`)。横断の画面・`status` の行には入らない (`CrossSummary` は自分の変更だけを行にする) ので、`needs_you` には数えない。

### 4.2 画面と、store から分かる判定

1 つの変更から、状態に応じて確認の画面ごとに 1 件を作る (`approval show` の `screens` と同じ画面の組。`ApprovalShow.screens` の switch と同じ)。

| 変更 | 画面 (`kind`) | store で見ること (= `opens` と `why_not`) | 開くときに確かめること (`checked_git: false` の意味) |
|---|---|---|---|
| 自分の・`open` | `publish_pr` | `canApprove(c, s, again)` | head の読み直し・push 先・コミット・GitHub の viewer とブランチ |
| 自分の・`published` | `respond_pr` | `canRespond` と、取り込んだ PR があり開いていること | 送るものがあるか (push の見積もり)・GitHub のスレッド |
| 同 | `merge_pr` | `canMergeChange` と、取り込んだ PR があり開いていること | merge の条件 (判定・CI) |
| ほかの人の・`open` | `review_pr` | `canReview` と、取り込んだ PR があり開いていて、head が取り込んだ head と同じこと | 行の位置・GitHub の待っているレビュー |

- `again` (承認し直し) は `approval show` と同じく、最後の承認に保留か失敗の操作があるとき。
- 判定の関数は `approval show` と同じものを使う。そのために `ApprovalShow.respond`・`merge`・`review` の頭の「store だけの確かめ」(`can*` と `storedRead` の状態・head の比べ) を `approval_gate.go` の `respondGate`・`mergeGate`・`reviewGate(c, s, again, pr prState) error` に出し、`ApprovalShow` もそれを呼ぶ (振る舞いは変えない)。`publish_pr` は `canApprove` がそのまま store だけの確かめ。
- gate は `ReadTx` を受けず、読んだ値 (変更・`opsState`・取り込んだ PR の状態と head と時刻) だけを受ける純粋な関数にする。`approval show` は `storedRead` の結果から同じ値を作って渡し、一覧は `ApprovalCandidates` の 1 件から作る (`opsState` は `readOps` から出した `opsStateOf(latest)` で)。gate が返すのは sentinel のエラーだけで、`why_not` にするのはそれだけ。
- だから「一覧で開かない」なら「`approval show` でも開かず、`why_not` の 1 つ目が同じ」が成り立つ (テストで確かめる)。逆に一覧で開く (`opens: true`) 画面が、git の分で開かないことはある (例: 返信も push もなく送るものがない・head が読めない)。その分は `approval show` か、開いたときの画面が正。
- `state`: `opens` が真なら `awaiting_approval`、偽なら `blocked`。`why_not` は `approval show` と同じ文 (表示の言語の組) を termsafe に通して出す。
- `as_of`: 取り込んだ PR から判定した画面 (`respond_pr`・`merge_pr`・`review_pr`) の、最後に取り込んだ時刻 (`approval show` の `as_of` と同じ)。`publish_pr` は無し。

### 4.3 1 件の中身

| 鍵 | 中身 |
|---|---|
| `tool` | いつも `"yugao"` |
| `scope` | 2 章。決まらないときは `""` |
| `id` | `<change_id>/<kind>` (例 `c_8h2kq9/publish_pr`)。重ならないのは (`scope`, `id`) の組 (ほかの store に同じ変更の id があり得る) |
| `kind` | `publish_pr`・`respond_pr`・`merge_pr`・`review_pr` (`approval show` の `screens[].kind` と同じ値の集合) |
| `summary` | 変更の題 (空なら本文の 1 行目)。termsafe を通し、1 行にして 60 文字まで。ほかの人の PR の題は GitHub から来た文 |
| `created_by` | 変更を作った書き手 (`agent:mcp:<名前>`・`agent:cli`・`user:tui` など)。termsafe と 64 文字まで |
| `created_at` | 承認を待ちはじめた時刻: 開いているラウンドの渡した時刻 (`status` の `handed_off_at` と同じ値)。無ければ変更を作った時刻。UTC |
| `state` | `awaiting_approval` か `blocked` |
| `web_path` | `readmodel.WebPath(scope, change_id)`。`scope` が空か bare の登録なら出さない (`omitempty`)。web-anywhere が入るまで、開くサーバーは無い |
| `change_id` | 変更の id (`approval show <change_id>` にそのまま渡せる) |
| `opens`・`why_not` | 4.2 |
| `as_of` | 4.2 |
| `checked_git` | いつも `false` (この版では git を見ない。見る版を作るときは `schema_version` を変えずに `true` を返せる) |

- 出さないもの: `fingerprint` (承認の前の画面の指紋は git と GitHub の値を含み、ここでは決まらない。`approval show` の design.md 5 章)、本文・返信・コミット・push 先 (`approval show` で読む)、手元のパス、PR の URL。
- asagao の `reason` (保留・失敗のわけ) にあたるものは、yugao では `why_not` (開かないわけ) で、保留・失敗は「承認し直す画面が開く」(`awaiting_approval`) として出る。違いは docs に書く。

### 4.4 並びと上限

- 並び: `awaiting_approval` が先、その中は `created_at` の古い順 (長く待っているものが上)、同じなら `scope`・`id` の順。決まった順なので 2 回呼んでも同じ。
- 上限: 1 つのリポジトリで変更 200 件まで (長く待っている順に選び、超えた**変更**の数を `repos[].more`)、出力全体で 500 件まで、かつ組み立てた JSON が 512 KiB (MCP の上限) を超えない件数まで (並びの後ろから落とし、落とした**件**の数を `more`)。`why_not` は 1 件 5 文・1 文 256 文字まで。2 つの `more` の単位の違いは docs に書く。
- 時間: 3 章の 1 store 2 秒・全体 20 秒。

## 5. 型と置き場所

- `internal/readmodel/approval_list.go`: `ApprovalList`・`ApprovalItem`・`ApprovalListRepo`・`ApprovalListSchemaVersion = 1`・`WebPath`・`ApprovalListOf` (洗い・切り・並び・上限)。`ApprovalShow` の `Approval` 型は変えない (`approval show` の `schema_version` 1 の約束をそのまま守る)。
- `internal/app/approval_list.go`: `ApprovalList` (読むだけのユースケース。書き手・GitHub・鍵・git を持たない)。ポートは `ApprovalListRepos` (`Load(ctx) ([]ApprovalListEntry, note, error)`。1 つずつ `scope`・登録の状態・`bare`・`--repo` の照らし合わせだけに使う `Key`・`Name` (手元のパスとフォルダの名前。出力に混ぜない)・その store の候補を読む `ApprovalCandidates` を持つ) だけ。
- `internal/app/approval_gate.go`: 4.2 の `*Gate` と、変更ごとの画面の組を作る `gatesOf(c, s, pr)`。
- `internal/store/readonly.go`: 3 章の `ApprovalCandidates`。
- `internal/wire/approval_list.go`: `OpenApprovalList(ctx, dir, opts...)`・`RepoApprovalList(common, scope)` (MCP 用)・登録からポートを作る `registryApprovals`。リポジトリの中の `scope` は `registeredRepo` の照らし合わせに `Scopes` の重なりの決まりを重ねた `repoScope`。
- `internal/workspace/scope.go`: 2.2。
- `internal/cli/approval.go`: `approval list` (`ApprovalListCommand`、`ApprovalCommand` の下に足す)。`cmd/yugao/main.go` で `wire.OpenApprovalList` をつなぐ。
- `internal/mcpserver`: `list_approvals` (`Server.ApprovalList *app.ApprovalList`)。

## 6. TUI・CLI・MCP のそろえ方

| できること | TUI | CLI | MCP |
|---|---|---|---|
| 登録のすべての承認待ちを見る | 横断の画面の ●・⏸・✗ の行 (と行の `approval`)。ほかの人の変更は、そのリポジトリの画面の一覧 | `approval list` (外) | なし (サーバーのリポジトリだけ、ADR 0111) |
| 1 つのリポジトリの承認待ちを見る | そのリポジトリの画面の一覧 | `approval list` (中) | `list_approvals` |
| 画面の中身を見る | `P`・`S`・`M` の確認の画面 | `approval show` | `get_approval` |
| 承認する | 確認の画面 | なし | なし |

- TUI は変えない (決めること 1)。一覧に出す変更は横断の画面の ●・⏸・✗ の行と同じで、その行から入って `P`・`S`・`M` を押せば同じ画面が開く。横断の画面の見出しには今も「あなたの番 N」の数がある。画面ごと (変更 1 つから `respond_pr` と `merge_pr` の 2 件) の数え方の違いは、TUI では行で見えるので足さない。
- `status --json` とは数が合うようにする: `approval list` の自分の変更の数 (同じ `change_id` を 1 つと数える) = 同じ登録の `status` の `totals.needs_you`。ただし、重なった登録・`owner/name` のない登録・`mismatch` のリポジトリ (一覧は読まず、`status` は読む) を除いた範囲で、上限を超えないとき (テストで確かめる)。ほかの人の変更は `status` の行に無いので数えない。

## 7. ほかの決まりとの関係

- ADR 0111 の「開いていないリポジトリで git を動かさない」「store を作らない・移さない」・3 の「読むだけの接続」を守る。ADR 0111 と 0113 の「MCP にほかのリポジトリを見せない」も守る (`list_approvals` はサーバーのリポジトリだけ)。この変更で ADR は変えない。web-anywhere で 0111・0112 を変える ADR を足すとき、2 章の鍵をそこから指す。
- `approval show` (`schema_version` 1) の出力と振る舞いは変えない。4.2 の関数の切り出しは、今の `approval show` のテストを変えずに通す。
- `status` の出力は変えない (`MarkOf` の切り出しは振る舞いを変えない)。
- asagao#246 の一覧の形 (design-read.md 2 章) と、外側 (`schema_version`・`read_at`・`approvals`) と 1 件の共通の鍵をそろえた。asagao の `scope` はワークスペースの gid、yugao は `owner/name`。`tool` で分ける。

## 8. 段階

1 つの変更で 2 段 (tasks.md)。段 a で鍵と一覧 (readmodel・app・wire・workspace・CLI)、段 b で MCP と文書。段 a だけでもダッシュボードは CLI で使える。

## 9. 決めること

1. **TUI に新しいものを足すか**
   - A: 足さない。横断の画面の ●・⏸・✗ の行が同じ変更で、見出しの「あなたの番 N」で数も分かる (推奨)
   - B: 横断の画面の見出しに「承認待ち N (開けないもの M)」を足す (画面ごとに数える)
   - C: 承認待ちだけの段を横断の画面に足す
   - 推奨: A。TUI では行から画面に入れば同じことが分かり、B・C は横断の画面の設計 (cross-organize の段) を変えることになる。
2. **リポジトリの中の `approval list` も store だけにするか**
   - A: 中でも外でも store だけ。`checked_git` はいつも `false` (推奨)
   - B: 中では `approval show` と同じく git も読み、`checked_git: true`
   - 推奨: A。読み方が 1 つで、MCP (`list_approvals`) が速く、外と中で同じ変更に同じ答えを返す。正しい判定が要るときは `approval show` (同じ変更の id を `change_id` で渡せる)。
3. **`created_at` に入れる時刻**
   - A: 最後にユーザーの番に渡された時刻 (無ければ変更を作った時刻) (推奨)
   - B: 変更を作った時刻
   - 推奨: A。ダッシュボードが「どれだけ待たせているか」で並べられる。asagao の `created_at` (承認待ちに積んだ時刻) とも意味が近い。
4. **`--repo` に `owner/name` も受けるか**
   - A: `status` の受けるもの (登録の鍵・名前) に加えて `scope` も受ける (推奨)
   - B: `status` と同じものだけ
   - 推奨: A。ダッシュボードは `scope` しか知らない (パスを渡さずに済む)。
5. **登録していないリポジトリの中で動かしたとき**
   - A: 一覧は出し、`scope: ""`・`web_path` なしにして、`note` で「登録すると web で開けます」と出す (推奨)
   - B: store の `repo_meta` の `owner/name` を `scope` にする
   - 推奨: A。`repo_meta` は sandbox が書き換えうるので、ほかのリポジトリの `scope` を名乗れてしまう。
