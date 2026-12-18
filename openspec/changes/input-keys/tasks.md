# タスク

設計のレビューと、利用者の確認 (`APPROVED`) のあとに実装する。1 段階・1 ブランチ (`input-keys-1`)・1 PR。マイグレーションは無い。

テストは偽 (`fake_test.go`) で、`XDG_CONFIG_HOME` は一時ディレクトリ。新しい文は組 (`i18n.New`)。文書は `docs/tui.md` と `docs/en/tui.md` を同じブランチで直す。設定ファイル (利用者が書く文字列) を読む変更なので、レビューに「誤った値が画面・エラーに制御文字のまま出ないか」の観点を入れる。

## 1. `[keys]` で入力欄のキーを変える

- [ ] 1.1 `internal/settings/settings.go`: `Config.Keys map[string]any` (`toml:"keys"`)。`internal/settings/keys.go` (新): 操作名の定数 `InputSave`・`InputEditor`・`InputPreview`、並び `InputKeyActions`、既定 `DefaultInputKeys`、`(Config) KeyBindings() (map[string][]string, error)` (design.md 2 章の誤り)、キーの形と使えないキーの `checkKey` (2.1・2.2)
- [ ] 1.2 `internal/config/config.go`: `validate` で `c.KeyBindings()` を呼ぶ
- [ ] 1.3 `internal/tui/input_keys.go` (新): `Model` の効くキーの表 (`Options.InputKeys` を既定に重ねる)・押したキーから操作を引く `inputAction` (並びの順)・注意 `InputKeyNotes(l, bindings) []string` (textarea のキーは `newTextarea()` の `KeyMap` の `key.Binding` から集め、頼む画面の `shift+tab` を足す。design.md 3 章)
- [ ] 1.4 `internal/tui/tui.go`: `Options.InputKeys`。`New` で表を作り、`Run` で注意を下の行に出す (`LocalBase` の後ろに続ける)。`internal/tui/cross.go`: `CrossOptions.InputKeys`、`RunCross` で注意を出す。`internal/tui/dash_peek.go` の `peekStart` に渡す `Options` に `InputKeys` を写す
- [ ] 1.5 `internal/tui/input.go`: `inputKey` の `ctrl+s`・`ctrl+e`・`ctrl+p` を `inputAction` に替える。`inputKeys` のキーの行と `renderInput` の整形の確認の見出しを組 (`tInputKeysLine`・`tInputKeysEditor`・`tInputKeysPreview`・`tInputPreviewHead`) にし、効くキーの 1 つ目を入れる
- [ ] 1.6 `internal/tui/ask_agent.go`: `askView.press` の `ctrl+s` を `input_save` のキーに替える (`esc` の次、`tab` の前)。`tAskKeys` を `%s` を受ける組にし、`keys`・`help` で入れる。`internal/tui/help_text.go` の `tHelpInput` を `%s` 3 つの組にし、`internal/tui/render.go` の呼ぶ所で入れる
- [ ] 1.7 `cmd/yugao/tui.go`: `cfg.KeyBindings()` を `screenOptions.inputKeys` に入れ、`repoOptions` (`tui.Options.InputKeys`)・`runCross` (`CrossOptions.InputKeys`)・`peekFunc` の `tui.Options` に渡す
- [ ] 1.8 文書: `docs/tui.md` に「入力欄のキーの設定 (`[keys]`)」の節 (操作名と既定の表、例、使えないキー、注意が出るとき、`ctrl+s` を手放すと textarea に渡ること) を足し、「キー」の表の入力欄の行と「エディター」の節から指す。`docs/en/tui.md` も同じに
- [ ] 1.9 テスト: design.md 7 章。`internal/settings`・`internal/config`・`internal/tui` (`-run` で入力欄・頼む画面・ヘルプ・注意)
