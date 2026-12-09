# 設計 (bare の形): 4 つの形を見つけ、worktree を選んで入る (#110)

design.md の 2.1 章と design-tui.md の 3 章の中身。「P」は登録の `path` (bare の中で起動したときは design-tui.md 3.1 で G から決めたもの)、「G」は git の共通ディレクトリ (store は `G/yugao/yugao.db`)。

## 0. 形

| 形 | 並び | G | worktree の場所 |
|---|---|---|---|
| ふつう | `P/.git/` (フォルダ、bare でない) | `P/.git` | `P` (本流) と `P/<worktrees>` |
| 1 | `P/.git/` が bare (`core.bare = true`)、`P/main/` などが worktree | `P/.git` | `P` の直下 |
| 2 | `P/.bare/` が bare、`P/.git` が `gitdir: ./.bare` の gitfile | `P/.bare` | `P` の直下 |
| 3 | `P` (`name.git`) そのものが bare (ghq の `--bare`) | `P` | 利用者が `p` で決めた場所だけ |
| 4 | 上のどれかの worktree の中で開く | 上と同じ | — |

## 1. 見つけ方 (読むだけ、git を動かさない)

`P` を `Lstat` (シンボリックリンクでないディレクトリ・持ち主) してから、次の順に決める。外れたら「読めません」とわけ。

1. `P/.git` を `Lstat`:
   - **フォルダ**: `G = P/.git`。今の #15 の 4 章の確かめ (シンボリックリンクでない・持ち主・グループとほかの人が書けない・`commondir` がない) のまま。`G/config` (64 KiB まで、`include` をたどらない、今の `readGitHub` と同じ読み方) の `[core]` の `bare` が真なら形 1、ほかはふつう。真は git と同じく、値のない `bare`・`true`・`yes`・`on`・`1` (大文字小文字を問わない)。`[core]` に同じキーが 2 つあれば最後のもの。
   - **普通のファイル (gitfile)**: 1 KiB 以下・`gitdir: <p>` の 1 行。`<p>` を `filepath.Clean` したものが**相対で 1 つの要素** (`.bare`・`./.bare` はよい。`/` を含む・`..`・`.`・`.git`・絶対パスはだめ) のときだけ `Q = P/<p>` を見る (design.md 9 章の 12。これ以上はたどらない)。`Q` はシンボリックリンクでないフォルダ・持ち主・グループとほかの人が書けない・`commondir` がない・`Q/config` の `core.bare` が真。合えば形 2 で `G = Q`。ほかの gitfile (submodule・linked worktree・ほかを指すもの) は今までどおり候補にしない。
   - **シンボリックリンク・そのほか**: 断る (今のまま)。
2. `P/.git` が無い: `P` の名前が `.git` で終わり、`P/HEAD` (普通のファイル)・`P/objects`・`P/refs` (フォルダ) があり、`P/config` の `core.bare` が真なら形 3 で `G = P`。`commondir` があれば断る。
3. どの形でも `G/config` に `core.worktree` があれば断る (「core.worktree を使うリポジトリは扱いません」)。作業ツリーの場所を設定で変えられると、2 章の確かめが合わなくなるため。
4. `owner/name` を知るための `G/config` の読み (フォルダのタブ) は、今の `readGitHub` を `G` に向けるだけ。
5. 見つけたものは `workspace.Repo{Form, Dir: P, Common: G}`。store の確かめ (ADR 0106) は `G` に当てる。版の印 (`Stamp`) は `G/yugao/yugao.db` と `-wal`。

- フォルダのタブ (design-tui.md 1.2) の直下の探しも、同じ見つけ方を使う (形 1・2・3 も候補に出す)。
- 形 2 の gitfile は sandbox が書ける (`P` は作業する所)。たどる先を `P` の直下の 1 つに限るので、別のリポジトリの store を開かせることはできない。書き換えられても、`P` の直下の別の bare を指すだけ (それも同じ確かめを通る)。

## 2. worktree を見つける

今の cross-planned の 2 章 (`Lstat` と `.git`・`commondir`・`gitdir`・`HEAD` の小さな読み、`os.SameFile` で比べる、50 件・1 秒) を、「場所」と「G」を引数にして使い回す。変えるのは場所の決め方だけ。

| 形 | 場所 | 外すもの |
|---|---|---|
| ふつう | `P/<worktrees>` (今のまま) | — |
| 1 | `P` の直下 | `.git`・`.` で始まるもの |
| 2 | `P` の直下 | `.git`・`.bare` (gitfile のたどり先)・`.` で始まるもの |
| 3 | `p` で決めた絶対パスの直下 (2.1) | `.` で始まるもの |

- 各子 `W` は今と同じく、`W/.git` が `G/worktrees/<id>` を指し、その `commondir` が `G`、`gitdir` が `W/.git` に戻り、`HEAD` が名前の決まりに合うものだけ。`G/worktrees/*` の記録からはたどらない (design.md 9 章の 13)。記録だけ書き足しても、場所の外の worktree は出ない。
- worktree を選ぶ画面 (design-tui.md 3 章) と PR 予定は、同じ結果を使う。
- 形 1・2 で登録の `worktrees` (や `[planned]` の既定ではなく項目の値) を書いたときは、その値が勝つ (`.` の代わりに `P/<worktrees>` を探す)。`[planned]` の既定は、形 1・2 には当てない (既定は `.`)。

### 2.1 形 3 の場所

- 形 3 の worktree は bare の外のどこにでも置けるので、場所は利用者が `p` で決めた絶対パスだけにする。決めていなければ、worktree を選ぶ画面に「worktree の場所が決まっていません (p で決めてください)」。
- 値: 絶対パス・`Clean` と同じ・ホーム・`/`・設定のフォルダとその中・ghq の root そのものでない。読むときに各要素を `Lstat` (シンボリックリンクでないフォルダ・持ち主)。

## 3. PR 予定 (#65)

- 場所は 2 章の表。形 1・2 は登録の `worktrees` が無くても `.` (P の直下) を既定にする。
- bare には本流の作業ツリーが無いので、代わりに **`G/HEAD` が指すブランチ** (ふつうは既定のブランチ、256 バイト以下・`ref: refs/heads/<b>`) の worktree を出さない。`G/HEAD` を読めなければ、すべての worktree を出す。
- 決め方 (自分の変更の無いブランチ)・上限・始める流れは cross-planned のまま。始めるときに入る worktree は、その PR 予定の行の worktree。

## 4. 開く (形 4 と、選んで入るとき)

### 4.1 `gitrepo`

- `Open(dir)`: 今の「共通ディレクトリが bare なら断る」を、「`dir` が作業ツリーの中にないなら断る」に変える。`git rev-parse --is-inside-work-tree` (dir で) が `true` なら、共通ディレクトリが bare でも開く。`false`・失敗なら `ErrBare` (文は「bare のリポジトリです。worktree の中で開いてください」)。
- `Locate(dir)`: 作業ツリーの外で、共通ディレクトリが bare (`--is-bare-repository` が `true`) なら `ErrBare` でなく `Location{Bare: true, Common}` を返す (TUI の振り分けのため)。ふつうのリポジトリの `.git` の中 (作業ツリーの外だが bare でない) は今までどおりの失敗 (「作業ツリーの中で開いてください」) で、bare の文にしない。CLI・MCP は `Bare` を今の `ErrBare` と同じに断る。
- そのほかの git の動かし方 (`--git-dir=G`、環境を外す、上限) は変えない。bare の `G` でも、ref・object・`merge-base`・差分は同じに動く。

### 4.2 `wire`

- `Open` の #54 の確かめ (`checkOwnTree`: worktree の `.git` が `G/worktrees/<id>` を指し、そこが戻る) は linked worktree のものをそのまま使う。形 1・2・3 の worktree はどれも linked worktree なので、足すものはない。
- 横断の画面から入るとき: 見せた `G` と、git が答えた共通ディレクトリを比べる (`WithCommonDir`、今のまま)。選んだ worktree を 2 章で確かめ直してから `wire.Open(W, WithCommonDir(G), WithoutMigrate())`。
- store の場所の確かめ (`internal/store/location.go`、ADR 0106) は、`G` の名前を問わない (`.git`・`.bare`・`name.git`)。種類・持ち主・権限の確かめは同じ。「bare なら断る」を外す。
- 承認の鍵の結び付き (`approvalkey.New(..., top, G)`) は、今の linked worktree と同じ (変えない)。
- `.git` の名前を前提にしている所: `internal/store/existing.go` の `placeError(".git", …)` の文は `G` の名前 (`.bare`・`name.git`) で出す。`internal/wire/registered.go` の `filepath.Base(r.common) != ".git"` は段 4 で登録の照らしに置き換える。`internal/workspace/scan.go` の `CheckRepo` は B の 1 章の見つけ方に置き換える (段 2)。

### 4.3 作業ツリーの要る操作

| 操作 | bare の worktree の中 |
|---|---|
| 一覧・概要・差分・スレッド | 同じ (コミットの間の差分で、作業ツリーを読まない) |
| 自分の変更を始める (`N`・`start_review`) | 同じ (今の worktree のブランチ) |
| PR を出す (push・作成) | 同じ (`git -C <worktree>` の push と remote の読み) |
| 早送り (ADR 0110) | 同じ。ブランチがどの worktree にあるかの `worktree list` には、bare そのものの組 (`bare` の行、ブランチなし) が入るので、ブランチのない組を飛ばすことをテストで確かめる |
| ほかの人の PR の取り込み (`FetchPR`) | 同じ (一時の bare に fetch し、pack を `G` に移す) |
| `yugao web`・承認 | 同じ |

- 作業ツリーなしに開くこと (design.md 9 章の 11 の B) はしないので、作業ツリーの要らない操作を選び分ける仕組みは作らない。

### 4.4 remote-tracking の ref がない bare

`git clone --bare` (ghq の `--bare` も) は `remote.origin.fetch` を書かず、`refs/remotes/origin/*` が無い。今の `gitrepo` は既定のブランチを `refs/remotes/origin/HEAD` から (無ければ `main`) 決め、base を `refs/remotes/origin/<base>` (無ければ `refs/heads/<base>`) で読むので、そのままでは既定のブランチと差分の基点がずれる。

- 既定のブランチ: `refs/remotes/origin/HEAD` が無く、共通ディレクトリが bare なら、`G/HEAD` の `ref: refs/heads/<b>` を使う (段 1)。
- base: `refs/remotes/origin/<base>` が無いときに `refs/heads/<base>` を使うのは今のまま。ただし bare で `remote.origin.fetch` が無いときは、リポジトリの画面の上に「この bare には remote-tracking の ref がありません。base は手元のブランチで読みます (base を出した worktree で git pull --ff-only、出していなければ git fetch origin <base>:<base> で進めます)」を 1 度出し、概要の base の行に「手元のブランチ」の印を付ける。yugao は refspec を書き足さない (利用者のリポジトリの設定を変えないため)。
- PR を出すときの承認の指紋の base (`TrackingOID`) と merge-base も、refspec の無い bare では手元のブランチだけを読む (push が残した `refs/remotes/<remote>/<b>` は fetch で進まないので読まない)。
- PR を出したあとの照合・ほかの人の PR の取り込みは GitHub と一時の bare から読むので、影響しない。

## 5. テスト

- `gitfixture` に形 1・2・3 と、それぞれの worktree 2 つを作る関数を足す (`git clone --bare` を refspec を足さずにそのまま使う・`git worktree add`、一時のフォルダ)。既定のブランチが `G/HEAD` から決まり、`refs/remotes` の無いときの base の知らせが出ることを確かめる。`core.bare` の書き方 (`yes`・値なし・`0`) も。
- 見つけ方: 4 つの形とふつうが正しく分かれる。形 2 の gitfile が `../other/.bare`・`/abs`・`sub/dir`・`.git`・シンボリックリンクの `.bare`・ほかの人の持ち物・`core.bare` の無い `.bare` を指すときは断る。`core.worktree` を断る。`include` の先の `core.bare` は読まない。
- worktree: 形 1・2 で `P` の直下の worktree が出て、`.git`・`.bare` は出ない。別のリポジトリの `G` を指す gitfile、記録だけ書き足したもの、形 3 で場所を決めていないものは出ない。PR 予定に `G/HEAD` のブランチが出ない。
- 開く: 形 1・2・3 の worktree の中で TUI・CLI (`review list`・`status`)・MCP (`get_status`) が開き、store が `G/yugao/yugao.db` にできる (2 つの worktree から開いて同じ store)。bare の中 (作業ツリーなし) では CLI・MCP が「worktree の中で」で止まり、`G/yugao` はできない。
- 早送り・PR を出す・取り込みを、形 1 の worktree で (偽の GitHub と一時の bare の remote で) 1 本ずつ。
