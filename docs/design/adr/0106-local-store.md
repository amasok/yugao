# ADR 0106: レビューのデータは利用者ごとに 1 つの SQLite に置き、リポジトリを横断して読めるようにする

- 状態: 提案
- 日付: 2026-12-04
- 関係: [ADR 0100](0100-local-first-approval-gate.md)、asagao の `internal/store`

## 背景

- ローカルのレビューのデータ (変更・スレッド・コメント・送り出し) を置く場所が要る。候補は 2 つ。
  - A. 利用者ごとに 1 つ: `$XDG_DATA_HOME/yugao/yugao.db` (既定 `~/.local/share/yugao/yugao.db`)。
  - B. リポジトリごと: `$(git rev-parse --git-common-dir)/yugao/yugao.db`。
- 将来の Web UI は asagao と yugao を横断して見る。TUI でも「自分の番のレビューの一覧」をリポジトリを横断して見たい。
- TUI と MCP サーバー (エージェントごとに 1 プロセス) が同時に読み書きする。

## 決めたこと

1. **A: 利用者ごとに 1 つの SQLite**。表はリポジトリ (`repos`) を持ち、変更はリポジトリに属する。リポジトリは GitHub の `owner/name` (remote の URL から読む) で識別し、GitHub の remote がなければ git の共通ディレクトリの絶対パスで識別する。同じリポジトリの複数の clone・worktree は同じリポジトリとして扱い、手元のパスは「最後に使ったパス」として持つ。
2. **SQLite は asagao と同じ作り**: modernc.org/sqlite (cgo なし)、ファイルは 0600、WAL、`busy_timeout`、`_txlock=immediate`、移行は `migrations []string` を末尾に足し `PRAGMA user_version` で数える、移行の前に `VACUUM INTO` で写しを取る、新しい版のストアは断る。読む TEXT を termsafe に通すドライバーの包み (asagao の `termsafe_driver.go`) を持ってくる。
3. **送り出しのロック**: 送るのは 1 つのプロセスだけ。`yugao.db.send.lock` の排他ロックで守る。

## 理由

- 1 つにすると、リポジトリを横断する一覧と将来の Web UI が、1 つのファイルを読むだけで済む。
- B は clone を消すとデータも消える点で分かりやすいが、横断して読むには全リポジトリを探す必要がある。worktree の共通ディレクトリの扱いも、A なら識別の決まり 1 つで済む。
- asagao と同じ作りなら、移行・写し・termsafe のドライバーを持ってこられる。

## 結果

- clone を消してもデータが残る。`yugao repo forget <owner/name>` (第 1 段階では作らない) で消せるようにするのは、要る人が出てから。
- エージェントの許可の設定で、DB のファイルへの直の書き込みを確認つきにすることを勧める ([ADR 0101](0101-actor-by-entry-point.md) の結果)。
