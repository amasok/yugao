# 設計: MCP の `repo` で bare の形の登録を扱い、worktree の置き場所を複数にする (`mcp-repos-bare`)

Issue #188。決まったこと (Issue のコメント) は 9 章。道具ごとの枝の決め方・エラーの文・画面と CLI・テストは design-mcp.md。言葉: `P` は登録の `path` のフォルダ、`G` は共通ディレクトリ (bare のフォルダ)、`W` は worktree。

## 1. 登録の `worktrees` を複数にする

```toml
# $XDG_CONFIG_HOME/yugao/repos.toml
[[repo]]
github = "acme/infra"
path = "/Users/u/ghq/github.com/acme/infra"      # 形 1: infra/.git が bare
worktrees = ["/Users/u/ghq/github.com/acme"]      # P の親。infra-wt-<枝> を見つける

[[repo]]
github = "acme/api"
path = "/Users/u/ghq/github.com/acme/api"
worktrees = ".worktrees"                          # 今の書き方 (文字列 1 つ) もそのまま読む
```

- 型: `workspace.Places []string` (`Entry.Worktrees` の型をこれに変える)。`reposEntry.Worktrees` は `any` で読み、文字列なら 1 つ、文字列の配列ならその並び、ほかの型・空の文字列を含む配列は項目ごと使わない (今の「形の違う `worktrees`」と同じく `Skipped`)。
- 数: 書いた数で 8 か所まで (`MaxPlaces`。まとめる前に数える。読むときも保存するときも同じ)。9 か所以上の項目は使わない。同じ場所は探すときに 1 つにまとめる (3 章の 2。断らない)。
- 書くとき: 0 か所は書かない、1 か所は文字列、2 か所以上は配列。今の yugao は配列の `worktrees` を読めず、`repos.toml` 全体を「読めない」にする。そのため 2 か所以上を保存する確かめの画面と CLI の確認に「古い yugao では登録を読めなくなります」を 1 行出す (design-mcp.md 4 章)。
- 1 か所ごとの形 (`ValidEntryWorktrees` を 1 か所ずつ。今と同じ): `""` は無し (配列の中では使えない)、`.`、相対の `ValidWorktrees`、絶対パス (`validPath`: `/` でない・ホームそのものでない・設定のフォルダとその中でない)。
- 形ごとに使える組み合わせ (読むときに `findWorktrees` が決める。保存のときは 2 章の `workspace.CheckPlaces` が断る):

| 形 | 書いてよいもの | 探す場所 |
|---|---|---|
| ふつう | 相対の 1 か所だけ (今と同じ) | `P/<rel>` (無ければ `[planned] worktrees`) |
| 形 1・2 | `.`・相対・絶対を 8 か所まで | いつも `P` の直下 + 書いた場所 (`.` は直下と同じなので 1 つにまとめる) |
| 形 3 | 絶対を 1〜8 か所 | 書いた場所だけ (無ければ「置き場所が決まっていない」) |

- ふつうの形に 2 か所以上・絶対パスが書いてあれば、今と同じく「使えない」(`tWorktreesUnusable`) で探さない。
- `[planned] worktrees` (既定) は今のまま文字列 1 つ。
- `folders.toml` (古い登録) からの移しは今のまま (1 か所の文字列)。

## 2. 置き場所を書く入り口

- 書くのは今と同じく TUI の `p` と、端末で確かめた `yugao repos set-worktrees` だけ。MCP には書く口を作らない。
- 確かめは `workspace.CheckPlaces(form Form, places Places, home, configDir, stateDir string) error` の 1 か所に置き、TUI の `app.Cross.SetRepoWorktrees(ctx, by, key string, places []string)` (今の `dir string` を並びに) と CLI の `wire.ReposServices.SetPlace` (今は `Registry.SetWorktrees` を直に呼ぶ) の両方が、書く前に呼ぶ。形は書く直前に `FindRepo` で見つけ直す。
  - 形の違う場所がある・9 か所以上 → `ErrRepoPlaceMany` / 今の `tBadWorktrees`。
  - ふつうの形に 2 か所以上か絶対パス、形 3 に相対 → 今の `ErrRepoPlaceForm`。
  - 絶対パスが設定のフォルダか state のフォルダを含む (その親である) → `tWorktreesUnusable` (`absPlace` も同じに広げる。今は「その中」だけを断る)。
  - 空の並びは「既定に戻す」(今の `""`)。
- MCP の守りとのぶつかり (mcp-repos design.md 6 章の 1): 置き場所は「登録の中」に入るので、`config.toml` への道筋 (`config.Load` の `ReadChain`) を含む場所を書くと、`[mcp] repos` が使われなくなる。保存のとき (TUI と CLI) にこれを確かめ、当たれば確認に「この置き場所では MCP の [mcp] repos が使えなくなります」を 1 行出す (断りはしない。利用者が選ぶ)。
- ポート `RepoWorktreesSetter.SetRepoWorktrees(ctx, key string, places []string)`、`Book.SetRepoWorktrees(key string, places Places)`、`Registry.SetWorktrees(key string, places Places, leave bool)`。
- CLI と TUI の形は design-mcp.md 4 章。

## 3. 探し方 (`workspace.findWorktrees`)

今の探し方 (Lstat と小さな読みだけ、git なし、リンクをたどらない) を、場所の並びに広げる。

1. `findRepo(P)` で形と `G` を見つけ、`G` を今と同じく確かめる (リンクでない・自分のもの・ほかの人が書けない)。
2. 探す場所の並びを作る:
   - 形 1・2: `P` (直下) を先頭に、書いた場所を書いた順に。相対 `rel` は今と同じく `P` から 1 段ずつ Lstat し、リンク・自分のものでないフォルダがあればその場所だけ探さない (今と同じ「無いのと同じ」)。絶対パスは形 3 の検査 `absPlace(p, home, configDir)` を使い回す (`validAbsPathSyntax`・ホームそのものでない・設定のフォルダとその中でない・各段がリンクでないフォルダ・最後が自分のもの。無い場所は無いのと同じ)。
   - 形 3: 書いた絶対パスを書いた順に、同じ `absPlace`。
   - 場所ごとの誤り (`absPlace` の形の違い・リンク・ほかの人のもの・読めない) は、その場所だけを外して残りを探し、外した数を `Worktrees.Unusable` に数える (探し全体のエラーにしない)。TUI の選ぶ画面と PR 予定は注記「使えない置き場所 n」を出し、MCP は標準エラーにだけ出す。形 3 で書いた場所がすべて外れたときは `ErrRepoNoPlace` と同じ扱い (MCP)・今の注記 (TUI)。
   - 同じ場所 (リンクを解いた実体が `os.SameFile`) は先に出たものだけ。
3. 場所ごとに `wtBase` を作る。`places` (gitdir の記録が指してよい綴り) は、その場所の綴りとリンクを解いた綴りだけにする (今は 1 か所ぶん)。`gits` は今と同じ `G` の 2 つの綴り。
4. 場所ごとに名前を読み、`worktreeBranch` で今と同じく確かめる (gitfile が `G/worktrees/<id>` を指す・記録の `commondir` が `G`・記録の `gitdir` がこの場所のこの名前の `.git` に戻る・どれも `os.SameFile`・`HEAD` が `refs/heads/<枝>`)。親フォルダのほかのリポジトリ・ほかの bare の worktree は、ここで外れる。
5. 読み方の違い (絶対パスの場所だけ):
   - 置き場所を `os.Root` で開き (開いたものが `absPlace` で見たものと `os.SameFile`)、名前を 10,000 件 (`worktreesCounted`) まで読む。`DirEntry.Type()` がリンク・フォルダでないものはその場で外す (先をたどらない。`/net/<host>` や `/Volumes` へのリンクに触れない)。
   - 残りの名前ごとに、root の中で `<名前>` を Lstat (リンクでないフォルダ) してから `<名前>/.git` を `safefile.ReadIn` で 1 KiB まで読み、通常のファイルで、`gitdir: ` の行が `G` の `worktrees/<id>` と綴りで合う (`spelt(p, b.gits, "worktrees", id)`。Stat しない) ものだけを候補にする。そうでないもの (ふつうのリポジトリ (`.git` がフォルダ)・bare (`name.git`)・ほかのリポジトリの worktree・形 2 の `P` 自身・ただのフォルダ) は確かめず、対象外にも数えない。期限 (1 秒) はこの繰り返しの中でも見る。
   - 候補だけを `worktreeBranch` で確かめ (記録を読み、`os.SameFile` で比べる)、上限と対象外の数に入れる。
   - わけ: `P` の親 (ghq の owner のフォルダ) には数百のリポジトリと、ほかのリポジトリの `<name>-wt-<枝>` が並ぶ。今の「100 件を読んで名前順に 50 まで確かめる」や「`.git` がファイルなら候補」では、この `G` の worktree が読む範囲か上限の外 (`More`) に落ちる。gitfile の綴りで絞れば、上限に数えるのはこの `G` を指すと言っているものだけになる (綴りは sandbox が書けるが、絞るだけで、使うかは今の確かめが決める)。
   - `P` の直下と相対の場所は今の読み方のまま (対象外の数が変わらないように)。
6. 上限は全体で今と同じ: 確かめる worktree は全部の場所で 50 (`MaxWorktrees`)、時間は全部で 1 秒。超えたものは `More`。
7. 同じフォルダを 2 つの場所から見つけたとき (`os.SameFile`) は、先のものだけ。
8. `Worktree.Dir`: 形 1・2 の直下と相対の場所は今と同じ `P` からの相対、絶対パスの場所はそのフォルダの絶対パス (形 3 と同じ)。見せるときは今の `shownDir` (絶対パスは名前だけ)。
9. `Worktrees.List` の並びは「場所の並び → 場所の中は名前順」。これを「探した順」と呼ぶ (5 章の選び方で使う)。

入り口: `Registry.RepoWorktrees(dir string, places Places)`・`CachedBook.Worktrees(path string, places Places)`・`RepoWorktrees(dir string, places Places, home, configDir string)`。`Folder.Worktrees` (古い `folders.toml`) は今のまま。

### 3.1 TUI と PR 予定

- `CrossServices.Worktrees`・`worktreeAt`・`StartBare` は、`e.Worktrees == ""` を `len(e.Worktrees) == 0` にして 3 章を呼ぶだけ。TUI の bare の worktree を選ぶ画面 (段 8) に、隣の worktree が出る。
- PR 予定 (`app.plannedWorktreesDir` → `plannedPlaces(reg, r) []string`): ふつうは項目の場所 (無ければ `[planned]`)、形 1・2 は項目の場所 (空でも `P` の直下を探す)、形 3 は項目の場所 (空なら無し)。`app.Worktrees` のポート (`PlannedRegistry.Worktrees(ctx, key string, places []string)`) と `app.RegisteredRepo.Worktrees []string` も並びにする。`HasPlanned` は `len(...) > 0`。
- 形 1・2 で今 `worktrees = ".worktrees"` を書いている登録は、`P` の直下の worktree も PR 予定と選ぶ画面に出るようになる (Issue のコメントのとおり)。`G/HEAD` の枝の worktree は今と同じく PR 予定から外す (`Planned()`)。
- MCP の守り (`MCPRepos.entryDirs`、mcp-repos design.md 6 章の 1): 項目の場所の並びをすべて「登録の中」に入れる。`P` の親を書いたときは、その下の `config.toml` への道筋も「中」になり、`[mcp] repos` を使わなくなる (守りが広がる向きなので、そのままにする)。保存のときに確認で知らせる (2 章)。docs にも書く。

## 4. MCP で bare の登録を開く

### 4.1 照らす順 (`MCPRepos.entry`)

今の順 (形 → 読み直し → ホーム → 許したか → `missing`) のあと、`ErrRepoBare` で断っていたところで、形を返すだけにする (`Found` に形が入っている)。`ErrRepoBare` は消す。

- `ReadOnly` (`get_status`・`list_approvals`・`open_approval_page`): bare でも今と同じ組み立てで読む (`FindRepo` の `G` から store を読むだけ、git なし)。枝は決めない。bare のときは `repoScoped{scope, bare: true}` にする (今の spec repo-scope のとおり、`list_approvals` の `web_path` を作らない)。`open_approval_page` は今の spec のとおり bare の登録を断る (横断の web は bare の段を開かないため。文は今の「scope が決まらない」のまま)。
- `Lookup` (git を動かす道具): `Lookup(ctx, repo string, t Target, write bool)`。ふつうの形は `t` を見ずに今と同じ。bare なら 4.2 で `W` を決めて 4.3 で開く。

```go
// Target is what a tool names of the branch to open a bare repository's worktree for.
type Target struct {
	Head   string // start_review の head
	PR     int    // start_review の pr (ほかの人の PR: 枝を決めない)
	Change string // 変更の id・ブランチの名前・pr:<番号>
	Thread string // スレッドの id (reply・mark_addressed・draft_reply)
}
```

### 4.2 開く worktree の決め方

1. 枝を決める (design-mcp.md 1 章の表):
   - `Head` があれば、その枝 (`ValidBranch` でなければ引数のエラー `ErrRepoBranchArg`)。
   - `PR` だけなら「ほかの人の PR」(手順 3 へ)。
   - `Change` か `Thread` があれば、store を読んで引く (4.4)。変更が `role: theirs` なら「ほかの人の PR」、`mine` ならその `head` の枝。
   - どれも無ければ `ErrRepoNeedsBranch` (引数のエラー)。
2. 形 3 で項目の場所が無ければ `ErrRepoNoPlace`。3 章で worktree を探す (`m.registry.Worktrees(e.Path, e.Worktrees)`)。探せない (`RepoError` など) ときは `ErrRepoUnavailable` にし、わけは標準エラーへ (今の `logOpen`)。
3. 選ぶ:
   - 自分の枝: `List` のうち `Branch` がその枝のもの。0 なら `ErrRepoNoWorktree`、2 以上なら `ErrRepoWorktreeTwice`。detached HEAD の worktree (`NoBranch`) は `List` に入らないので相手にならない。 0 で `More > 0` (上限か時間で探しきれなかった) なら `ErrRepoUnavailable` にし、標準エラーに「worktree を探しきれませんでした」を出す (無いと言い切らない)。
   - ほかの人の PR: `Head` (G/HEAD の枝) の worktree のうち探した順で最初のもの、無ければ `List` の最初、`List` が空なら `ErrRepoNoWorktree`。 変更の `head` (PR の枝の名前) の worktree は先に見ない: `FetchPR` も道具も作業ツリーを読まないので結果は同じで、PR の枝の名前が手元の別の枝と同じ名前でも取り違えず、席も 1 つにまとまる (Issue のコメントの 2 の「枝の worktree が無いときは」から変えた。9 章)。
4. `W` = `Dir` (相対なら `P` と結ぶ)。エージェントへの結果とエラーには `W`・`P`・枝の worktree の場所を入れない。

### 4.3 開き方

- `Open(ctx, W, WithEnv, WithCommonDir(f.Common), <開き方>, agent)`。開き方は今と同じ (`write` で `WithExistingOrNew`、ほかは `WithExistingOnly`。移さない)。TUI の `OpenWorktree` と同じく、git が答えた共通ディレクトリが `G` と違えば `ErrOtherCommonDir`、作業ツリーの確かめ (`checkOwnTree`) も今の `Open` のまま通る。どちらも `ErrRepoUnavailable` にする。
- 探してから開くまでのすり替え (W を別のリポジトリの worktree にする) は、`WithCommonDir(G)` と `checkOwnTree` が断る (TUI の「開く直前に探し直す」と同じ守り。MCP は呼び出しのたびに 3 章で探し直してから開く)。

### 4.4 変更とスレッドから枝を引く

- `Change`・`Thread` が来たとき、`G` の store を `store.OpenExisting(G)` で開き (作らない・移さない。無ければ `ErrRepoNoData`、版が違えば `ErrRepoOldStore`・`ErrRepoNewStore`)、読むだけの関数 `app.TargetOf(ctx, st ReadStore, change, thread string) (theirs bool, head string, err error)` で引いて閉じる。
  - `change` は今の `changeIDOf` と同じ決まり (id とその末尾 6 字・`pr:<番号>` (`LiveTheirs`)・ブランチの名前 (`LiveChangeByHead`))。git を読む「`ref` が空」の道は通らない (1 で `ErrRepoNeedsBranch` にしてある)。
  - `thread` はスレッドの変更を引く (`resolveID` の決まり)。
  - 見つからない・あいまいは今の道具のエラー (`ErrChangeNotFound`・`ErrAmbiguous`) のまま返す (エージェントが渡した値に対する今の文と同じ。パスを含まない)。
  - ブランチの名前で引いて変更が無いとき (`start_review` の前など) は、その名前を枝として手順 3 へ進む (開いたあとの道具が今と同じ「見つからない」を返す)。
- 同じ `scope` の席が開いていれば、その `Services` の store で引いてよい (開き直しを減らす。結果は同じ)。
- store の中身は信用しない: sandbox が store を書き換えて別の枝を引かせても、選べるのは 3 章で確かめた同じ `G` の worktree だけで、開くときの守りも同じ。ほかのリポジトリ・登録の外の場所には届かない。

### 4.5 開いた結果の使い回し (`m.seats`)

- 席の鍵を `ScopeKey` から「`ScopeKey` + `\x00` + `W` (リンクを解いた実体)」にする。ふつうの形は `W` を空にして今と同じ 1 席。
- 使い回す条件: 今の `G` の `os.SameFile` に加え、`W` のフォルダも開いたときと `os.SameFile` (付け替えられたら開き直し、前の席は今と同じく使い終わってから閉じる)。
- 1 つの `scope` で 4 席まで (`maxBareSeats`)。5 つ目を開くときは、最後に使った時刻が一番古い席を `retired` にする (使っている呼び出しが 0 になったら閉じる。今の `releaser`)。全体の上限は 100 × 4 + ホーム。
- 同じ store を 1 つのプロセスで 2 つ以上開くことになる。今も TUI と MCP は別プロセスで同じ store を開いて書いており、ロックは SQLite (WAL・`busy_timeout`) とファイルのロック (`send.lock` など) なので、プロセスの中で 2 つでも同じ。段 b の初めのテストで、2 席から同時に書いて壊れないことを確かめる (design-mcp.md 5 章)。
- 開くロック (`m.opening`) は今の `scope` ごとのまま (同じ `scope` の別の `W` も順に開く)。
- 席を退かせると、その `Services` の `app.Sync` がプロセスで覚えていたこと (前の読みの時刻・待つ時刻) が消え、`sync_reviews` の間隔は席ごとに数え直しになる。GitHub の読みの上限は `agent-sync.json` で数えるので、上限は越えない。

## 5. `list_repos` の `bare`

- 型も値も今のまま (`readmodel.MCPRepo.Bare`)。意味を「`repo` を渡すとき、git を動かす道具には `head` (`start_review`)・`change`・`thread` のどれかが要る」に変える。`schema_version` は 1。
- 道具の説明と `docs/mcp.md` の文だけを変える。枝や worktree の一覧は出さない (パスも git も読まない決まりのまま)。

## 6. 守り (まとめ)

| 心配 | 守り |
|---|---|
| sandbox が `G` を書き、`G/worktrees/*/gitdir` で登録の外の場所を worktree に見せる | 記録から探さない。探すのは利用者が登録に書いた場所 (と `P` の直下) だけ (9 章の 6) |
| 置き場所を sandbox が増やす | 置き場所は `repos.toml` (sandbox が書けない設定のフォルダ) にだけあり、MCP には書く口が無い |
| 親フォルダのほかのリポジトリを開かせる | 1 つずつ `worktreeBranch` で `G` と互いに指し合うかを `os.SameFile` で確かめる。ほかの `G` の worktree は外れる |
| 置き場所のリンクで別の場所に向ける | 絶対パスは `absPlace` (各段がリンクでない)、相対は 1 段ずつ Lstat。worktree のフォルダもリンクなら外す |
| ホーム・設定のフォルダを置き場所にする | `absPlace` が断る (形 3 と同じ) |
| store を書き換えて別の枝の worktree を選ばせる | 選べるのは確かめた同じ `G` の worktree だけ (4.4) |
| 探してから開くまでのすり替え | `WithCommonDir(G)`・`checkOwnTree` (4.3) |
| パスが漏れる | エラーは決まった文。開けないわけ (パスを含む) は標準エラーだけ。`list_repos` はパスを出さない |
| 読む量 | 置き場所 8・候補の確かめ 50・名前 10,000・1 秒 (3 章) |

## 7. TUI・CLI・MCP のそろい

| こと | TUI | CLI | MCP |
|---|---|---|---|
| 置き場所を書く | `p` (`,` で区切る) | `repos set-worktrees --repo <名前> <dir>...` | 無し (今と同じ。利用者が書く) |
| 置き場所を見る | `p` の入力欄の初めの値・登録の行 | `repos list --json` の `worktrees` (相対の最初の 1 つ)・`worktrees_absolute` (絶対パスが 1 つでもあれば) | 無し (パスを出さない) |
| bare の worktree を選んで開く | 選ぶ画面 (隣の worktree も出る) | 無し (CLI は worktree に `cd` して動かす。今と同じ) | `repo` + `head`・`change`・`thread` |
| PR 予定 | 横断の画面 | `status --planned` | `get_status {planned: true}` |

- `repos list --json` のキーは変えない (`worktrees` は今と同じ「相対の場所」の文字列で、並びの最初の相対のもの。`schema_version` も今のまま)。
- `cmd/yugao/parity_test.go` に「置き場所を書くのは TUI と CLI だけ (MCP は書かない)」の `why` を足す。

## 8. ほかの変更とのぶつかり

- `internal/workspace/worktrees.go`・`registry.go`・`app/planned.go`・`tui/cross_planned.go` を段 a が、`wire/mcp_repos.go`・`mcpserver/*.go` を段 b が触る。段 b は段 a の上に作る。
- 今動いている #187 以降の変更で、`MCPRepos` か `findWorktrees` を触るものがあれば、取り込む順はリーダーが決める。

## 9. 決まったこと (Issue のコメント) とこの設計で決めたこと

決まったこと:
1. 案 A。bare の登録 (形 1・2・3) でも `repo` を受け、git を動かす道具は `head`・`change` で枝を決め、その worktree を `wire.Open(W, WithCommonDir(G))` で開く。省けば引数のエラー。worktree が無ければ断り、パスを返さない (4 章)。
2. `start_review` の `pr` だけは、`G/HEAD` の枝の worktree、無ければ最初の worktree、それも無ければ断る (4.2 の 3)。ほかの人の PR の変更 (`draft_reply`・`propose_review` など) は「枝の worktree が無ければ同じ選び方」(下の「この設計で決めたこと」で変えた)。
3. `list_repos` の `bare: true` を残し、意味を変える。`schema_version` 1 (5 章)。
4. 同じ枝の worktree が 2 つなら断る。detached HEAD は相手にしない。形 3 で置き場所が無ければ断る。席は「共通ディレクトリ + worktree」(4.2・4.5)。
5. 登録の `worktrees` を複数に。形 1・2 は `P` の直下 + 書いた場所、絶対パスも効かせ、検査は形 3 のものを使い回す。入り口は CLI と TUI。TUI の選び方も同じ探し方 (1〜3 章)。
6. `git worktree list`・`G/worktrees/*/gitdir` から探さない。

この設計で決めたこと (Issue に無かったもの。design-mcp.md 6 章に、利用者に確かめたいものを挙げる):
- スレッドだけを受ける道具 (`reply`・`mark_addressed`・`draft_reply` の `thread`) は、`change` を足さずに store からスレッドの変更を引いて枝を決める (4.4)。
- ほかの人の PR の変更は、枝の worktree を先に見ずに、いつも `G/HEAD` → 探した順で最初 (4.2 の 3。結果が同じで、取り違えが無く、席がまとまるため)。
- 置き場所ごとの誤りは、その場所だけを外す (3 章の 2)。
- 置き場所を保存するとき、`config.toml` の道筋を含めば確認で知らせる。設定・state のフォルダを含む場所は断る (2 章)。
- 「名前順で最初」は「探した順で最初」(場所の並び → 名前順) にする (3 章の 9)。
- 置き場所は 8 か所まで。絶対パスの場所だけ、`.git` がファイルの名前を候補にして 10,000 件まで読む (3 章の 5)。
- ふつうの形は今のまま相対の 1 か所 (1 章)。
- 1 つの `scope` で 4 席まで (4.5)。
- 2 か所以上を保存するとき、古い yugao で読めなくなることを確認に出す (1 章)。
