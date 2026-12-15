# MCP の `repo` で bare の形の登録を扱い、worktree の置き場所を複数にする

振る舞いを足す変更。Issue #188 (本文と、Issue のコメントで決まったこと) に応える。`[mcp] repos` (`openspec/changes/archive/2026-12-15-mcp-repos/`、ADR 0115) と、bare の形の見つけ方・worktree の選び方 (`openspec/changes/archive/2026-12-14-ghq-anywhere/` の design-bare.md、ADR 0113) の上に作る。今の振る舞いは `openspec/specs/`。

## なぜ

- `[mcp] repos` で許したリポジトリが bare の形 (形 1 `P/.git`・形 2 `P/.bare`・形 3 `name.git`) で登録されていると、`repo` を渡した道具はどれも「bare の形は扱えない」で断る。mcp-repos でこれを断ったのは守りのためではなく、ghq-anywhere 段 8 の worktree の選び方と二重になるのを避けただけだった (#188 のコメント)。bare の worktree を開くときの守り (`WithCommonDir(G)`・`checkOwnTree`・開く直前の探し直し) は、TUI と同じ開き方をすればそのまま効く。
- 形 1 で、worktree を `P` の直下と `P` の隣 (`P` の親フォルダの `<name>-wt-<枝>`) に置く使い方がある。今の探し方は `P` の直下 (か `P/<相対の場所>` の 1 か所) しか見ず、登録の `worktrees` も値が 1 つなので、隣の worktree は MCP からも TUI からも選べない。

## 何を変えるか

1. **登録の `worktrees` を複数にする** (`repos.toml`): `worktrees = ["…", "…"]` を読み書きする。今の文字列 1 つの書き方も読み、1 つなら文字列で書く。8 か所まで。形 1・2 では `P` の直下をいつも探し、書いた置き場所 (相対は `P` の下、絶対パスも可) を足して探す。形 3 は今と同じく絶対パスだけ。ふつうの形は今のまま相対の 1 か所。絶対パスの検査は形 3 のもの (ホームそのもの・設定のフォルダを断る、リンクをたどらない) を使い回し、worktree ごとの確かめ (`worktreeBranch`) と数の上限 (50) は今のまま。
2. **置き場所を足す入り口**: `yugao repos set-worktrees --repo <名前> <dir>...` (複数の引数) と、TUI の横断の画面の `p` (`,` で区切った 1 行)。MCP には書く口を作らない (今と同じ)。TUI の bare の worktree を選ぶ画面と PR 予定も、同じ探し方で隣の worktree を出す。
3. **MCP の `repo` で bare の登録を受ける** (案 A): git を動かす道具は、`start_review` は `head`、ほかは `change` (スレッドを受ける道具は `thread`) で枝を決め、その枝を checkout している worktree を 1 で探して、TUI と同じく `wire.Open(W, WithCommonDir(G))` で開く。枝を決める引数が無ければ引数のエラー、枝の worktree が無い・2 つあるときは断り、パスは返さない。ほかの人の PR (`start_review` の `pr` だけ、`role: theirs` の変更) は、`G/HEAD` の枝の worktree、無ければ探した順で最初の worktree で開く。git を動かさない `get_status`・`list_approvals`・`open_approval_page` は枝を決めずに受ける。
4. **開いた結果の使い回し**: `MCPRepos` の席を「`scope` + worktree」ごとにし、1 つのリポジトリで 4 席まで (古いものから退かせる)。
5. **`list_repos` の `bare: true`** は残し、意味を「`repo` では `head`・`change` が要る」に変える。`schema_version` は 1 のまま。

詳しくは design.md (登録・探し方・開き方・守り・決めたこと) と design-mcp.md (道具ごとの枝の決め方・エラーの文・画面と CLI・テスト)。段は tasks.md (a: 登録の置き場所を複数に (workspace・CLI・TUI)、b: MCP で bare を受ける (wire・mcpserver・文書))。

## やらないこと

- `git worktree list` や `G/worktrees/*/gitdir` の記録から worktree を探すこと (G は sandbox が書ける。#188 のコメント)。
- ふつうの形の登録で置き場所を複数・絶対パスにすること、`[planned] worktrees` (既定) を複数にすること。
- `list_repos` に枝や worktree の一覧を出すこと (パスも git も読まない決まりのまま)。
- MCP から置き場所を書くこと、worktree を作ること。
- worktree の無い枝を、作業ツリーなしで開くこと (ghq-anywhere design.md 9 章の 11 の B)。
- マイグレーション (`repos.toml` の形を足すだけで、store は変えない)。
