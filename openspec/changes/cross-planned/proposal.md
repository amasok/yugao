# 横断の画面に、PR のまだ無い worktree のブランチを「PR 予定」として出し、そこからレビューを始める

振る舞いを足す変更。Issue #65 に応える。横断の画面 (#15、`openspec/changes/archive/2026-12-05-cross-repo-view/`)、読むだけの状態のコマンド (#30、`openspec/changes/archive/2026-12-05-status-json/`)、`status --reviews` (#66、`openspec/changes/status-reviews/`) の上に作る。今の振る舞いは `openspec/specs/`。

## なぜ

並行作業で worktree をいくつも切ると、どれが PR を出す前か・どれがまだレビューを始めていないかを、横断の画面から見られない。yugao の変更 (`review start`) がまだ無いブランチは、どの store にも行が無いので、横断の画面にも `yugao status` にも出ない。今は worktree ごとにフォルダを開いて確かめている。

#15 では「worktree を直下の候補にしない」とした。worktree の `.git` はファイル (gitfile) で、中の `gitdir:` と `commondir` は sandbox が書き換えられ、たどると別のリポジトリの store を開きうるため。また worktree は元のリポジトリと store を分け合うので、候補にすると同じ変更が 2 回出る。この変更はその決まりを変えない: worktree は登録の単位にせず、**登録したリポジトリの下の段**として、ブランチの名前だけを読む。store はいつも登録したリポジトリの `.git` から開く。

## 何を変えるか

1. **worktree の場所は利用者の設定に持つ** (spec `cross-repo-view`): `folders.toml` のフォルダに `worktrees = ".worktrees"` (リポジトリの中の相対パス) を持つ。無ければ「PR 予定」を出さない (既定で出さない)。横断の画面の `p` で設定する・消す。リポジトリの中の設定 (`.git/config`・`.git/worktrees` の一覧) からは場所を決めない。
2. **worktree を読むだけで見つける**: `<リポジトリ>/<worktrees>/<子>` を `Lstat` と小さなファイルの読みだけで見て、git を動かさない。子の `.git` (gitfile) が登録したリポジトリの `.git/worktrees/<id>` を指し、そこから戻りの印 (`gitdir`) と `commondir` が同じリポジトリの `.git` に戻るものだけを使い、`HEAD` からブランチの名前を読む。
3. **「PR 予定」**: そのブランチに、そのリポジトリの store で自分の変更 (`role = 'mine'`) が 1 つも無い worktree。横断の画面の、自分の変更の段とほかの人の PR の段の間に出す。
4. **行の `enter` でレビューを始める**: 確かめの画面 (head・base・題) で `y` を押すと、#15 と同じ組み立てで**登録したリポジトリ**の画面に入り、利用者 (`user:tui`) が `StartReview` (head はそのブランチ、題はブランチの名前) で変更を作り、その概要を開く。書くのはそのリポジトリの store だけ。
5. **CLI と MCP でも読める** (spec `status-report`・`agent-interface`): `yugao status --planned` と `get_status {"planned": true}` で、同じ行を `planned` のキーに足す。読むだけで、GitHub に問い合わせない。レビューを始めるのは今の `review start --head` / `start_review {head}`。
6. **信用できない入力として扱う**: worktree の中と `.git` の中は sandbox が書ける前提で、種類・持ち主・大きさ・数を確かめ、ブランチの名前は termsafe と git の名前の決まりで確かめる。そのパスで store を開かない・コマンドを動かさない。

詳しくは design.md。「決めること」は design.md 9 章。

## やらないこと

- worktree を登録の単位 (直下の候補) にすること。worktree のパスから store を開くこと。
- `.git/worktrees` の一覧をそのまま信じて、設定の場所の外の worktree を出すこと。
- yugao の外で作った PR (`gh pr create` など) を GitHub に問い合わせて除くこと (9 章の 3)。
- 「PR 予定」の行から PR を出す・push すること。始めたあとは今のリポジトリの画面の流れ。
- worktree を作る・消す・切り替えること。
- 横断の口を CLI・MCP に足すこと (`status` はフォルダでは登録したリポジトリを読む、という今の範囲のまま)。
