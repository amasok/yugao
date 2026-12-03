# ADR 0106: レビューのデータはリポジトリごとに、git の共通ディレクトリの下の SQLite に置く

- 状態: 提案 (ユーザーの決定: 保存先はリポジトリごと)
- 日付: 2026-12-04
- 関係: [ADR 0100](0100-local-first-approval-gate.md)、asagao の `internal/store`

## 背景

- ローカルのレビューのデータ (変更・スレッド・コメント・送り出し) を置く場所が要る。候補は 2 つあった。
  - A. 利用者ごとに 1 つ: `$XDG_DATA_HOME/yugao/yugao.db`。リポジトリを横断して一覧にできる。
  - B. リポジトリごと: `$(git rev-parse --git-common-dir)/yugao/yugao.db`。
- ユーザーは B を選んだ。データがそのリポジトリと一緒にあり、worktree をいくつ切っても 1 つの store を共有できる。
- TUI と MCP サーバー (エージェントごとに 1 プロセス) が同時に読み書きする。

## 決めたこと

1. **B: リポジトリごとに 1 つの SQLite**。置き場所は `<共通ディレクトリ>/yugao/yugao.db`。共通ディレクトリは `git rev-parse --path-format=absolute --git-common-dir` で求め、`filepath.EvalSymlinks` で実体のパスにする。同じリポジトリの worktree はすべて同じ store を使う。
2. **作業ツリーのあるリポジトリだけ**。`git rev-parse --is-bare-repository` が真なら「作業ツリーのあるリポジトリで使ってください」で断る (第 1 段階は bare を扱わない)。submodule は、それ自身の共通ディレクトリ (`<親>/.git/modules/<名前>`) の下に別の store を持つ (submodule は別のリポジトリとして扱う)。
3. **権限とシンボリックリンク**: `yugao/` は 0700、`yugao.db` とロック・写しのファイルは 0600 で作る。開く前に `os.Lstat` で、`yugao/` と `yugao.db` がシンボリックリンクでないこと、持ち主が今の利用者であること、`yugao/` の権限が 0700 より広くないことを確かめ、違えば開かずに理由を出す (別の場所への書き込みや、他の利用者の書き込みを防ぐ)。
4. **リポジトリの識別は store の中に 1 行で持つ**。表 `repo_meta` に GitHub の `owner/name` (remote の URL から読む) と push に使う remote の名前を持つ。リポジトリをまたぐ表 (`repos`) は作らず、変更はリポジトリの id を持たない。
5. **SQLite は asagao と同じ作り**: modernc.org/sqlite (cgo なし)、WAL、`busy_timeout`、`_txlock=immediate`、移行は `migrations []string` を末尾に足し `PRAGMA user_version` で数える、移行の前に `VACUUM INTO` で `yugao/backups/` に写しを取る、新しい版のストアは断る。読む TEXT を termsafe に通すドライバーの包み (asagao の `termsafe_driver.go`) を持ってくる。
6. **送り出しのロック**: `yugao/send.lock` の排他ロックで、送るのを 1 つのプロセスだけにする。
7. **設定は利用者ごとのまま**: `$XDG_CONFIG_HOME/yugao/config.toml`。`internal/xdg` を使うのは設定の置き場所だけ。
8. **将来の Web UI**: 利用者の設定に並べたリポジトリのパスから、各リポジトリの store を開いて読む (いまは作らない)。

## 理由

- データがリポジトリの中 (`.git` の下) にあると、どのリポジトリのレビューかが置き場所で決まり、識別の決まり (remote の URL・パス) を store の外で持たなくてよい。同じリポジトリの別の clone は別の store になるので、「別の clone の ref を読む」問題も起きない。
- 共通ディレクトリの下に置くと、worktree で実装するエージェントと、ルートで開いた TUI が同じ store を見る。
- `.git` の下は `git clean`・`git gc` で消えず、コミットにも入らない。

## 結果

- **clone を消すとレビューのデータも消える** (`.git` ごと)。残したいときは、消す前に `.git/yugao/` を写す。
- リポジトリを横断する一覧はない。TUI は起動したディレクトリのリポジトリの変更だけを出す。
- 共通ディレクトリを書けない場所 (読み取りだけのマウントなど) では使えない。そのときは理由を出して止める。
- テストは一時ディレクトリに作ったリポジトリだけを使い、利用者のリポジトリの `.git/yugao` を開かない (土台の CLAUDE.md の store の場所の記述は、段 1 で直す)。
- エージェントの許可の設定で、`.git/yugao/` への直の書き込みを確認つきにすることを勧める ([ADR 0101](0101-actor-by-entry-point.md) の結果)。
