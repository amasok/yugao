# ADR 0106: レビューのデータはリポジトリごとに、git の共通ディレクトリの下の SQLite に置く

- 状態: 採用 (ユーザーの決定: 保存先はリポジトリごと)
- 日付: 2026-12-04
- 関係: [ADR 0100](0100-local-first-approval-gate.md)、asagao の `internal/store`

## 背景

- ローカルのレビューのデータ (変更・スレッド・コメント・送り出し) を置く場所が要る。候補は 2 つあった。
  - A. 利用者ごとに 1 つ: `$XDG_DATA_HOME/yugao/yugao.db`。リポジトリを横断して一覧にできる。
  - B. リポジトリごと: `$(git rev-parse --git-common-dir)/yugao/yugao.db`。
- ユーザーは B を選んだ。データがそのリポジトリと一緒にあり、worktree をいくつ切っても 1 つの store を共有できる。
- TUI と MCP サーバー (エージェントごとに 1 プロセス) が同時に読み書きする。

## 決めたこと

1. **B: リポジトリごとに 1 つの SQLite**。置き場所は `<共通ディレクトリ>/yugao/yugao.db`。共通ディレクトリは `git rev-parse --path-format=absolute --git-common-dir` (git 2.31 以上) で求め、`filepath.EvalSymlinks` で実体のパスにする。同じリポジトリの worktree はすべて同じ store を使う。
2. **git の環境変数で置き場所をずらさない**。yugao が git を呼ぶときは、`GIT_DIR`・`GIT_COMMON_DIR`・`GIT_WORK_TREE`・`GIT_NAMESPACE`・`GIT_OBJECT_DIRECTORY`・`GIT_ALTERNATE_OBJECT_DIRECTORIES`・`GIT_INDEX_FILE`・`GIT_EXTERNAL_DIFF` を環境から外す。置き場所と ref の読み先は、起動したディレクトリだけで決まる。
3. **作業ツリーのあるリポジトリだけ**。共通ディレクトリで `git --git-dir=<共通ディレクトリ> rev-parse --is-bare-repository` が真なら (bare のリポジトリに worktree をつないだ構成も含む)、「作業ツリーのあるリポジトリで使ってください」で断る (第 1 段階は bare を扱わない)。
   - **0113 で変えた** (ghq-anywhere の design-bare.md 4 章、#110): 断るのは起動した場所が作業ツリーの外のとき (`git rev-parse --is-inside-work-tree` が真でない) だけにした。bare のリポジトリにつないだ worktree の中では開き、store は共通ディレクトリ (bare のフォルダ。名前は `.git`・`.bare`・`<name>.git` を問わない) の下に置く。bare のリポジトリの中では「bare のリポジトリです。worktree の中で開いてください」で断る (ふつうのリポジトリの `.git` の中は、今までどおり作業ツリーの確かめで断る)。remote-tracking の ref のない bare (`git clone --bare`) では、既定のブランチを bare の `HEAD` から読み、base は手元のブランチで読むことを知らせる (refspec は書き足さない)。submodule は、それ自身の共通ディレクトリ (`<親>/.git/modules/<名前>`) の下に別の store を持つ (submodule は別のリポジトリとして扱う)。
4. **権限とシンボリックリンク**: `yugao/` と `yugao/backups/` は 0700、`yugao.db`・`-wal`・`-shm`・ロック・写しのファイルは 0600 で作る (`VACUUM INTO` の写しは作ったあとに 0600 に chmod する)。開く前に `os.Lstat` で次を確かめ、違えば開かずに理由を出す。
   - 共通ディレクトリ: 持ち主が今の利用者で、グループとほかの人の書き込み権がない (`mode & 0022 == 0`)。git の `safe.directory` の設定に関わらず確かめる。
   - `yugao/`: シンボリックリンクでないディレクトリで、持ち主が今の利用者で、`mode & 0077 == 0`。
   - `yugao.db` (あれば): シンボリックリンクでない普通のファイルで、持ち主が今の利用者。
   - 開いたあとに `yugao/` と `yugao.db` をもう一度 `os.Lstat` し、`os.SameFile` で開く前と同じものか確かめる (確かめてから開くまでの間のすり替えを見つける)。違えば閉じて断る。
5. **リポジトリの識別は store の中に 1 行で持つ**。表 `repo_meta` に GitHub の `owner/name` (remote の URL から読む) と push に使う remote の名前を持つ。書くのは最初の `start_review` のときの 1 回だけで、あとから書き換えない。そのあと remote の URL が別の `owner/name` を指していたら、確認の画面を開かない (「remote が始めたときと違います」)。リポジトリをまたぐ表 (`repos`) は作らず、変更はリポジトリの id を持たない。
6. **SQLite は asagao と同じ作り**: modernc.org/sqlite (cgo なし)、WAL、`busy_timeout`、`_txlock=immediate`、移行は `migrations []string` を末尾に足し `PRAGMA user_version` で数える、移行の前に `VACUUM INTO` で `yugao/backups/` に写しを取る、新しい版のストアは断る。読む TEXT を termsafe に通すドライバーの包み (asagao の `termsafe_driver.go`) を持ってくる。
7. **送り出しのロック**: `yugao/send.lock` の排他ロックで、送るのを 1 つのプロセスだけにする。
8. **設定は利用者ごとのまま**: `$XDG_CONFIG_HOME/yugao/config.toml`。`internal/xdg` を使うのは設定の置き場所だけ。
9. **将来の Web UI**: 利用者の設定に並べたリポジトリのパスから、各リポジトリの store を開いて読む (いまは作らない)。

## 理由

- データがリポジトリの中 (`.git` の下) にあると、どのリポジトリのレビューかが置き場所で決まり、識別の決まり (remote の URL・パス) を store の外で持たなくてよい。同じリポジトリの別の clone は別の store になるので、「別の clone の ref を読む」問題も起きない。
- 共通ディレクトリの下に置くと、worktree で実装するエージェントと、ルートで開いた TUI が同じ store を見る。
- `.git` の下は `git clean`・`git gc` で消えず、コミットにも入らない。

## 結果

- **clone を消すとレビューのデータも消える** (`.git` ごと)。残したいときは、消す前に `.git/yugao/` を写す。
- リポジトリを横断する一覧はない。TUI は起動したディレクトリのリポジトリの変更だけを出す。→ #15 で、リポジトリでないフォルダで開くと、ホストに登録したリポジトリの store を読むだけで開いて一覧にする横断の画面を足した ([ADR 0111](0111-cross-repo-view.md))。store はリポジトリごとのまま。
- 共通ディレクトリを書けない場所 (読み取りだけのマウントなど) や、グループで共有する設定 (`core.sharedRepository=group` などで `.git` をグループが書ける) のリポジトリでは使えない。そのときは理由を出して止める。
- エージェントの環境に `GIT_DIR` などがあっても、yugao はそれを使わない。
- テストは一時ディレクトリに作ったリポジトリだけを使い、利用者のリポジトリの `.git/yugao` を開かない (土台の CLAUDE.md の store の場所の記述は、段 1 で直す)。
- エージェントの許可の設定で、`.git/yugao/` への直の書き込みを確認つきにすることを勧める ([ADR 0101](0101-actor-by-entry-point.md) の結果)。
