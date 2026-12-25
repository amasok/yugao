# タスク

設計のレビューと利用者の確認 (`APPROVED`) のあとに始める。1 段 = 1 PR。文言は `internal/i18n` の組で、文書は日本語版と英語版を同じコミットで。マイグレーションは無い。テストは一時のリポジトリと一時の `XDG_CONFIG_HOME` だけで行う。

## 1. 設定と TUI の自動 (design.md 2〜5 章。中)

- [ ] 1.1 `internal/settings/settings.go`: `StoreConfig` (`Migrate`)・`Config.StoreMigrateRefused`。`internal/config/config.go` の `validate` と `LoadFile` (誤りのある設定・断った設定からは `"ask"`)、`mcprepos.go` に `checkApproveProposal` と同じ確かめ (書ける権限・`ReadChain`)
- [ ] 1.2 `internal/wire`: 設定の道筋が、登録したリポジトリ・worktree・動かしている場所のリポジトリの中に無いことの確かめ。`approve_proposal.go` の判定を、リポジトリの外の TUI と CLI から呼べる形に分ける (中身は変えない)。断ったわけに、どの登録のせいかを出す
- [ ] 1.3 `internal/store`: 置き場所の確かめを通したあとに、`backups/` に今の版の写しがあるかを名前だけで読む関数 (`backups/` が無ければ作らない)
- [ ] 1.4 `internal/wire/enter.go`: 登録の 1 つを「`workspace.FindRepo` で場所を確かめ直す → 写しの有無を見る → `store.OpenMigrateFrom` → 閉じる」で移す関数 (git を動かさない。結果は、移した・写しの名前・移さなかったわけの種類)。移せなかったら読み直し、今の版なら「もう新しい」にする。`enterError` の文を使う
- [ ] 1.5 `cmd/yugao/tui.go`: 設定が効いていて、リリース版のビルド (`-ldflags` で入れる `main.version` が `dev` でない。`buildVersion` の補った値は使わない) のときだけ、`tui.CrossOptions` に移す関数を渡す。断ったわけを下の行に出す
- [ ] 1.6 `internal/tui` (`cross.go`・`cross_repos.go`・`text_cross.go`): 最初の読みのあとに 1 回だけ順に移す (design.md 3 章の「いつ」の決まり)・進みの行・終わりの 1 行・`R` の行のわけ (低い端末の 1 行の表も)・移している間のキー。新しいメッセージは `late_msgs_test.go` の表に足す
- [ ] 1.7 テスト: design.md 7 章の設定と段 1
- [ ] 1.8 文書: `docs/tui.md` (版の古い store を移して入る)・`docs/install.md` (版を上げるとき)・`docs/troubleshooting.md` と英語版。設定の説明に、確かめの画面の注意 2 つを書く。`docs/design/adr/0111-…` に、設定で許したときの例外と git を動かさないことを足す

## 2. `yugao repos migrate --all` (design.md 6 章。小)

- [ ] 2.1 `internal/cli/repos.go`: `migrate` (`--all`・`--json`)、確かめ (端末か設定)、表示と終了コード。`internal/cli` の `Repos` の面と `internal/wire` の `OpenRepos` に、1.4 の関数をつなぐ
- [ ] 2.2 `cmd/yugao/main.go`: 設定が効いているかを渡す
- [ ] 2.3 テスト: design.md 7 章の段 2
- [ ] 2.4 文書: `docs/cli.md` (`yugao repos`)・`docs/mcp.md` (移さないままであること) と英語版
- [ ] 2.5 仕上げ: archive と `npm run -s spec:validate`
