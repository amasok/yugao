# タスク

設計のレビューと、利用者の確認 (`APPROVED`) のあとに実装する。1 段階で 1 ブランチ (`cross-repo-first-<段階>`)、段階は順に取り込む (同じ `internal/tui/cross*.go` を書き換えるため並行させない)。リポジトリは一時ディレクトリの `gitfixture`、`XDG_CONFIG_HOME` も一時ディレクトリ、GitHub は `fakegithub`。マイグレーションは足さない。新しい文は組 (`i18n.New`・`NewN`)。描画とキーのテストは偽 (`fake_test.go`) で、幅 80x24 と 100x30 を見る。どの段階も、触った振る舞いの文書を `docs/` と `docs/en/` で同じブランチで直す (`grep -rn '横断の画面' docs` で洗い出す。tui・workflow・getting-started・cli・mcp・troubleshooting・usecases・github・agents・install・README)。

段階 1〜3c で、リポジトリの外の流れ (画面 1 → 2 → 3) ができる。段階 4 はリポジトリの中、段階 5 は CLI・MCP。

## 1. 数の集計 (store・readmodel)

- [x] 1.1 `internal/store/readonly.go` の `crossSummary` と `crossColumns`: 開いた `theirs` の変更ごとに、PR の番号・題 (`maxCrossText` で切る)・最後に取り込んだ GitHub の head (`pr_snapshots`) と手元の head (`changes`) を読み、違うか (一覧の `GH.FetchNeeded` と同じ判定) を出す。`internal/domain/review` の `CrossSummary`、`internal/wire/cross.go` の変換 (`CrossRepo` を作るところ)、`internal/readmodel/cross.go` の `CrossRepo` に `TheirsOpen []TheirsRow` と `TheirsFetch map[int]bool` (`json:"-"`) を足す。件数の上限 (今の `Theirs` と同じ) と termsafe
- [x] 1.2 `internal/readmodel/cross_summary.go` (新): `RepoSummary` (印ごとの自分の変更の数・返事がまだ・レビュー中であなたの番・依頼 (あなた・チーム、同じ PR は 1 回、読めない・上限の外は「分からない」)・返事あり・新しい push・自分の PR・PR 予定・状態・組) と `SummarizeRepos(repos []CrossRepo, others *Others, mine []MinePR, planned *StatusPlanned) []RepoSummary` (design.md 2.1 の順)
- [x] 1.3 テスト: 組の決まり (失敗が 1 つでもあれば 1、PR 閉じたは 2、データなしでも依頼があれば 2、読んでいます…は 4、何もなければ 5)、同じ組は名前の順、同じ PR が直接とチームの両方にあるとき 1 回、GitHub を読む前と `RepoErrs`・`RepoMore` のときは「分からない」(0 と区別)、`TheirsFetch` の境 (head が同じ・GitHub の head が不正・PR が閉じた)、題の制御文字と長さ

## 2. 画面 1 (TUI)

- [x] 2.1 `internal/tui/cross.go`: `CrossModel` に今いる画面 `page` (`pageRepos`・`pageRepo`・`pageAll`) と、画面 2 のリポジトリの鍵 `pageKey` を足す。カーソル・`selKey`・`off` は画面ごとに持つ (`pageState`)。初めは `pageRepos`。`Update`・`View`・`key` を `page` で分ける
- [x] 2.2 `internal/tui/cross_repos.go` (新): 画面 1 の行 (`RepoSummary` から)・上の右の和・「やることのない」n 件の畳み (カーソルの行はいつも出す、`/` は畳んだ行も探す)・並べ直すのは開いたとき・戻ったとき・`ctrl+r`・`g` の読みのあとだけ。`internal/tui/cross_repos_text.go` (新): 文の組
- [x] 2.3 `internal/tui/cross_keys.go` の `key`: 画面 1 のキー (`enter`・`v`・`/`・`a`・`x`・`p`・`P`・`g`・`ctrl+r`・`W`・`?`・`q`)。この段階では、画面 1 の `enter` は今の横断の画面を `fRepo` にそのリポジトリを入れて開く (仮の画面 2)。仮の画面 2 では `r` を断り、`esc` は `fRepo` を外さずに画面 1 に戻る。上の右の数は全部の和のまま (段階 3a で直す)。`v` は絞り込みなしの今の横断の画面 (まとめの画面)、`esc` (絞り込みが無いとき) で画面 1。`?` は画面ごとのキー
- [x] 2.4 `cmd/yugao/tui.go` の `RunCross` を呼ぶところと `internal/tui/cross.go` の `NewCross`: bare の中で開いたときは、その bare の `pageRepo` で始める (`CrossOptions.StartRepo`)。worktree を選ぶ画面を初めに出すのをやめる
- [x] 2.5 テスト: 開くと画面 1、並び順、2 秒ごとの読みでは並びが変わらず `ctrl+r` で変わる、カーソルが同じリポジトリ、`enter` で仮の画面 2、`esc` で画面 1、`v` で今の画面、`x` で外す、GitHub を読めないときの上の右と `依頼 ?`、何も登録していないとき、bare の中で開く、幅 80 で `owner/name` の列が消える

## 3a. 画面 2 (TUI)

- [x] 3a.1 `internal/tui/cross_repo.go` (新): 画面 2 の段。`cross_sections.go` の `sections` を、リポジトリを決めたときに「リポジトリの状態」の段を作らず、名前の列を出さない形で呼べるようにする (`sectionsFor(key string, w int)`)。GitHub の一覧に無いレビュー中の PR の行 (`TheirsOpen` から、design.md 3.1 の 2 つの添え書き)。最後の「すべての変更」の行 (`itemAll`)。畳んだ状態は画面 2 用の `foldedRepo`。パンくず `yugao › api`
- [x] 3a.2 状態の行 (`itemState`): `cross_keys.go` の `enterItem` の `itemStatus` の分岐 (データなし・手元にありません・古い版・新しい版・読めません) をこの行に移す。版の古いリポジトリのほかの人の PR の行は入る前に「先に移してください」で断る。画面 2 のキー (`a`・`P` は「画面 1 で押してください」、`r` は「v のまとめの画面で使えます」)
- [x] 3a.3 bare (design.md 3.3): `cross_worktree.go` の `toWorktree` を画面 2 の行の `enter` から呼ぶ。選ぶ画面の `esc` は画面 2
- [x] 3a.4 登録が消えたとき: `cross.go` の登録を読み直すところ (今の `fRepo` を外すところ) で、`pageKey` が無くなったら画面 1 に戻してわけを出す。入っている間に消えたら、`leave` で画面 1 に戻す
- [x] 3a.5 テスト: 画面 2 の段、一覧に無いレビュー中の PR (閉じた PR は「一覧にありません」、上限の外・読めないときは「読めていません」)、状態の行の `enter` (4 種類、`n` で何も作らない)、bare の行から選ぶ画面と `esc`、「すべての変更」から一覧 → `esc` で画面 2、`u`・`/@` と畳み、登録が消えたら画面 1、裏の読みの問い合わせの数が今と同じ
- [x] 3a.6 文書: `docs/tui.md` の「横断の画面」を 3 枚の画面で書き直す (モック・キーの表)、英語版

## 3b. 概要から画面 2 に戻る (TUI、決めること 7)

- [x] 3b.1 `internal/tui/tui.go` の `Options` に `BackFromOverview bool`。`CrossModel.entered` (`cross.go`) が画面 2 の行から入ったときに立てる
- [x] 3b.2 `CrossModel.innerKey` (`cross_keys.go`): 内の積み上げが「一覧 + 概要」だけで、概要の上に重なるもの (confirm・`wk`・input・help・`gh.pick`・`others`) が無いときの `esc` と `q` を、一覧を見せずに `leave` に回す (送り出し・merge・早送りの間は今と同じく断り、裏の取り込みは待つ)。戻ったら `pageKey` の画面 2 で、入った行にカーソル
- [x] 3b.3 テスト: 概要の `esc`・`q` で画面 2 (一覧を見せない)、差分から `esc` で概要、送っている間は戻らない、戻ったカーソル (行が無くなったら同じ段の初め)、まとめの画面から入ったときは今のまま、「すべての変更」から入ったときは一覧を経る

## 3c. データなし・手元にないリポジトリのほかの人の PR (TUI、決めること 5)

- [ ] 3c.1 `cross_keys.go` の `enterItem` の `itemOther`: データなしのリポジトリでは確かめに「データを作ります」を足し、`enterReq` に `fresh` を立てて `doEnter` の `opt.Create` の道を通す (`entered` は `req.pr` があれば `startTheirs` を呼ぶので `cmd/yugao` は変えない)。head の取得に失敗したら、作った空の store は残す
- [ ] 3c.2 手元にないリポジトリ: `enterMissing` の `fetchFollow` に `pr` (番号・題・`expect`) を持たせ、取ってきたあと 3c.1 の確かめに進む
- [ ] 3c.3 テスト: データなしで `y` で作って始める、`n` で何も作らない、確かめのあとに store ができていたら作らない、手元にないリポジトリから取ってきて始める、head の取得の失敗で空の store が残り次の `enter` で取ってき直せる
- [ ] 3c.4 文書 (日本語と英語)

## 4. リポジトリの中で開く (TUI、決めること 2 が A のとき。design-inrepo.md)

- [ ] 4.1 `cmd/yugao/tui.go` (`tui.Run` を呼ぶところ): 起動した dir で今と同じく `wire.Open` で Services と Model を作り、`RunCross` を `CrossOptions.Here` (その Model と、登録の鍵か仮の項目) で始める。`internal/tui/cross.go` の `NewCross` は `Here` のとき `pageRepo` で始め、画面 2 の行の `enter` は登録の `path` ではなく `Here` の Model を使う
- [ ] 4.2 裏の送り出しと取り込み: `Here` の Model の `Init` (送り出し・取り込みの tick) を画面 2 の裏で動かし、知らせを画面 2 の上の段に出す。横断の自分の PR の取り込みからこのリポジトリを外す
- [ ] 4.3 仮の項目: `internal/wire/cross.go`・`enter.go` (Peek・Stamp・Planned・Syncers・Enter を鍵で引くところ) に、登録に書かない項目を足す (bare の中の `StartBare` のやり方)。登録と同じ確かめ (Lstat・持ち主・同じ共通ディレクトリの重複)
- [ ] 4.4 GitHub の読み: 開いたときと `g` だけ。60 秒の間隔は `approvalkey.OthersGate` (`others-read.json`、入り口 `tui-repo`)。読むのはこのリポジトリの分だけ
- [ ] 4.5 キー: 登録していれば `esc` で画面 1、していなければ `esc` は何もせず、`a` でこのリポジトリを確かめて登録、`x` は断る
- [ ] 4.6 テスト: 中で開くと画面 2、`.worktrees/feat-x` で開いて入ると `feat-x` の上の Model、保留の操作があるリポジトリを中で開くと入らずに送られる、登録していれば `esc` で画面 1・していなければ何もしない・`a` で登録、別のプロセスが 60 秒以内に読んでいれば読まない、問い合わせの数が横断の画面で 1 リポジトリを読んだときと同じ (`Spent`)、`O`・`N` が「すべての変更」の一覧で今のまま使える、仮の項目がシンボリックリンク・ほかの人のものなら使わない
- [ ] 4.7 文書: `docs/tui.md` の初めの節と「ほかの人の PR をレビューする」の始め方、`docs/getting-started.md`、英語版

## 5. CLI・MCP の集計 (決めること 6 が A のとき)

- [ ] 5.1 `internal/app/status.go`: `SummarizeRepos` を呼んで、`status` の `repos[]` (`readmodel.CrossRepo`) に `summary` (`*RepoSummary`、`json:"summary,omitempty"`) を入れる。GitHub の数は `--reviews`、PR 予定の数は `--planned` のときだけで、読んでいない数はキーを出さない。`--repo`・`--author` で絞ったときは絞ったあとから数える。組は `attention` の文字列
- [ ] 5.2 `internal/mcpserver`: `get_status` の出力の説明 (schema) に `summary`
- [ ] 5.3 テスト: `status --json` と `get_status` の `summary` が同じ、TUI の画面 1 の数と同じ (`SummarizeRepos` を共に使う)、`--reviews` なしでは GitHub の数のキーが無い、`internal/readmodel/status_test.go` のキーの一覧
- [ ] 5.4 文書: `docs/cli.md`・`docs/mcp.md` の `status`・`get_status`、英語版
