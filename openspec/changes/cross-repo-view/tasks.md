# タスク

設計のレビューと、利用者の確認 (`APPROVED`) のあとに実装する。design.md 1 章の 2 つの PR に分け、どちらも `go build ./... && go vet ./... && go test -race ./...` が通る単位にする。リポジトリは一時ディレクトリの `gitfixture`、`XDG_CONFIG_HOME` も一時ディレクトリにし、利用者の store と設定には触らない。マイグレーションは足さない。

## 1. 読むだけの口と登録 (PR 1)
- [x] 1.1 `internal/store`: `location.go` の確かめを、作らない形でも使えるように分け、`OpenReadOnly` と `ReadOnly` (書く口なし) を足す (design.md 5.1: `Lstat` の順と行のわけ、256 MiB、`mode=ro`・`query_only`・`trusted_schema(0)`、`user_version` が同じときだけ、`SameFile` の確かめ直し)
- [x] 1.1a `internal/store`: `OpenExisting` (design.md 5.3: 作らない・移さない・直さない、`journal_mode` を設定しない、`trusted_schema(0)`、`SameFile` と `PRAGMA database_list`、版と view・trigger の確かめ) と、見せた版からだけ移す開き方 (8.5: 移さずに開く → 開いたファイルを確かめる → 書き込みのロックの中で確かめて移す)
- [x] 1.2 `internal/store`: `ReadOnly.CrossSummary` (5.2: 2 秒の期限、変更 50 件と「ほか n 件」、未解決・送り出しの状態・`gh_awaiting`・`pr_snapshots`・`handed_off_at`、長さと数の頭打ち)
- [x] 1.3 `internal/workspace` (新しい、`testguard`・archtest の表): `folders.toml` の読み (3.2) と書き (3.3: ロック・読み直し・一時ファイルと rename)、直下の探し (4 章: `Lstat` だけ、2,000 件、名前の決まり、対象外の数、データありの印、`.git/config` からの `owner/name`)
- [x] 1.3a `internal/github`・`internal/ghsync`: ほかの人の開いている PR の query (10 個ずつの別名) とチームの判定の検索、`OthersPRs` (6.1 の分け、6.4 の確かめ、60 秒・残り 2 割・429 の休みをメモリで)。`fakegithub` に `search` と `reviewRequests`
- [x] 1.4 `internal/domain/review` に `BoardGroup` (TUI の `group()` から移す)、`internal/domain/actor` に `OpRegisterRepo`、`internal/readmodel` に `CrossRepo`・`CrossRow`、`internal/app` に `Cross` とポート (7 章)
- [x] 1.4a `internal/app`・`internal/wire`: 横断の取り込み `Cross.SyncOwn` とポート `Syncers` (design.md 5.4: 書く前の確かめ、`noGit`、`approvalkey.LinkVerifier`、`synced_at` と最後に試した時刻の間隔・30 変更をリポジトリで順に・1 つずつ・期限、休みをほかの人の PR と分け合う)。`app.Sync` に `SyncOptions.NoPlace`・`ExpectRepo`、`BackoffError.Received`、`SyncResult` の `GitHubRate`
- [x] 1.5 テスト: design.md 11 章の「一覧は読むだけ」「すり替え」「中身を信用しない」「登録」「行」「自分の PR の取り込み」「ほかの人の PR」(app・store・ghsync の層で)
- [ ] 1.6 本物で確かめる (利用者の了承を得て 1 回): 検索 `review-requested:@me` がチームへの依頼を含むか、`read:org` のないトークンでどうなるか。結果を `docs/requirements.md` の「未確認」に書く

## 2. 画面と出入り (PR 2)
- [x] 2.1 `cmd/yugao`・`internal/wire`・`internal/gitrepo`: `Locate` による分かれ道と上のリポジトリの扱い (2 章)、`OpenCross` (読むだけの GitHub の client と取り込みの組み立て)、`WithoutMigrate`・`WithCommonDir` (8.4)・`WithMigrateFrom` (8.5)、リポジトリに入るときの組み立てを TUI に渡す
- [x] 2.2 `internal/tui`: 横断の画面とほかの人の PR の段 (8.1)、選ぶ画面 (8.2)、キー (`g` を含む。`o` は置かない) と `x` の確かめと状態の行の `enter` (8.3)、`Lstat` での読み直し (2 秒ごと、読めた分から出す)、横断の取り込みの表示 (5.4)、リポジトリの画面に入る・`esc` で戻る (8.4: 横断の取り込みを止めてから入る、入りの番号と `context`、送っている間は戻らない、裏の取り込みを待って閉じる、見出しの `acme ›`)、移す確かめの画面と失敗のわけ (8.5)
- [x] 2.3 archtest: `internal/workspace` は `internal/wire` だけ、`app.Cross.Register`・`Unregister`・`SyncOwn` は `internal/tui` だけ、`store.OpenReadOnly`・`OpenExisting` は `internal/wire` だけ、`OpenCross` は GitHub に書く関数・承認の鍵そのもの・`gitrepo` を使わない
- [x] 2.4 テスト: design.md 11 章の「移して入る」「入る・戻る」「起動」(teatest)
- [x] 2.5 文書 (design.md 12 章): `docs/tui.md`・`docs/install.md`・`docs/requirements.md`・`docs/design/stages.md`・ADR 0106 の結果・glossary・context-map・CLAUDE.md のパッケージの表。ADR 0111 を「採用」にする
