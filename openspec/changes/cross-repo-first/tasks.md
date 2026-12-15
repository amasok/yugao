# タスク

設計のレビューと、利用者の確認 (`APPROVED`) のあとに実装する。1 段階で 1 ブランチ (`cross-repo-first-<段階>`)、段階は順に取り込む (同じ `internal/tui/cross*.go` を書き換えるため並行させない)。リポジトリは一時ディレクトリの `gitfixture`、`XDG_CONFIG_HOME` も一時ディレクトリ、GitHub は `fakegithub`。マイグレーションは足さない。新しい文は組 (`i18n.New`・`NewN`)。描画とキーのテストは偽 (`fake_test.go`) で、幅 80x24 と 100x30 を見る。どの段階も `docs/tui.md` と `docs/en/tui.md` を同じブランチで直す。

段階 1〜3 で、リポジトリの外の流れ (画面 1 → 2 → 3) ができる。段階 4 はリポジトリの中、段階 5 は CLI・MCP。

## 1. 数の集計 (readmodel)

- [ ] 1.1 `internal/store/readonly.go` の `crossSummary`: レビュー中のほかの人の PR ごとに、最後に取り込んだ GitHub の head と手元の head が違うか (`Model` の一覧の `GH.FetchNeeded` と同じ判定) を読む。`internal/readmodel/cross.go` の `CrossRepo` に `TheirsFetch map[int]bool` (`json:"-"`) を足す
- [ ] 1.2 `internal/readmodel/cross_summary.go` (新): `RepoSummary` (印ごとの自分の変更の数・返事がまだ・依頼 (あなた・チーム、同じ PR は 1 回)・返事あり・新しい push・自分の PR・PR 予定・状態・組 1〜5) と `SummarizeRepos(repos []CrossRepo, others *Others, mine []MinePR, planned *StatusPlanned) []RepoSummary` (design.md 2.1 の順に並べる)
- [ ] 1.3 テスト: 組の決まり (失敗が 1 つでもあれば 1、データなしでも依頼があれば 2、何もなければ 5)、同じ組は名前の順、同じ PR が直接とチームの両方にあるとき 1 回、GitHub を読む前は依頼の数が「分からない」(0 と区別)、`TheirsFetch` の境 (head が同じ・GitHub の head が不正・PR が閉じた)

## 2. 画面 1 (TUI)

- [ ] 2.1 `internal/tui/cross.go`: `CrossModel` に今いる画面 `page` (`pageRepos`・`pageRepo`・`pageAll`) と、画面 2 のリポジトリの鍵 `pageKey` を足す。初めは `pageRepos`。`Update`・`View`・`key` を `page` で分ける
- [ ] 2.2 `internal/tui/cross_repos.go` (新): 画面 1 の行 (`RepoSummary` から)・上の右の和・「やることのない」n 件の畳み・`/` (名前)・カーソルを登録の鍵で保つ (`selKey`)。`internal/tui/cross_repos_text.go` (新): 文の組
- [ ] 2.3 `internal/tui/cross_keys.go` の `key`: 画面 1 のキー (`enter`・`v`・`/`・`a`・`x`・`p`・`P`・`g`・`ctrl+r`・`W`・`?`・`q`)。この段階では、画面 1 の `enter` は今の横断の画面を `fRepo` にそのリポジトリを入れて開く (仮の画面 2。段階 3 で置き換える)。`v` は絞り込みなしの今の横断の画面 (まとめの画面)。どちらも `esc` で画面 1
- [ ] 2.4 `cmd/yugao/tui.go` の `RunCross` を呼ぶところ: bare の中で開いたときは、その bare の `pageRepo` で始める (`CrossOptions` に `StartRepo` を足す)。worktree を選ぶ画面を初めに出すのをやめる
- [ ] 2.5 テスト: 開くと画面 1、並び順、読み直して並びが変わってもカーソルが同じリポジトリ、`enter` で仮の画面 2 (そのリポジトリの行だけ)、`esc` で画面 1、`v` で今の画面、`x` で外す、GitHub を読めないときの上の右、何も登録していないとき、bare の中で開く、幅 80 で `owner/name` の列が消える

## 3. 画面 2 と戻り方 (TUI)

- [ ] 3.1 `internal/tui/cross_repo.go` (新): 画面 2 の段。`cross_sections.go` の `sections` を、リポジトリを決めたときに「リポジトリの状態」の段を作らず、リポジトリの名前の列を出さない形で呼べるようにする (`sectionsFor(key string, w int)`)。レビュー中のほかの人の PR を「自分の変更」から外して「ほかの人の PR」の行に寄せる (GitHub の一覧に無いものは段の終わり)。最後の「すべての変更」の行 (`itemAll`)。畳んだ状態は画面 2 用の `foldedRepo` を別に持つ
- [ ] 3.2 状態の行 (`itemState`): `cross_keys.go` の `enterItem` の `itemStatus` の分岐 (データなし・手元にありません・古い版・新しい版・読めません) をこの行に移す。画面 2 のキー (`r`・`a`・`P` は「画面 1 で押してください」)
- [ ] 3.3 データなしのリポジトリのほかの人の PR (design.md 3.2、決めること 5): `enterItem` の `itemOther` の確かめに作ることを足し、`enterReq` に `fresh` を立てて `doEnter` の `opt.Create` の道を通す。`cmd/yugao/tui.go` の `Create` が作ったあとに PR を始めるようにする (`enterReq.pr` を渡す)
- [ ] 3.4 bare (design.md 3.3): `cross_worktree.go` の `toWorktree` を、画面 2 の行の `enter` から呼ぶ (画面 1 からは呼ばない)。選ぶ画面の `esc` は画面 2
- [ ] 3.5 戻り方: `internal/tui/tui.go` の `Options` に `BackFromOverview bool` を足し、`CrossModel.entered` (`cross.go`) が画面 2 の行から入ったときに立てる。`Model` は、一番下の一覧の上に概要だけがあるときの `esc` を、一覧を見せずに `leave` に回す (`cross.go` の `Model.atTop` と `forward`)。「すべての変更」の行から入ったときは今のまま。戻ったら `pageKey` の画面 2 で、入った行にカーソル (`selKey`)
- [ ] 3.6 テスト: 画面 2 の段、レビュー中の PR が 1 か所だけ、状態の行の `enter` (4 種類の確かめ、`n` で何も作らない)、データなしのほかの人の PR を `y` で作って始める (確かめのあとに store ができていたら作らない)、bare の行から選ぶ画面と `esc`、概要の `esc` で画面 2 (一覧を見せない)、「すべての変更」から一覧 → `esc` で画面 2、送っている間は戻らない、戻ったカーソル、まとめの画面から入ったときは今のまま、`u`・`/@` と畳み、裏の読みの回数が今と同じ (偽の GitHub の問い合わせの数)
- [ ] 3.7 文書: `docs/tui.md` の「横断の画面」を 3 枚の画面で書き直す (モック・キーの表)、`docs/workflow.md` の横断の画面の箇所、英語版

## 4. リポジトリの中で開く (TUI、決めること 2 が A のとき)

- [ ] 4.1 `cmd/yugao/tui.go` (`tui.Run` を呼ぶところ): リポジトリの中では、今と同じ組み立てで store を開いたうえで `RunCross` を `CrossOptions.Here` (そのリポジトリ 1 つ。登録の鍵か、登録していなければ仮の項目) で始める。`internal/tui/cross.go` の `NewCross` は `Here` のとき `pageRepo` で始め、登録していなければ画面 1 に上がらない
- [ ] 4.2 GitHub の読み: `Here` で登録していないときは、そのリポジトリの owner の分だけを読む (`app.Cross` の読みに渡す登録を 1 つにする)。間隔と上限は横断と同じ
- [ ] 4.3 テスト: 中で開くと画面 2、登録していれば `esc` で画面 1、していなければ `esc` で何もしない、worktree の中で開いても同じ store、`O`・`N` が「すべての変更」の一覧で今のまま使える、中で開いたときに GitHub に届く問い合わせが 1 つ
- [ ] 4.4 文書: `docs/tui.md` の初めの節と「ほかの人の PR をレビューする」の始め方、`docs/getting-started.md`、英語版

## 5. CLI・MCP の集計 (決めること 6 が A のとき)

- [ ] 5.1 `internal/app/status.go`: `SummarizeRepos` を呼んで、`status` の `repos[]` (`readmodel.CrossRepo`) に `summary` (`*RepoSummary`、`json:"summary,omitempty"`) を入れる。GitHub と PR 予定の数は `--reviews`・`--planned` のときだけ
- [ ] 5.2 `internal/mcpserver`: `get_status` の出力の説明 (schema) に `summary`
- [ ] 5.3 テスト: `status --json` と `get_status` の `summary` が同じ、TUI の画面 1 の数と同じ (`SummarizeRepos` を共に使う)、`--reviews` なしでは GitHub の数を入れない、`internal/readmodel/status_test.go` のキーの一覧
- [ ] 5.4 文書: `docs/cli.md`・`docs/mcp.md` の `status`・`get_status`、英語版
