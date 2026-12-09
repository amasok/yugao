# 設計: どこからでも横断の画面、owner から探して登録、bare の形 (#114・#110)

#15 の design (`openspec/changes/archive/2026-12-05-cross-repo-view/design.md`、以下「#15 の n 章」)、cross-planned、cross-organize の上に、変えるところだけを書く。GitHub の読み方と `ghq get` は design-github.md (以下「G の n 章」)、CLI と MCP は design-cli.md、bare の形は design-bare.md (以下「B の n 章」)。

## 0. 方針

1. **登録はホストに全体で 1 つ**。sandbox が書けない `$XDG_CONFIG_HOME/yugao/` に置き、フォルダとリポジトリの中には何も置かない (ADR 0111 の 2 を変えない)。
2. **パスは名前から組み立てて毎回確かめる**。登録は `owner/name` を持ち、パスは ghq の root から組み立て、`Lstat` で確かめる。リポジトリの中の値 (`.git/config` など) から場所を決めない。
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
github = "acme/api"           # ふつうはこれだけ。手元の場所は ghq の root から組み立てる

[[repo]]
github = "acme/infra"
worktrees = "."               # このリポジトリだけの PR 予定の場所 (bare の形 1・2 は「.」が既定、B の 3 章)

[[repo]]
github = "acme/legacy"
path = "/home/me/work/legacy" # ghq の外に置いたもの (今の登録から移したものなど)

[[repo]]
path = "/home/me/src/notes"   # GitHub でないもの (ほかの人の PR・自分の PR の取り込みは読まない)
```

- `github` か `path` の少なくとも 1 つ。`github` は今の `ValidGitHub` に加えて、名前が `.git` で終わらない (大文字小文字を問わず。形 3 の `name.git` と取り違えないため)。同じ `github` (大文字小文字を問わず) と同じ `path` は最初の 1 つだけを使う。
- `path`: 絶対パスで `filepath.Clean` と同じ、ホーム・`/`・設定のフォルダとその中・ghq の root そのものでない。読むときに実体のパスにして #15 の 4 章 (B の 1 章で広げたもの) で確かめる。
- `worktrees`: 相対なら今の `ValidWorktrees` (要素 1〜3、`.git` でない) か `.`。絶対パスは形 3 だけ (B の 3 章)。
- 上限: 500 件 (超えたものは読まず「登録の n 件を読めませんでした」に数える)、ファイル 1 MiB。読み書きの守り (シンボリックリンク・持ち主・権限・ロック・一時ファイルからの rename・0600) は今の `folders.toml` と同じ (`internal/workspace` の `readFile`・`writeFile`・`lockFile` を使い回す)。
- 設定のフォルダが、登録したリポジトリのどれか (組み立てたパス) の中にあるときは、登録を使わない (#15 の 3.2 と同じ)。

### 1.2 手元の場所 (ghq)

1. root: `ghq root --all` の出力 (G の 5 章で動かす)。どの行も絶対パス・実体のパスにでき・ディレクトリ・持ち主が今の利用者・グループとほかの人が書けない、のものだけ、出た順に使う。ghq がないときは ghq と同じ決まり (`GHQ_ROOT` の環境変数 → `git config --global --get-all --path ghq.root` → `~/ghq`) で決める (9 章の 15)。読むのはプロセスごとに 1 回。
2. `github = "o/n"` の場所: root ごとに `<root>/github.com/<o>/<n>`、なければ `<root>/github.com/<o>/<n>.git` (ghq の `--bare`、形 3)。`github.com`・`<o>` もシンボリックリンクでないディレクトリ・持ち主。最初に見つかったものを使う (9 章の 2)。
3. 大文字小文字: そのままの綴りで無ければ、`<root>/github.com` と `<root>/github.com/<o>` を 2,000 件まで読み、大文字小文字を問わずに合うものが 1 つだけのときに使う (2 つ以上なら「同じ名前のフォルダが 2 つあります」)。
4. 見つからなければ、行の状態は「手元にありません」(2.3)。`path` があればそれだけを使い、ghq は見ない。
5. 見つけたパスは、#15 の 4 章 (B の 1 章) の確かめに通ったものだけを使う。通らなければ「読めません」とわけを出す。

### 1.3 今の登録から移す (9 章の 3)

- `repos.toml` が無い間は、`folders.toml` から作った登録を**読むだけで**使う。フォルダ (100 まで) の登録したリポジトリ (100 まで) ごとに、`github` (あれば) と `path = <フォルダ>/<名前>` の項目を作り、フォルダの `worktrees` を項目の `worktrees` に写す。`path` が 1.2 で組み立てた場所と同じものは `path` を落とす。同じ `github` は最初の 1 つ。
- 初めて書くとき (`a`・`x`・`p`・`yugao repos add` など) に、ロックの中で `repos.toml` がまだ無いことを確かめ直してから、移したものに書き込みを当てて `repos.toml` を作る。`folders.toml` は読むだけで書き換えない・消さない。
- 横断の画面の上に、移したものを使っている間だけ「folders.toml の登録 n 件を使っています (まだ repos.toml はありません)」と出す。`repos.toml` ができたあとは `folders.toml` を読まない。
- 古い yugao は `folders.toml` を読み続けるので、そのまま動く (新しい登録は古い yugao に出ない)。

## 2. 起動の振り分けと横断の画面

### 2.1 どこで何を開くか

| 起動した場所 | git の答え | 開くもの |
|---|---|---|
| ふつうのリポジトリの作業ツリー・linked worktree | 作業ツリーの中 | そのリポジトリの画面 (今のまま) |
| bare につないだ worktree (形 4) | 作業ツリーの中・共通ディレクトリが bare | そのリポジトリの画面 (B の 4 章)。store は bare のフォルダの下 |
| bare の中・その入れ物 (形 1・2 の `repo/`、`repo/.git`、`repo/.bare`、形 3 の `repo.git`) | bare・作業ツリーなし | worktree を選ぶ画面 (3.3)。`esc` で全体の横断の画面 |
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
 enter 入る  a 登録  x 外す  p PR 予定の場所  g 読み直す  r リポジトリ  / 絞る  ? ヘルプ
```

- 段・見出し・折り畳み・絞り込みは cross-organize のまま。足すのは「リポジトリ」の段 (今の状態の行) の 2 つの状態: 「手元にありません」(`github` があり、1.2 で見つからない) と、bare の印 (`bare・worktree n`)。
- 行の名前: 登録の `name` (`github` の `/` のあと、`path` だけなら最後の要素)。同じ名前が 2 つ以上あるときは、その行だけ `owner/name` で出す (`acme/web` と `other/web`)。cross-organize の `r` の鍵・`status --repo` は登録の鍵 (`github`、なければ `path`) にする。
- 「手元にありません」の行は store も worktree も読まない。ほかの人の PR と自分の PR の取り込みは GitHub から読めるので、ほかの段には出る (取り込みは store がないので何もしない)。行の `enter` は取ってくる確かめ (G の 3 章)。
- 一番上は起動したフォルダでなく、登録の数と置き場所。`Upper` (上のリポジトリの名前) は今のまま、dotfiles のときだけ出す。

### 2.3 状態の行の `enter`

| 行 | 動き |
|---|---|
| 手元にありません | 取ってくる確かめ (G の 3 章)。取ってきたあとは「データなし」の行になる |
| bare | worktree を選ぶ画面 (3.3) |
| データなし・版が違う・読めません・変更なし | 今のまま (#15 の 8.3) |

## 3. 登録の画面 (`a`) と worktree を選ぶ画面

### 3.1 GitHub のタブ

```
 リポジトリを登録する   [GitHub]  フォルダ                            選んだもの 2
 owner: acme▏                                                    (enter で GitHub から読む)
 ────────────────────────────────────────────────────────────────────────────────────
   [x] acme/api          手元           private
 ▶ [x] acme/web          —              12 MB
   [ ] acme/infra        手元 (bare)
   [ ] acme/big-data     —              3.2 GB   fork
       acme/docs         登録済み
 ────────────────────────────────────────────────────────────────────────────────────
   acme の 184 件 (更新の新しい順)  archived 7 件を隠しています (. で出す)
 tab フォルダ  space 選ぶ  enter 登録する  / 名前で絞る  g 読み直す  esc やめる
```

- 入力欄に owner (org か利用者) を打って `enter` で、G の 1 章で読んで並べる。`owner/name` を打てば、そのリポジトリ 1 つを読む。入力欄の初めの値は、起動したフォルダが `<ghq の root>/github.com/<owner>/…` の下ならその owner、ほかは空。
- 印: `手元` (1.2 で見つかり #15 の 4 章に通る)・`手元 (bare)`・`—` (手元にない、大きさを出す)・`読めません`・`登録済み` (選べない)。`private`・`internal`・`fork`・`archived` は GitHub の値。archived は初めは隠して件数を出し、`.` で出す (9 章の 6)。
- `/` は読んだものの中を名前で絞る (GitHub に問い合わせない)。
- `enter`: 選んだものがすべて手元にあれば、そのまま登録して横断の画面に戻る。手元にないものがあれば、G の 3 章の確かめを出す (`y` 登録して取ってくる・`r` 登録だけ・`n` やめる)。
- gh がない・トークンがないときは、入力欄の下に「GitHub から読めません (gh auth login)」と出し、フォルダのタブと `owner/name` の手打ちの登録 (読まずに登録する。手元にあるかの印だけ出す) は使える。

### 3.2 フォルダのタブ

今の #15 の 8.2 の画面 (起動したフォルダの直下を `Lstat` で探す)。登録は `github` (`.git/config` から読んだ値、`path` が 1.2 の場所と同じなら `github` だけ) と、そうでなければ `path` で書く。bare の形の候補も出す (B の 1 章)。ghq の外のリポジトリや GitHub でないリポジトリは、ここから登録する。

### 3.3 worktree を選ぶ画面

```
 infra (acme/infra) の worktree を選ぶ                                         bare
 ────────────────────────────────────────────────────────────────────────────────────
 ▶ main        main            既定のブランチ
   feat-x      feat-x
   fix-12      fix-12          変更 1
 ────────────────────────────────────────────────────────────────────────────────────
   対象外 1 件 (gitfile が別のリポジトリを指す など)
 enter 開く  esc 戻る
```

- 横断の画面の bare の行の `enter` と、bare の中で起動したとき (2.1) に出す。worktree は B の 2 章で見つけたものだけ。1 つだけのときは出さずにそのまま入る。無いときは入らず「worktree がありません (git worktree add で作ってください)」。
- 初めのカーソル: このプロセスで前に開いた worktree → bare の `HEAD` が指すブランチの worktree → 1 つ目。
- `enter` で、その worktree で開いたのと同じ組み立て (B の 4 章、共通ディレクトリは見せたもの) でリポジトリの画面に入る。`esc` で戻ると、横断の画面 (bare の中で起動したときは全体の横断の画面)。
- 自分の変更の行・PR 予定の行の `enter` は、その変更・ブランチの worktree があればそこで入り、なければこの画面を出す。

### 3.4 `x`・`p`

- `x`: 確かめてから `repos.toml` から外す。取ってきたフォルダも store も消さない (「フォルダは消えません」と出す)。
- `p`: 行のリポジトリの PR 予定の場所 (`worktrees`) を入力欄で決める。空にするとその項目の値を消し、`[planned]` の既定に戻る。`P` (shift) で既定の値を決める。形 3 だけ絶対パスを受け付ける (B の 3 章)。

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
| 登録 | 500 件・1 MiB |
| owner の読み | 1 回 100 件 × 10 ページ (1,000 件)、同じ owner は 60 秒あける (G の 2 章) |
| ghq の root | 出力 64 KiB・16 行・5 秒 |
| 大文字小文字の読み | フォルダごとに 2,000 件 |
| worktree | リポジトリごとに 50 件・1 秒 (今のまま) |
| `ghq get` | 時間の上限は置かない (利用者が Ctrl-C でやめる)。1 GiB を超えるものはもう一度確かめる (G の 3 章) |

## 8. 段階 (1 段で 1 PR)

| 段 | 中身 | 主なファイル | Issue | cross-organize と |
|---|---|---|---|---|
| 1 | bare につないだ worktree で開く (形 4)。bare の中の文 | `internal/gitrepo/repo.go`・`locate.go`・`text.go`、`internal/wire/wire.go`・`registered.go`、`internal/store/location.go` | #110 | 並行してよい |
| 2 | `repos.toml`・`folders.toml` からの移し・ghq の root・形の見つけ方・worktree を広げる (入り口にはつながない) | `internal/workspace/registry.go`・`forms.go`・`worktrees.go`、`internal/ghq` (root)、`internal/archtest` | #114・#110 | 並行してよい |
| 3 | owner のリポジトリを読む (`github`・`ghsync`・`app.RepoSearch`・`readmodel`) | `internal/github/repos.go`・`internal/ghsync/repos.go`・`internal/app/repos.go`・`internal/readmodel/repos.go` | #114 | 並行してよい |
| 4 | 起動の振り分けと全体の横断の画面 (`wire`・`app` を登録に、`status`・`registeredRepo`)。TUI は状態の行と名前だけ | `internal/wire/enter.go`・`cross.go`・`status.go`・`status_reviews.go`・`registered.go`、`internal/app/cross*.go`、`cmd/yugao/tui.go`、`internal/tui/cross_view.go` | #114 | cross-organize の段 7 のあと |
| 5 | CLI の `yugao repos` (list・search・add・remove・set-worktrees・get) と `ghq get` | `internal/cli/repos.go`・`cmd/yugao`・`internal/wire/repos.go`・`internal/ghq/get.go` | #114 | 段 4 のあと |
| 6 | TUI の登録の画面 (GitHub・フォルダのタブ)・取ってくる流れ・「手元にありません」の行 | `internal/tui/cross_register.go`・`cross_registry_text.go`・`cross_view.go`、`cmd/yugao/tui.go` | #114 | 段 5 のあと |
| 7 | TUI の worktree を選ぶ画面・bare の中での起動・PR 予定の bare の形・`p`/`P` | `internal/tui/cross_worktree.go`・`cross_planned.go`、`cmd/yugao/tui.go`、`internal/wire/enter.go` | #110 | 段 6 のあと |

- 段 1〜3 は cross-organize と別のファイルなので、並行して取り込んでよい (段 1 の `wire.go` は cross-organize が触らない)。段 4〜7 は `internal/tui/cross*.go`・`internal/app/cross*.go`・`internal/cli/status.go` を触るので、cross-organize の段 7 を取り込んだあとに順に (9 章の 16)。
- i18n の段 8・10・11 (cross-organize の段 7 のあと) とは、この変更の段 4〜7 と同じファイルを触る。どちらを先にするかはリーダーが決める。この変更の新しい文はすべて組なので、どちらが先でも書き直しは要らない。
- 各段で `docs/tui.md`・`docs/en/tui.md` (段 1・4・5 は `docs/cli.md`・`docs/mcp.md` と英語版、段 4 で ADR 0113 を書き、ADR 0111 の 1・2・3・9 を「0113 で変えた」にする。`docs/requirements.md` 7 章の「bare での利用」を範囲に入れる) を直す。

## 9. 決めること

選択肢のうち A がおすすめ。

1. **登録の置き場所と形**: A 新しい `repos.toml` に `owner/name` で全体 1 つ (ghq の外と GitHub でないものだけ `path`) / B `folders.toml` に全体の節を足す (フォルダごとの登録も残す)。
2. **手元の場所の引き方**: A `ghq root --all` と `github.com/<owner>/<name>` の決まった並びから組み立てて `Lstat` で確かめる / B `ghq list -p` の出力から探す (ghq の下を全部たどるので遅く、出力の信用が要る)。
3. **今の登録からの移し方**: A `repos.toml` が無い間は `folders.toml` から読むだけで作り、初めて書くときに書き出す (`folders.toml` は残す) / B 初めて開いたときに確かめの画面を出して移す。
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
14. **TUI・CLI・MCP のそろえ方**: A 4 章の表のとおり (CLI に `yugao repos`、書く操作は端末で確かめる。MCP は `get_status` が bare でも動き、登録・検索・取ってくる道具は足さない。エージェントにほかのリポジトリを見せない ADR 0111 の決まりのため) / B 登録・検索・取ってくるのは TUI だけ。
15. **gh・ghq がないとき**: A gh がなければ GitHub のタブだけ断り (フォルダのタブと `owner/name` の手打ちは使える)、ghq がなければ ghq と同じ決まりで root を決めて、取ってくるのだけ断る / B どちらかがなければ全体の登録を使わず、今のフォルダごとの横断の画面のまま。
16. **段の順**: A 段 1〜3 は cross-organize と並行、段 4〜7 は cross-organize の段 7 のあと / B cross-organize がすべて終わってから段 1 から。
