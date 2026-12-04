# タスク

設計のレビューと、利用者の確認 (`APPROVED`) のあとに実装する。design.md 1 章の 2 つの PR に分け、どちらも `go build ./... && go vet ./... && go test -race ./...` が通る単位にする。リポジトリは一時ディレクトリの `gitfixture`、`XDG_CONFIG_HOME` も一時ディレクトリにし、利用者の store と設定には触らない。マイグレーションは足さない。

## 1. 読むだけの口と登録 (PR 1)
- [ ] 1.1 `internal/store`: `location.go` の確かめを、作らない形でも使えるように分け、`OpenReadOnly` と `ReadOnly` (書く口なし) を足す (design.md 5.1: `Lstat` の順と行のわけ、256 MiB、`mode=ro`・`query_only`・`trusted_schema(0)`、`user_version` が同じときだけ、`SameFile` の確かめ直し)
- [ ] 1.2 `internal/store`: `ReadOnly.CrossSummary` (5.2: 2 秒の期限、変更 50 件と「ほか n 件」、未解決・送り出しの状態・`gh_awaiting`・`pr_snapshots`・`handed_off_at`、長さと数の頭打ち)
- [ ] 1.3 `internal/workspace` (新しい、`testguard`・archtest の表): `folders.toml` の読み (3.2) と書き (3.3: ロック・読み直し・一時ファイルと rename)、直下の探し (4 章: `Lstat` だけ、2,000 件、対象外の数、データありの印)
- [ ] 1.4 `internal/domain/review` に `BoardGroup` (TUI の `group()` から移す)、`internal/domain/actor` に `OpRegisterRepo`、`internal/readmodel` に `CrossRepo`・`CrossRow`、`internal/app` に `Cross` とポート (6 章)
- [ ] 1.5 テスト: design.md 10 章の「読むだけ」「すり替え」「中身を信用しない」「登録」「行」(app と store の層で)

## 2. 画面と出入り (PR 2)
- [ ] 2.1 `cmd/yugao`・`internal/wire`: `ErrNotRepo` のときの横断の画面 (2 章)、`OpenCross`、`WithoutMigrate`、リポジトリに入るときの組み立てを TUI に渡す
- [ ] 2.2 `internal/tui`: 横断の画面 (7.1)、選ぶ画面 (7.2)、キーと `x` の確かめと状態の行の `enter` (7.3)、`Lstat` での読み直し (2 秒ごと)、リポジトリの画面に入る・`esc` で戻る (7.4: 送っている間は戻らない、裏の取り込みを待って閉じる、見出しの `acme ›`)
- [ ] 2.3 archtest: `internal/workspace` は `internal/wire` だけ、`app.Cross.Register`・`Unregister` は `internal/tui` だけ、`store.OpenReadOnly` は `internal/wire` だけ
- [ ] 2.4 テスト: design.md 10 章の「入る・戻る」「起動」(teatest)
- [ ] 2.5 文書 (design.md 11 章): `docs/tui.md`・`docs/install.md`・`docs/requirements.md`・`docs/design/stages.md`・ADR 0106 の結果・glossary・context-map・CLAUDE.md のパッケージの表。ADR 0111 を「採用」にする
