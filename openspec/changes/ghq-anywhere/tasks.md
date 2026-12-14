# タスク

設計のレビューと、利用者の確認 (`APPROVED`) のあとに実装する。1 段で 1 PR。段 1・2 は cross-organize と並行してよく、段 3〜8 は cross-organize の段 7 を取り込んだあとに順に (design.md 8 章)。リポジトリは一時ディレクトリの `gitfixture`、`XDG_CONFIG_HOME` も一時ディレクトリ、GitHub は `fakegithub`、`ghq` はテストが PATH の先頭に置く偽のコマンド。マイグレーションは足さない。新しい文は組 (design.md 6 章)。「B」は design-bare.md、「G」は design-github.md、「C」は design-cli.md、「T」は design-tui.md。

## 1. bare につないだ worktree で開く (PR 1、#110 の形 4)
- [x] 1.1 `internal/gitrepo/repo.go`: `Open` は `dir` が作業ツリーの中なら共通ディレクトリが bare でも開く (B の 4.1)。`ErrBare` の文 (`text.go`、組)。既定のブランチを bare では `G/HEAD` から (B の 4.4)、refspec の無い bare の知らせ
- [x] 1.2 `internal/gitrepo/locate.go`: 作業ツリーの外で bare なら `Location{Bare: true, Common}`、ふつうの `.git` の中は今の失敗のまま。`internal/wire/enter.go` の `Locate` は段 8 までは `ErrBare` で止める
- [x] 1.3 `internal/store/existing.go`: `placeError` の文を `G` の名前で。`internal/wire/wire.go`・`registered.go`: `checkOwnTree` が形 1・2・3 の worktree で通ること
- [x] 1.4 `internal/testsupport/gitfixture`: 形 1・2・3 (refspec を足さない `clone --bare`) と worktree 2 つを作る関数
- [x] 1.5 テスト: B の 5 章の「開く」と、早送り・PR を出す・取り込み (形 1)、`worktree list` の bare の組を飛ばす、既定のブランチと base の知らせ
- [x] 1.6 文書: `docs/requirements.md` 7 章、ADR 0106 の 3 に「0113 で変えた」、`docs/troubleshooting.md`・`docs/en/troubleshooting.md`

## 2. 全体の登録と形の見つけ方 (PR 2、#114・#110。入り口にはつながない)
- [x] 2.1 `internal/workspace/registry.go` (新): `repos.toml` の読み書き (design.md 1.1、今の `readFile`・`writeFile`・`lockFile`)、項目の鍵、同じ共通ディレクトリの 2 項目を断る
- [x] 2.2 `registry.go`: `folders.toml` からの読むだけの移し、初めて書くときのロックの中の読み直しと「移せないもの」の数とわけ (design.md 1.3)
- [x] 2.3 `internal/ghq` (新、`testguard`): `ghq root --all` (G の 5 章)、ghq がないときの決め方。`registry.go`: 手元の場所を引く (design.md 1.2、すべての root、大文字小文字、2 か所)。`internal/archtest/rules_test.go` に足す
- [x] 2.4 `internal/workspace/forms.go` (新): B の 1 章 (`core.bare` の読み方を含む)。`scan.go` の `CheckRepo` を置き換える
- [x] 2.5 `internal/workspace/worktrees.go`: 場所と G を引数に (B の 2 章、項目の値が勝つ)、形 3 の絶対パスの場所、`G/HEAD` のブランチを外す (B の 3 章)
- [x] 2.6 テスト: 移し (フォルダ 2 つ・同じ `github` で違う `path` が 2 項目になる・`worktrees` を写す・`folders.toml` が変わらない・書いたあとは読まない・ロックの中で `repos.toml` ができていたら移さない・ロックの前に古い yugao が足した登録も移る・使えない `folders.toml` と 1,000 件を超えるものは確かめなしに書かない)、`repos.toml` の守り (今の `folders.toml` の攻撃のテストを写す)、ghq の root の行の確かめ、B の 5 章の見つけ方と worktree

## 3. 起動の振り分けと全体の横断の画面 (PR 3、#114。cross-organize の段 7 のあと)
- [x] 3.1 `internal/app`: `Registration` の項目 (`Key`・`Name`・`GitHub`・`Path`・`Form`・`Common`)、`Folders` を `Registry` に。`Cross`・PR 予定を登録の鍵で
- [x] 3.2 `internal/wire/enter.go`: `Locate` の表 (design.md 2.1)。`cross.go`: 全体の登録を読む (ghq を動かさない)
- [x] 3.3 `internal/tui/cross_view.go`: 上の行 (登録の数と置き場所・移しの知らせ)、状態の行「手元にありません」(enter は段 7 まで案内だけ)・bare の印 (enter は段 8 まで案内だけ、T の 2 章)、行の名前、`r` の鍵。`cmd/yugao/tui.go`
- [x] 3.4 テスト: 2 つの root の下・ghq の外・GitHub でない `path` を登録して、ホーム・`/tmp`・ghq の root・org のフォルダで開いて同じ行、dotfiles のホーム、`folders.toml` だけの利用者が同じ行を見る、PATH に ghq が無くても同じ行

## 4. `status` と MCP の照らし (PR 4、#114)
- [x] 4.1 `internal/wire/status.go`・`status_reviews.go`: 全体の登録、`--reviews` の 100 リポジトリの上限と問い合わせごとの数え方 (design.md 7 章)。`registered.go`: 登録の `path` の共通ディレクトリと `os.SameFile` (C の 1.2)
- [x] 4.2 `internal/cli/status.go`: `missing`・`bare`、`--repo` の鍵。`internal/mcpserver`: `get_status` の説明 (C の 1.2)
- [x] 4.3 テスト: MCP の `get_status {reviews}`・`start_review {pr}` が登録したリポジトリ (bare の worktree を含む) だけで読み、登録していない同じ `owner/name` の clone では断る、2 項目が同じ共通ディレクトリなら断る、GUI のような PATH・`GHQ_ROOT` の無い環境でも同じ答え
- [x] 4.4 文書: ADR 0113 (ADR 0111 の 1・2・3・8・9 を変えた)、`docs/cli.md`・`docs/mcp.md`・`docs/tui.md` と英語版

## 5. owner のリポジトリを読む・GitHub の読みの上限 (PR 5、#114)
- [x] 5.1 `internal/github/repos.go` (新): G の 1 章の問い合わせ、ページ送り、`rateLimit`
- [x] 5.2 `internal/ghsync/repos.go` (新): 確かめ (`nameWithOwner`・owner・disabled・archived)。`others.go`・`internal/app/cross*.go`: 上限の休みを分け合う、ほかの人の PR の 1 巡 100 リポジトリと回し方、1 時間 1,500 点 (design.md 7 章)
- [x] 5.3 `internal/app/repos.go` (新): `RepoSearch` (同じ owner 60 秒、メモリ)、`internal/readmodel/repos.go` (新)
- [x] 5.4 テスト: G の 6 章の GitHub の分、250 リポジトリを登録して 1 巡の問い合わせが 10 回で、3 巡で全部を読む、点の上限

## 6. CLI の `yugao repos` と `ghq get` (PR 6、#114)
- [x] 6.1 `internal/ghq/get.go` (新): G の 4 章のコマンド (URL・`--no-recursive`・`--bare`・環境・一時の cwd)。`internal/settings`: `[ghq] protocol`・`bare`
- [x] 6.2 `internal/cli/repos.go` (新)・`internal/wire/repos.go` (新)・`cmd/yugao`: C の 1・2 章、端末の確かめ、`repos-read.json`、エージェントの読みの回数。`list --json` と `search --json` には手元の絶対パスを出さない (design-cli.md 2 章の `path` を外し、`key` は `owner/name`、無ければ名前。実装のときに決めた)
- [x] 6.3 テスト: 端末でなければ書かない・取ってこない (終了コード 2)、`search` の 60 秒と回数、JSON のキーの表、G の 6 章の `ghq` の分
- [x] 6.4 文書: `docs/cli.md`・`docs/en/cli.md`、`docs/getting-started.md`・`docs/install.md` (gh と ghq) と英語版

## 7. TUI の登録の画面と取ってきて開く流れ (PR 7、#114)
- [x] 7.1 `internal/tui/cross_register.go` (新)・`cross_registry_text.go` (新): T の 1 章 (フォーカスとキーの表、選んだものを残す、2 か所のとき選ぶ)
- [x] 7.2 G の 3 章の確かめ、`cmd/yugao/tui.go` で `tea.ExecProcess`、戻ったあとに場所を引いて `path` を書く、T の 2 章 (手元にない行・見つかった行・「データなし」を確かめて開く・手元にない自分の PR)
- [x] 7.3 テスト: 入力欄で `.`・`g`・`-` が文字になる、`i` で戻る、owner を変えても選んだものが残る、60 秒以内はメモリ、gh がないとき、手元にないものを選んで `y`/`r`/`n`、1 GiB の 2 回目の確かめ、`ghq get` の失敗と取ってくる先が既にある、「データなし」の行で `y` なら store ができ `n` ならできない、幅 80x24
- [x] 7.4 文書: `docs/tui.md`・`docs/en/tui.md`

## 8. bare: worktree を選ぶ画面・bare の中での起動・PR 予定 (PR 8、#110)
- [x] 8.1 `internal/tui/cross_worktree.go` (新): T の 3 章の画面、初めのカーソル、1 つならそのまま入る、store の状態ごとの入り方
- [x] 8.2 `cmd/yugao/tui.go`・`internal/wire/enter.go`: bare の中で起動したとき (T の 3.1、登録していない bare・形 3・`safe.bareRepository`) とその `esc`、選んだ worktree を確かめ直して `WithCommonDir(G)` で入る
- [x] 8.3 `internal/tui/cross_planned.go`: 形 1・2 の既定の場所、`G/HEAD` のブランチを出さない、PR 予定と自分の変更の行から入る worktree。`p`・`P` (T の 4 章)
- [x] 8.4 テスト: 形 1・2・3 の行で選んで入る・戻る (データあり・なし・古い・新しい)、bare の中で起動 (登録あり・なし・形 3・`safe.bareRepository=explicit`)、worktree がない・場所が決まっていない、確かめのあとに worktree の gitfile が別のリポジトリを指すように変わった
- [x] 8.5 文書: `docs/tui.md`・`docs/en/tui.md`
