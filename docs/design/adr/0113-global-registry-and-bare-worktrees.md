# ADR 0113: 横断の画面を全体の登録 (`repos.toml`) に広げ、bare の形と worktree を扱う

- 状態: 採用 (Issue #114・#110、`openspec/changes/archive/2026-12-14-ghq-anywhere/`。設計は利用者が承認した)
- 日付: 2026-12-10
- 関係: [ADR 0100](0100-local-first-approval-gate.md)・[0106](0106-local-store.md) (の 3 を決め直した)・[0110](0110-fast-forward-without-repo-commands.md)・[0111](0111-cross-repo-view.md) (の 1・2・3・8・9 を決め直した)

## 背景

- ADR 0111 の横断の画面は、起動したフォルダの直下にあるリポジトリだけ (`folders.toml`) を出し、`.git` がフォルダのふつうの clone だけを扱っていた。
- `ghq root --all` が複数の root を持つ環境や、ghq の外の作業フォルダ、まだ手元に clone していないリポジトリをまとめて見たい要望がある (#114)。また、MCP サーバーと TUI の間で `PATH` や `GHQ_ROOT` の違いによって見え方がずれると、登録の照らし合わせが壊れる。
- `git clone --bare` や `ghq get --bare` に `git worktree add` で複数の作業ツリーを並べる使い方 (形 1・2・3 とその worktree の形 4) でも yugao を使いたい要望がある (#110)。

## 決めたこと

1. **起動の振り分け (ADR 0111 の 1 を変えた)**: リポジトリの外のどのフォルダで TUI を開いても（また上がリポジトリでも直下にリポジトリがあるフォルダなら）、起動したフォルダで絞らずに全体の横断の画面を開く。bare のリポジトリの中（作業ツリーなし）で開いたときは worktree を選ぶ画面を開き、`esc` で全体の横断の画面へ移れる。作業ツリーの中（bare につないだ worktree の形 4 を含む）では、そのリポジトリの画面を開く。
2. **ホストに全体の登録 `repos.toml` を 1 つ持つ (ADR 0111 の 2 を変えた)**: `$XDG_CONFIG_HOME/yugao/repos.toml`（1,000 件・1 MiB まで、0600）に、`github` (`owner/name`、`.git` で終わらない) と登録時に `ghq` の root から引いた実体の絶対パス `path`（手元にないものはなし）、項目ごとの `worktrees` と既定 `[planned] worktrees` を持つ。`repos.toml` が無い間は既存の `folders.toml` を読むだけで使い、初めて書くときにロックの中で `folders.toml` を読み直して移す（`folders.toml` は書き換えず残す）。読むとき（横断の画面・`yugao status`・MCP の照らし合わせ）は `Lstat` で確かめるだけで、`ghq` も `GHQ_ROOT` も `PATH` も読まない。2 つの項目の `path` が同じ共通ディレクトリ（`os.SameFile`）になるときは、どちらも読まず照らし合わせでも断る。
3. **CLI と MCP の照らし合わせ (ADR 0111 の 2・8 を変えた)**: `yugao status` はリポジトリの外では全体の登録を `mode: "folder"` で出し、手元にない登録は `status: "missing"`、bare は `bare: true` を付け、`--repo` は登録の鍵または重ならない名前を受ける。`yugao repos`（`list`・`search` と端末で確認する `add`・`remove`・`set-worktrees`・`get`）を加え、MCP には登録・検索・取ってくる道具を出さない（`get_status` の説明にもその旨を書く）。`get_status`・`status`・`start_review {pr}` の「登録したリポジトリか」の判定 (`wire.registeredRepo`) は、作業ツリーの確認 (`checkOwnTree`) のうえで、サーバーの共通ディレクトリが登録のどれかの `path` を確かめた共通ディレクトリと `os.SameFile` で一致するか（1 件だけ。2 件が同じ共通ディレクトリなら断る）に改め、bare の worktree の中でも登録した `owner/name` を読めるようにした。
   - **0115 で変えた** ([ADR 0115](0115-mcp-allowed-repos.md)、#170): `get_status` などの MCP の道具は、利用者が `[mcp] repos` で許したリポジトリも `repo` で読む。リポジトリの外で `repo` を省いた `get_status` は、許したもの全部を `mode: "folder"` で読む。`status --json` の `repos[]` に `scope` が付く (CLI も)。
4. **bare の 4 つの形と store の置き場所 (ADR 0106 の 3 と ADR 0111 の 3 を変えた)**: 形 1（`P/.git/` が `core.bare = true`）・形 2（`P/.git` が `P` 直下の 1 要素のディレクトリ `.bare` 等を指す gitfile で、それ以上たどらない）・形 3（`name.git` そのものが bare）を見分け、いずれの `G/config` も `include` をたどらず 64 KiB までで `core.bare` を読み、`core.worktree` は断る。形 4（作業ツリーの中）では共通ディレクトリが bare でも開き、store は `G/yugao/yugao.db` に置く。remote-tracking の ref のない bare では既定ブランチを `G/HEAD` から読み、base は手元のブランチを使うことを知らせる。
5. **owner からの検索・`ghq get` と読みの上限 (ADR 0111 の 8 を変えた)**: 登録画面の GitHub タブと `yugao repos search` は `repositoryOwner` を 100 件 × 10 ページまで読み、手元にないものは利用者が確認したときだけ端末を `ghq` に渡して `ghq get --no-recursive` で取ってくる（TUI と端末の CLI だけ）。`yugao status --reviews` は 1 回 100 リポジトリまで（超えた数を `reviews.more_repos` に出す）とし、エージェントの読みの回数（`$XDG_STATE_HOME/yugao/agent-sync.json`、1 時間 30 回）は GraphQL の問い合わせ 1 回を 1 として数える。横断の画面のほかの人の PR の読みも 1 巡 100 リポジトリ・1 時間 1,500 点の枠で回す。
6. **worktree の扱い (ADR 0111 の 9 を変えた)**: PR 予定と worktree を選ぶ画面の探索場所は、`repos.toml` の項目ごとの `worktrees` と `[planned] worktrees` で決め、形 1・2 は既定を `.`（`P` 直下）、形 3 は `p` で決めた絶対パスだけを使う。bare では `G/HEAD` が指すブランチを PR 予定から外し、行や bare の中の起動から worktree を選んで確かめ直したうえで `G` を照合してその worktree で開く。

## 理由

- 場所を登録時にだけ `ghq` で引いて実体のパスで書き、読むときは `Lstat` だけにすると、GUI から起動した MCP サーバーと端末の TUI / CLI で `PATH` や `GHQ_ROOT` の差による食い違いが起きず、毎回 `ghq` プロセスを動かす遅延も避けられる。
- `registeredRepo` を `os.SameFile` による共通ディレクトリの照合にすると、`.git` 以外の名前（`.bare`・`name.git`）や bare の worktree でも登録と安全に結び付き、未登録の同じ `owner/name` の別 clone や 2 項目が同じ共通ディレクトリを指す細工を確実に断れる。
- 形 2 の gitfile のたどり先を `P` 直下の 1 要素に限り、形 3 の worktree も利用者が決めた絶対パスの中だけを探すことで、sandbox が `.git` や `worktrees/*/gitdir` を書き換えて別のリポジトリの store や作業ツリーを開かせる道を作らない。
- `status --reviews` に 100 リポジトリの上限と GraphQL 問い合わせごとの計数を設けると、登録が増えてもトークンの消費を 1 時間 30 回の枠内に抑えられる。

## 結果

- ADR 0111 の 1・2・3・8・9 と ADR 0106 の 3 は、この ADR の決めに置き換わる。store は引き続きリポジトリごとの `<共通ディレクトリ>/yugao/yugao.db` とし、ホストの設定を sandbox に渡さない前提（ADR 0100）も変わらない。
- `folders.toml` のみを読み書きする古い yugao と並行して使う場合、`repos.toml` を作ったあとは双方の変更が相手に見えない（利用者の案内文書に書く）。

## 追記: worktree の置き場所を複数にした (#188、2026-12-15)

- 登録の `worktrees` を 8 か所までの並びにした (1 つなら今までどおり文字列で書く)。形 1・2 は `P` の直下に加えて書いた場所 (相対・絶対) を、形 3 は書いた絶対パスの場所を探す。検査は場所ごとに今の形 3 のもの (`absPlace`: 各段がリンクでない・ホームと設定・state のフォルダを含まない) を使い、使えない場所はその場所だけを外す。git の記録からは探さない。MCP の `repo` でも同じ探し方で bare の worktree を選ぶ (ADR 0115 の追記)。設計は `openspec/changes/archive/2026-12-15-mcp-repos-bare/`。
