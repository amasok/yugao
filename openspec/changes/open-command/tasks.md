# タスク

設計のレビューと利用者の確認 (`APPROVED`) のあとに始める。段は 1 つ = 1 PR (小)。文言は `internal/i18n` の組 (日本語と英語) で、文書は日本語版と英語版を同じコミットで。マイグレーションは無い。テストは一時のフォルダと一時の `XDG_CONFIG_HOME`・`HOME` だけで行い、sleep を使わない。

## 1. 設定・実行・概要の `O` (design.md 2〜5・7 章)

- [ ] 1.1 `internal/settings/settings.go`: `OpenConfig` (`Command`)・印と形の検査・`Config.OpenCommandRefused`。`internal/config/config.go` の `LoadFile` (`validate` の誤りのある設定からは空)、`mcprepos.go` に `checkOpenCommand` (形の検査と、`checkStoreMigrate` と同じ確かめ。`validate` には入れない)。文は `internal/config/text.go`
- [ ] 1.2 `internal/wire`: `OpenCommand` (`store_migrate.go` の `StoreAutoMigrate` と同じ `settingsOutside` の確かめ。リリース版の条件は無し)。断ったわけの文は `internal/wire/text.go`
- [ ] 1.3 `internal/usercmd` (新しい): `Target` の形の確かめ・`Expand`・`Run` (端末なし・新しいセッション・標準エラー 4 KiB・60 秒で待つのをやめる (止めない)・ホームと `PWD`)。`testguard` を入れ、`internal/archtest` の表 (`rules_test.go` の層と import、文を持つなら `texts_test.go`。`env_test.go` の `commandMakersOf` には足さない) に足す
- [ ] 1.4 `cmd/yugao/tui.go`: `wire.OpenCommand` → プロセスに 1 つの動かし手を作り、ダッシュボードとすべてのリポジトリの画面 (`tui.ErrMove` で作り直す画面も) に渡す。断ったわけを起動の注記に足す
- [ ] 1.5 `internal/tui`: `overview.go` の `key` に `O` (design.md 3.1 の表)、`overviewKeysBody` (3.2)、`help_screens_text.go` (設定が効いているときだけ)、文の組、結果のメッセージ (`CrossModel` が世代を見ずに受ける。`m.ctx`・`m.track` を使わない。`late_msgs_test.go` の表に足す。design.md 7 章)
- [ ] 1.6 テスト: design.md 8 章 (設定・形・実行・TUI・MCP と CLI に口が無いこと)
- [ ] 1.7 文書と英語版 (`docs/en/`):
  - `docs/tui.md`: 「PR を出したあと」の「概要」に節「自分のコマンドに PR を渡す (`O`)」(設定の書き方・`{target}`・シェルを通さない・端末を渡さない・60 秒で待つのをやめること (止めない。残った道具は自分で止める)・ホームで動く・失敗の出方・設定が使われない条件・コマンドの本体をエージェントが書ける場所に置かない)、「キー」の表、「下のキーの案内」
  - `docs/install.md` (設定の例)・`docs/troubleshooting.md` (設定の表に `[open] command`、「`O` が効かない」)
  - `docs/mcp.md`・`docs/cli.md`: 動かす口が無いことを 1 行
  - `docs/guide/keys.md` と英語版: `go run -C scripts/helpkeys .` で書き直す (設定があるときだけ出る行の載せ方を、今の条件付きの行に合わせる)
- [ ] 1.8 仕上げ: archive と `npm run -s spec:validate`
