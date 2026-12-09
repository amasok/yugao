# タスク

設計のレビューと、利用者の確認 (`APPROVED`) のあとに実装する。1 段で 1 PR。段 1〜3 は cross-organize と並行してよく、段 4〜7 は cross-organize の段 7 を取り込んだあとに順に (design.md 8 章)。リポジトリは一時ディレクトリの `gitfixture`、`XDG_CONFIG_HOME` も一時ディレクトリ、GitHub は `fakegithub`、`ghq` はテストが PATH の先頭に置く偽のコマンド。マイグレーションは足さない。新しい文は組 (design.md 6 章)。「B」は design-bare.md、「G」は design-github.md、「C」は design-cli.md。

## 1. bare につないだ worktree で開く (PR 1、#110 の形 4)
- [ ] 1.1 `internal/gitrepo/repo.go`: `Open` は `dir` が作業ツリーの中なら共通ディレクトリが bare でも開く (B の 4.1)。`ErrBare` の文を「bare のリポジトリです。worktree の中で開いてください」に (`text.go`、組)
- [ ] 1.2 `internal/gitrepo/locate.go`: 作業ツリーの外で bare なら `Location{Bare: true, Common}`。`internal/wire/enter.go` の `Locate` は段 4 までは今のまま `ErrBare` で止める
- [ ] 1.3 `internal/store/location.go`: 共通ディレクトリの名前を問わない・bare を断る確かめを外す (種類・持ち主・権限は同じ)。`internal/wire/wire.go`・`registered.go`: `checkOwnTree` が形 1・2・3 の worktree で通ること
- [ ] 1.4 `internal/testsupport/gitfixture`: 形 1・2・3 と worktree 2 つを作る関数
- [ ] 1.5 テスト: B の 5 章の「開く」と、早送り・PR を出す・取り込み (形 1)、`worktree list` の bare の組を飛ばす
- [ ] 1.6 文書: `docs/requirements.md` 7 章 (bare を範囲に)、`docs/troubleshooting.md`・`docs/en/troubleshooting.md`

## 2. 全体の登録と形の見つけ方 (PR 2、#114・#110。入り口にはつながない)
- [ ] 2.1 `internal/workspace/registry.go` (新): `repos.toml` の読み書き (design.md 1.1、今の `readFile`・`writeFile`・`lockFile`)、`folders.toml` からの読むだけの移しと初めて書くときの書き出し (1.3)
- [ ] 2.2 `internal/ghq` (新、`testguard`): `ghq root --all` (G の 5 章)、ghq がないときの決め方。`internal/archtest/rules_test.go` に足す (import してよいのは `wire` だけ)
- [ ] 2.3 `internal/workspace/registry.go`: 手元の場所 (design.md 1.2、大文字小文字、`.git` で終わる形 3)
- [ ] 2.4 `internal/workspace/forms.go` (新): B の 1 章。`scan.go` (フォルダのタブ) も同じ見つけ方に
- [ ] 2.5 `internal/workspace/worktrees.go`: 場所と G を引数に (B の 2 章)、形 3 の絶対パスの場所 (2.1)、`G/HEAD` のブランチを外す (B の 3 章)
- [ ] 2.6 テスト: 移し (フォルダ 2 つ・同じ `github`・`path` を落とす・`worktrees` を写す・`folders.toml` が変わらない・書いたあとは `folders.toml` を読まない・ロックの中で `repos.toml` ができていたら移さない)、`repos.toml` の守り (今の `folders.toml` の攻撃のテストを写す)、500 件、ghq の root の行の確かめ (相対・シンボリックリンク・ほかの人の・16 行を超える)、B の 5 章の見つけ方と worktree

## 3. owner のリポジトリを読む (PR 3、#114)
- [ ] 3.1 `internal/github/repos.go` (新): G の 1 章の問い合わせ、ページ送り、`rateLimit`
- [ ] 3.2 `internal/ghsync/repos.go` (新): 確かめ (`nameWithOwner`・owner・disabled・archived)、上限の休みをほかの人の PR と分け合う
- [ ] 3.3 `internal/app/repos.go` (新): `RepoSearch` (同じ owner 60 秒、メモリ)、`internal/readmodel/repos.go` (新): 結果の型 (termsafe)
- [ ] 3.4 テスト: G の 6 章の GitHub の分

## 4. 起動の振り分けと全体の横断の画面 (PR 4、#114。cross-organize の段 7 のあと)
- [ ] 4.1 `internal/app`: `Registration` の項目 (`Key`・`Name`・`Path`・`Form`・`Common`)、`Folders` を `Registry` に。`Cross`・`Status`・PR 予定を登録の鍵で
- [ ] 4.2 `internal/wire/enter.go`: `Locate` の表 (design.md 2.1)。`Bare` は段 7 まで「worktree の中で開いてください」で止める。`cross.go`・`status.go`・`status_reviews.go`: 全体の登録を読む。`registered.go`: 登録の共通ディレクトリと `os.SameFile` で比べる (C の 1 章)
- [ ] 4.3 `internal/tui/cross_view.go`: 上の行 (登録の数と置き場所・移したものの知らせ)、状態の行「手元にありません」(enter は段 6 まで案内だけ)・bare の印、同じ名前の行の `owner/name`、`r` の鍵。`cmd/yugao/tui.go`
- [ ] 4.4 `internal/cli/status.go`: `missing`・`bare`、`--repo` の鍵
- [ ] 4.5 テスト: 2 つの ghq の root の下・ghq の外の `path`・GitHub でない `path` を登録して、ホーム・`/tmp`・ghq の root・org のフォルダで開いて同じ行、dotfiles のホーム、`folders.toml` だけの利用者が同じ行を見る、MCP の `get_status {reviews}` が登録したリポジトリ (bare の worktree を含む) だけで読み、登録していない同じ名前のリポジトリでは読まない
- [ ] 4.6 文書: ADR 0113 (ADR 0111 の 1・2・3・9 を変えた)、`docs/tui.md`・`docs/cli.md`・`docs/mcp.md` と英語版

## 5. CLI の `yugao repos` と `ghq get` (PR 5、#114)
- [ ] 5.1 `internal/ghq/get.go` (新): G の 4 章のコマンドを組む (URL・`--no-recursive`・環境・一時の cwd)
- [ ] 5.2 `internal/cli/repos.go` (新)・`internal/wire/repos.go` (新)・`cmd/yugao`: `list`・`search`・`add`・`remove`・`set-worktrees`・`get` (C の 1・2 章)、端末の確かめ、`repos-read.json`
- [ ] 5.3 テスト: 端末でなければ書かない・取ってこない (終了コード 2)、`search` の 60 秒、JSON のキーの表、G の 6 章の `ghq` の分
- [ ] 5.4 文書: `docs/cli.md`・`docs/en/cli.md`、`docs/getting-started.md` (gh と ghq)

## 6. TUI の登録の画面と取ってくる流れ (PR 6、#114)
- [ ] 6.1 `internal/tui/cross_register.go` (新)・`cross_registry_text.go` (新): GitHub のタブ (design.md 3.1)・フォルダのタブ (3.2)・印・`.`・`/`・`g`
- [ ] 6.2 確かめの画面 (G の 3 章)、`cmd/yugao/tui.go` で `tea.ExecProcess`、戻ったあとの確かめ直しと文、「手元にありません」の行の `enter`
- [ ] 6.3 テスト: owner を打って読む・60 秒以内はメモリ・gh がないとき・`owner/name` の手打ち、手元にないものを選んで `y`/`r`/`n`、1 GiB を超えるものの 2 回目の確かめ、`ghq get` の失敗と取ってくる先が既にある、幅 80x24
- [ ] 6.4 文書: `docs/tui.md`・`docs/en/tui.md`

## 7. bare: worktree を選ぶ画面・bare の中での起動・PR 予定 (PR 7、#110)
- [ ] 7.1 `internal/tui/cross_worktree.go` (新): design.md 3.3 の画面、初めのカーソル、1 つならそのまま入る
- [ ] 7.2 `cmd/yugao/tui.go`・`internal/wire/enter.go`: bare の中で起動したとき (`Place.Bare`) とその `esc`、選んだ worktree を確かめ直して `WithCommonDir(G)` で入る
- [ ] 7.3 `internal/tui/cross_planned.go`: 形 1・2 の既定の場所、`G/HEAD` のブランチを出さない、PR 予定と自分の変更の行から入る worktree。`p`・`P` (形 3 の絶対パス)
- [ ] 7.4 テスト: 形 1・2・3 の行で選んで入る・戻る、bare の中で起動、worktree がない・場所が決まっていない、確かめのあとに worktree の gitfile が別のリポジトリを指すように変わった
- [ ] 7.5 文書: `docs/tui.md`・`docs/en/tui.md`
