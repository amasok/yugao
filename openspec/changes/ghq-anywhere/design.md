# 設計: どこからでも横断の画面、owner から探して登録、bare の形 (#114・#110)

#15 の design (`openspec/changes/archive/2026-12-05-cross-repo-view/design.md`、以下「#15 の n 章」)、cross-planned、cross-organize の上に、変えるところだけを書く。GitHub の読み方と `ghq get` は design-github.md (以下「G の n 章」)、TUI の画面は design-tui.md (以下「T の n 章」)、CLI と MCP は design-cli.md、bare の形は design-bare.md (以下「B の n 章」)。

## 0. 方針

1. **登録はホストに全体で 1 つ**。sandbox が書けない `$XDG_CONFIG_HOME/yugao/` に置き、フォルダとリポジトリの中には何も置かない (ADR 0111 の 2 を変えない)。
2. **場所は登録するときに決め、読むときは確かめるだけ**。登録は `owner/name` と、登録するときに ghq の root から引いた実体のパスを持つ。読むとき (横断の画面・`status`・MCP の照らし) は `Lstat` で確かめるだけで、ghq も環境も読まない。リポジトリの中の値 (`.git/config` など) から場所を決めない。
3. **探す・一覧にするのは読むだけ** (#15 の 4・5 章のまま)。git を動かさず、store を作らない・移さない。gitfile をたどるのは、bare の形 2 の 1 段だけ (B の 1 章)。
4. **取ってくるのは利用者が確かめたときだけ**。TUI と、端末の CLI だけ。MCP からは取ってこない・登録しない。
5. **cross-organize の段・絞り込み・チームの分けをそのまま使う**。この変更で足すのは、行の状態 (手元にない・bare) と登録の画面と worktree を選ぶ画面だけ。

## 1. 登録 (`repos.toml`)

### 1.1 形

```toml
# yugao が横断の画面の a / x / p と yugao repos で書き換える。手で直してもよい (書き換えるとコメントは消える)。
version = 1

[planned]
worktrees = ".worktrees"      # PR 予定の場所の既定 (リポジトリの中の相対パス)。無ければ既定なし

[[repo]]
github = "acme/api"
path = "/home/me/ghq/github.com/acme/api"   # 登録するときに引いた実体のパス

[[repo]]
github = "acme/infra"
path = "/home/me/ghq/github.com/acme/infra" # bare の形 1・2 (worktrees の既定は「.」、B の 2 章)

[[repo]]
github = "acme/web"            # path なし = 手元にない (取ってくるまで)

[[repo]]
github = "acme/api"
path = "/home/me/work/api"     # 同じ github の 2 つ目の clone (別の項目)

[[repo]]
path = "/home/me/src/notes"    # GitHub でないもの (ほかの人の PR・自分の PR の取り込みは読まない)
```

- `github` か `path` の少なくとも 1 つ。`github` は今の `ValidGitHub` に加えて、名前が `.git` で終わらない (大文字小文字を問わず。形 3 の `name.git` と取り違えないため)。項目の鍵は `path` (なければ `github`)。同じ `path` は最初の 1 つだけを使う。同じ `github` でも `path` が違えば別の項目 (行の名前は 2.2)。`path` のない同じ `github` は 1 つだけ。
- 2 つの項目の `path` が同じ共通ディレクトリ (`os.SameFile`) になるときは、どちらも「同じリポジトリが 2 つ登録されています」として読まず、MCP の照らし (design-cli.md 1 章) でも断る。
- `path`: 絶対パスで `filepath.Clean` と同じ、ホーム・`/`・設定のフォルダとその中でない。読むときに #15 の 4 章 (B の 1 章で広げたもの) で確かめる。
- `worktrees`: 相対なら今の `ValidWorktrees` (要素 1〜3、`.git` でない) か `.`。絶対パスは形 3 だけ (B の 3 章)。
- 上限: 1,000 件 (超えたものは読まず「登録の n 件を読めませんでした」に数える)、ファイル 1 MiB。読み書きの守り (シンボリックリンク・持ち主・権限・ロック・一時ファイルからの rename・0600) は今の `folders.toml` と同じ (`internal/workspace` の `readFile`・`writeFile`・`lockFile` を使い回す)。
- 設定のフォルダが、登録したリポジトリのどれか (組み立てたパス) の中にあるときは、登録を使わない (#15 の 3.2 と同じ)。

### 1.2 手元の場所 (ghq、登録するときだけ)

- ghq を引くのは、TUI の登録 (`a`)・「手元にありません」の行・取ってきたあと、CLI の `repos add`・`repos get` だけ。横断の画面の一覧・`status`・MCP は `path` を確かめるだけで、ghq を動かさず `GHQ_ROOT`・PATH を読まない (GUI から起動した MCP サーバーと TUI で答えが変わらないため)。
1. root: `ghq root --all` の出力 (G の 5 章で動かす)。どの行も絶対パス・実体のパスにでき・ディレクトリ・持ち主が今の利用者・グループとほかの人が書けない、のものだけを使う。ghq がないときは ghq と同じ決まり (`GHQ_ROOT` → `git config --global --get-all --path ghq.root` → `~/ghq`) で決める (9 章の 15)。
2. `o/n` の場所: すべての root で `<root>/github.com/<o>/<n>` と `<root>/github.com/<o>/<n>.git` (ghq の `--bare`、形 3) を見る。`github.com`・`<o>` もシンボリックリンクでないディレクトリ・持ち主。
3. 大文字小文字: そのままの綴りで無ければ、`<root>/github.com` と `<root>/github.com/<o>` を 2,000 件まで読み、大文字小文字を問わずに合うものを使う。
4. 見つかったものが 1 つならその実体のパスを `path` に書く。2 つ以上なら利用者が選ぶ (T の 1.3、「2 か所にあります」)。無ければ `path` なしで書く (行は「手元にありません」)。
5. 見つけたパスは、#15 の 4 章 (B の 1 章) の確かめに通ったものだけを使う。通らなければ「読めません」とわけを出す。
- `path` が消えた・すり替わったときは、その行は「読めません」(ghq で探し直さない)。`x` で外して登録し直す。

### 1.3 今の登録から移す (9 章の 3)

- `repos.toml` が無い間は、`folders.toml` から作った登録を**読むだけで**使う。フォルダ (100 まで) の登録したリポジトリ (100 まで) ごとに、`github` (あれば) と `path = <フォルダの実体>/<名前>` の項目を作り、フォルダの `worktrees` を項目の `worktrees` に写す。同じ `path` は 1 つ。上限は 1,000 件で、100 × 100 の 10,000 件は収まらない。
- 初めて書くとき (`a`・`x`・`p`・`yugao repos add` など): `repos.toml` のロックの中で、`repos.toml` がまだ無いことを確かめ、`folders.toml` を**読み直して**移したものを作り直し、それに書き込みを当てて `repos.toml` を作る。`folders.toml` は書き換えない・消さない。
- **移せないものがあるときは、知らせずに書かない**。次のどれかなら、書く前に「folders.toml の n 件を移せません」とわけごとの数を出し、`y` のときだけ移せるものだけで書く (`n` なら何も書かない。CLI は端末で同じ確かめ)。
  - `folders.toml` が使えない (シンボリックリンク・持ち主・権限・1 MiB を超える・TOML でない・設定のフォルダがフォルダの中)。
  - 1,000 件を超える分、新しい決まりに合わない項目 (`.git` で終わる `github` など)、同じ `path`。
- 横断の画面の上に、移したものを使っている間だけ「folders.toml の登録 n 件を使っています (まだ repos.toml はありません)」、使えないときは「folders.toml を使えません (わけ)」と出す。`repos.toml` ができたあとは `folders.toml` を読まない。
- 古い yugao は `folders.toml` を読み続けるので、そのまま動く (新しい登録は古い yugao に出ない。古い yugao で足した登録は、`repos.toml` ができたあとは新しい yugao に出ない。docs に書く)。

## 2. 起動の振り分けと横断の画面

### 2.1 どこで何を開くか

| 起動した場所 | git の答え | 開くもの |
|---|---|---|
| ふつうのリポジトリの作業ツリー・linked worktree | 作業ツリーの中 | そのリポジトリの画面 (今のまま) |
| bare につないだ worktree (形 4) | 作業ツリーの中・共通ディレクトリが bare | そのリポジトリの画面 (B の 4 章)。store は bare のフォルダの下 |
| bare の中・その入れ物 (形 1・2 の `repo/`、`repo/.git`、`repo/.bare`、形 3 の `repo.git`) | bare・作業ツリーなし | worktree を選ぶ画面 (T の 3 章、登録していない bare・`safe.bareRepository` は T の 3.1)。`esc` で全体の横断の画面 |
| リポジトリの外 (どこでも) | リポジトリではない | 全体の横断の画面 |
| リポジトリの中の下のフォルダで、直下にリポジトリがあるもの (dotfiles のホーム) | 作業ツリーの中 | 全体の横断の画面 (今の「直下にリポジトリがあれば横断」を残す。上のリポジトリの `.git/yugao` は作らない) |
| git の失敗 (git がない・`safe.directory`・時間切れ) | — | わけを出して止まる (今のまま) |

- 全体の横断の画面は、どこで開いても同じ (9 章の 4)。起動したフォルダでは絞らない。絞るのは cross-organize の `r`・`u`・`/`。
- `wire.Locate` の `Place` に `Bare` (共通ディレクトリ) を足す。`gitrepo.Locate` が bare のときに `ErrBare` でなく共通ディレクトリを返すようにする (B の 4 章)。
- CLI (`review` など) と MCP は、bare の中 (作業ツリーなし) では今までどおり止まる。文は「bare のリポジトリです。worktree の中で動かしてください」に変える。

### 2.2 横断の画面

```
 yugao  登録 12 件 (~/.config/yugao/repos.toml)                       取り込み 3 分前
 ────────────────────────────────────────────────────────────────────────────────────
 ▾ 自分の変更 2
 ▶  api            add-cache          あなたの番      返事がまだ 1
    infra          fix-12             エージェントの番
 ▾ PR 予定 1
    infra          feat-x             worktree feat-x
 ▾ ほかの人の PR 4
    …
 ▾ リポジトリ 4
    acme/web       手元にありません            enter で取ってくる
    other/web      データなし
    notes          変更なし
    legacy         読めません: .git がシンボリックリンク
 ────────────────────────────────────────────────────────────────────────────────────
 (キーの案内は cross-organize のものに a 登録・x 外す・p PR 予定の場所を足す。T の 5 章)
```

- 段・見出し・折り畳み・絞り込みは cross-organize のまま。足すのは「リポジトリ」の段 (今の状態の行) の 2 つの状態: 「手元にありません」(`github` があり、1.2 で見つからない) と、bare の印 (`bare・worktree n`)。
- 行の名前: 登録の `name` (`github` の `/` のあと、`path` だけなら最後の要素)。同じ名前が 2 つ以上あるときは、その行だけ `owner/name` で、同じ `github` が 2 つなら `owner/name (~/work/api)` と場所を足す。cross-organize の `r` の鍵・`status --repo` は登録の鍵 (1.1) にする。
- 「手元にありません」の行は store も worktree も読まない。ほかの人の PR と自分の PR は GitHub から読めるので、ほかの段には出る (取り込みは store がないので何もしない)。
- 一番上は起動したフォルダでなく、登録の数と置き場所。`Upper` (上のリポジトリの名前) は今のまま、dotfiles のときだけ出す。

### 2.3 状態の行の `enter`

T の 2 章。「手元にありません」は取ってくる確かめ、bare は worktree を選ぶ画面、「データなし」は確かめてから store を作って開く (#114 の「選んで登録すると開ける」のため。9 章の 17)。

## 3. 登録の画面 (`a`) と worktree を選ぶ画面

T の 1・3・4 章。GitHub のタブ (owner を打って読む。入力欄と一覧のフォーカスでキーを分ける)・フォルダのタブ (今の #15 の 8.2)・worktree を選ぶ画面 (store の状態ごとの入り方)・`x`・`p`・`P`。

## 4. CLI と MCP にそろえる (9 章の 14)

全体の登録を CLI の `yugao status`・`yugao repos` でも読み書きし、MCP は `get_status` が bare の worktree でも動く。登録・検索・取ってくる道具は MCP に足さない (エージェントにほかのリポジトリを見せない ADR 0111 の決まり)。表と決まりは design-cli.md。

## 5. 層

- `internal/workspace`: `registry.go` (`repos.toml` の読み書き・`folders.toml` からの移し・1.2 の場所)、`forms.go` (B の 1 章の形の見つけ方)、`worktrees.go` を B の 2・3 章に広げる。`Folder` は 3.2 のフォルダのタブにだけ残す。
- `internal/ghq` (新): `ghq root --all` と `ghq get` のコマンドを組み立てる (G の 4・5 章)。動かすのは root だけで、`get` は `*exec.Cmd` を作って返し、TUI は `cmd/yugao` が `tea.ExecProcess` で、CLI はその場で動かす。import してよいのは `internal/wire` だけ。
- `internal/github`・`internal/ghsync`: owner のリポジトリの読み (`repos.go`、G の 1 章)。
- `internal/app`: `Registration` の項目に `Key`・`Name`・`Path`・`Form` (`normal`・`bare`・`missing`)、`RepoSearch` (読みの間隔と上限)。`Folders` のポートは `Registry` に名前を変える。
- `internal/gitrepo`: bare につないだ worktree を開く (B の 4 章)。
- `internal/archtest/rules_test.go` に `internal/ghq` を足す。

## 6. 文の組 (i18n、#46)

- 足す人向けの文は、どのパッケージでも組 (`i18n.New`・`NewN`・`Errorf`) で書く。TUI の組は新しいファイル `internal/tui/cross_registry_text.go` にまとめ、cross-organize の `cross_organize_text.go` と i18n の段 10 の移しとは混ぜない。
- 件数を持つ文 (「archived n 件を隠しています」「登録の n 件を読めませんでした」) は `NewN`。状態 (`missing`・`bare`) は値で分け、文で分岐しない。JSON のキーと値・コマンドとフラグの名前は組にしない。
- GitHub から来た名前・説明・エラーは termsafe を通してから組に渡す。

## 7. 上限 (まとめ)

| もの | 上限 |
|---|---|
| 登録 | 1,000 件・1 MiB |
| owner の読み | 1 回 100 件 × 10 ページ (1,000 件)、同じ owner は 60 秒あける (G の 2 章) |
| ほかの人の PR の読み (横断の画面) | 1 巡で 100 リポジトリ (10 回の問い合わせ) まで。それより多いときは、前に読んだのが古いものから順に回す。1 時間に使う点は 1,500 まで (`rateLimit` の cost を足す。超えたら「この 1 時間の読みを使い切りました」と出して次の時間まで読まない) |
| `status --reviews` (リポジトリの外) | 1 回で 100 リポジトリまで (超えた数を `reviews.more_repos` に)。エージェントの読みの回数 (1 時間 30 回) は、GraphQL の問い合わせ 1 回を 1 と数える |
| ghq の root | 出力 64 KiB・16 行・5 秒 |
| 大文字小文字の読み | フォルダごとに 2,000 件 |
| worktree | リポジトリごとに 50 件・1 秒 (今のまま) |
| `ghq get` | 時間の上限は置かない (利用者が Ctrl-C でやめる)。1 GiB を超えるものはもう一度確かめる (G の 3 章) |

## 8. 段階 (1 段で 1 PR)

| 段 | 中身 | 主なファイル | Issue | 順 |
|---|---|---|---|---|
| 1 | bare につないだ worktree で開く (形 4)。bare の中の文。既定のブランチを `G/HEAD` から (B の 4.3) | `internal/gitrepo/repo.go`・`locate.go`・`text.go`、`internal/store/existing.go`、`internal/wire/wire.go`・`registered.go` | #110 | cross-organize と並行 |
| 2 | `repos.toml`・移し・ghq の root・形の見つけ方・worktree を広げる (入り口にはつながない) | `internal/workspace/registry.go`・`forms.go`・`scan.go`・`worktrees.go`、`internal/ghq` (root)、`internal/archtest` | #114・#110 | cross-organize と並行 |
| 3 | 起動の振り分けと全体の横断の画面 (`wire`・`app` を登録に)。TUI は状態の行・名前・上の行だけ | `internal/wire/enter.go`・`cross.go`、`internal/app/cross*.go`、`cmd/yugao/tui.go`、`internal/tui/cross_view.go` | #114 | cross-organize の段 7 のあと |
| 4 | `status` と MCP の照らしを全体の登録に、ADR 0113 と文書 | `internal/wire/status.go`・`status_reviews.go`・`registered.go`、`internal/cli/status.go`、`internal/mcpserver` (説明)、`docs/` | #114 | 段 3 のあと |
| 5 | owner のリポジトリを読む・GitHub の読みの点の上限と休みの分け合い (7 章) | `internal/github/repos.go`・`internal/ghsync/repos.go`・`others.go`・`internal/app/repos.go`・`cross*.go`・`internal/readmodel/repos.go`、`fakegithub` | #114 | 段 4 のあと |
| 6 | CLI の `yugao repos` と `ghq get` | `internal/cli/repos.go`・`cmd/yugao`・`internal/wire/repos.go`・`internal/ghq/get.go` | #114 | 段 5 のあと |
| 7 | TUI の登録の画面・取ってきて開く流れ・「データなし」を開く | `internal/tui/cross_register.go`・`cross_registry_text.go`・`cross_view.go`、`cmd/yugao/tui.go` | #114 | 段 6 のあと |
| 8 | TUI の worktree を選ぶ画面・bare の中での起動・PR 予定の bare の形・`p`/`P` | `internal/tui/cross_worktree.go`・`cross_planned.go`、`cmd/yugao/tui.go`、`internal/wire/enter.go` | #110 | 段 7 のあと |

- 段 1・2 は cross-organize とほぼ別のファイルなので並行してよい (段 1 の `internal/store/existing.go` は cross-organize の段 6 も触るが、直す箇所は離れている。後から取り込む方が合わせる)。段 3〜8 は `internal/tui/cross*.go`・`internal/app/cross*.go`・`internal/ghsync/others.go`・`fakegithub`・`internal/cli/status.go` を触るので、cross-organize の段 7 を取り込んだあとに順に (9 章の 16)。
- i18n の段 8・10・11 (cross-organize の段 7 のあと) とは、この変更の段 3〜8 と同じファイルを触る。どちらを先にするかはリーダーが決める。この変更の新しい文はすべて組なので、どちらが先でも書き直しは要らない。
- 文書: 段 1 で `docs/requirements.md` 7 章 (bare を範囲に)・ADR 0106 の 3 (bare を断る) を「0113 で変えた」に、段 4 で ADR 0113 を書き ADR 0111 の 1・2・3・8・9 を「0113 で変えた」にする。各段で `docs/tui.md`・`docs/cli.md`・`docs/mcp.md` のうち変えたものと英語版。

## 9. 決めること

選択肢のうち A がおすすめ。

1. **登録の置き場所と形**: A 新しい `repos.toml` に `owner/name` で全体 1 つ (ghq の外と GitHub でないものだけ `path`) / B `folders.toml` に全体の節を足す (フォルダごとの登録も残す)。
2. **手元の場所の引き方**: A 登録するときに `ghq root --all` と `github.com/<owner>/<name>` の決まった並びから引いて実体のパスを書き、読むときは `Lstat` で確かめるだけ / B 読むたびに `ghq list -p` の出力から探す (遅く、MCP と TUI で PATH・環境が違うと答えが変わる)。
3. **今の登録からの移し方**: A `repos.toml` が無い間は `folders.toml` から読むだけで作り、初めて書くときに読み直して書き出す。移せないものがあれば数とわけを見せて確かめる (`folders.toml` は残す) / B 初めて開いたときに確かめの画面を出して移す。
4. **リポジトリの外で開いたとき**: A どこでも全部を出す (絞るのは `r`・`/`) / B 起動したフォルダの下のものに初めから絞る。
5. **owner の読み方**: A `repositoryOwner.repositories` を 100 件ずつ 1,000 件まで読み、名前の絞りは手元で / B GitHub の検索 (`search`) で名前ごとに問い合わせる (1 分 30 回の上限が近い)。
6. **archived**: A 隠して件数を出し、`.` で出す (登録はできる) / B ほかと同じに並べる。
7. **`ghq get` の動かし方**: A 端末を ghq に渡す (`$EDITOR` と同じ。進みは ghq の出力、Ctrl-C でやめる、パスフレーズの問いも出る) / B 裏で動かし、画面に進みを出して `esc` でやめる。
8. **clone の URL**: A yugao が確かめた `owner/name` から `https://github.com/<o>/<n>` (設定で ssh) を組んで渡す / B `owner/name` をそのまま ghq に渡す (ghq の決まりで URL になる)。
9. **clone で動くもの**: A `--no-recursive` で submodule を取らず、ほかは利用者の git の設定のまま (フックは clone されない。LFS は利用者が入れたもの) / B 加えて LFS も止める (`GIT_LFS_SKIP_SMUDGE=1`、取ったあと手で `git lfs pull`)。
10. **大きさ**: A 確かめの画面に GitHub の `diskUsage` を出し、1 GiB を超えるものはもう一度確かめる / B 出すだけ。
11. **bare に入るとき**: A worktree を選ぶ画面 (1 つならそのまま入る) / B 作業ツリーなしで開き、作業ツリーの要らない操作だけにする。
12. **形 2 の gitfile**: A `repo/.git` の gitfile は、`repo` の直下の 1 つのフォルダ (`.bare` など) を指すときだけたどる / B たどらず、形 2 は扱わない。
13. **形 3 の worktree の場所**: A 利用者が `p` で決めた場所だけ (絶対パスも可) / B `repo.git/worktrees/*/gitdir` の記録をたどる。
14. **TUI・CLI・MCP のそろえ方**: A design-cli.md の表のとおり (CLI に `yugao repos`、書く操作は誤って動かさないよう端末で確かめる。MCP は `get_status` が bare でも動き、登録・検索・取ってくる道具は足さない。MCP は sandbox の中のエージェントにも出るので、ほかのリポジトリを見せない ADR 0111 の決まりを守る) / B 登録・検索・取ってくるのは TUI だけ。
15. **gh・ghq がないとき**: A gh がなければ GitHub のタブだけ断り (フォルダのタブと `owner/name` の手打ちは使える)、ghq がなければ ghq と同じ決まりで root を決めて、取ってくるのだけ断る / B どちらかがなければ全体の登録を使わず、今のフォルダごとの横断の画面のまま。
16. **段の順**: A 段 1・2 は cross-organize と並行、段 3〜8 は cross-organize の段 7 のあと / B cross-organize がすべて終わってから段 1 から。
17. **「データなし」の行の `enter`**: A 確かめてから store を作って開く (PR 予定の始め方と同じ作り方) / B 今のまま入らずに案内だけ (エージェントが始めるのを待つ)。
