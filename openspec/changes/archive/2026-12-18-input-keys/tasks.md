# タスク

設計のレビューと、利用者の確認 (`APPROVED`) のあとに実装する。1 段階・1 ブランチ (`input-keys-1`)・1 PR。マイグレーションは無い。

テストは偽 (`fake_test.go`) で、`XDG_CONFIG_HOME` は一時ディレクトリ。新しい文は組 (`i18n.New`)。文書は `docs/tui.md` と `docs/en/tui.md` を同じブランチで直す。設定ファイル (利用者が書く文字列) を読む変更なので、レビューに「誤った値が画面・エラーに制御文字のまま出ないか」の観点を入れる。

## 1. `[keys]` で入力欄のキーを変える

- [x] 1.1 `internal/settings/settings.go`: `Config.Keys map[string]any` (`toml:"keys"`)。`internal/settings/keys.go` (新): 操作名の定数 `InputSave`・`InputEditor`・`InputPreview`、並び `InputKeyActions`、既定 `DefaultInputKeys`、`(Config) KeyBindings() (map[string][]string, error)` (design.md 2 章の誤り。名前の順に見る、名前と値は termsafe を通して `%q`、重複を除く)、キーの検査 `CheckKey` (2.1・2.2)。`internal/config` は変えない
- [x] 1.2 `internal/tui/input_keys.go` (新): `Model` の効くキーの表 `inKeys` (`Options.InputKeys` を既定に重ね、`CheckKey` を通らないキーは捨てる)・押したキーから操作を引く `inputAction` (並びの順)・表示に使う実際に効くキー (design.md 5 章)・注意 `InputKeyNotes(l, bindings) []string` (textarea のキーは `newTextarea()` の `KeyMap` の `key.Binding` から集め、頼む画面の `shift+tab` を足す。3 章)
- [x] 1.3 `internal/tui/tui.go`: `Options.InputKeys`・`Options.StartNotes`。`New` で `inKeys` を作り、`StartNotes` を `LocalBase` の後ろに出す。`internal/tui/cross.go`: `CrossOptions.InputKeys`・`CrossOptions.StartNotes`、`Init` で `StartNotice` の後ろに出す (無ければエラーの色にしない)。`Start`・`StartRepo` で直接入る画面の `Options.StartNotes` に移す (3.1)。`internal/tui/dash_peek.go` の `peekStart` に渡す手で写す `Options` に `InputKeys` を足す
- [x] 1.4 `internal/tui/input.go`: `inputKey` の `ctrl+s`・`ctrl+e`・`ctrl+p` を `inputAction` に替える。`inputKeys` のキーの行を部分ごとの組 (`tInputKeySave`・`tInputKeyEditor`・`tInputKeyPreview`・`tInputKeyBack`・`tInputKeyCancel`) をつなぐ形に、`renderInput` の整形の確認の見出しを `tInputPreviewHead` にし、実際に効くキーの 1 つ目を入れる
- [x] 1.5 `internal/tui/ask_agent.go`: `askView.press` の `ctrl+s` を `input_save` のキーに替える (`esc` の次、`tab` の前)。`tAskKeys` を `%s` を受ける組にし、`keys`・`help` で入れる。`internal/tui/help_text.go` の `tHelpInput` を `%s` 3 つの組にし、`internal/tui/render.go` の呼ぶ所で入れる
- [x] 1.6 `cmd/yugao/tui.go`: 画面を開く前に `cfg.KeyBindings()` を呼び、誤りなら止める。結果を `screenOptions.inputKeys` に入れ、`repoOptions` (`tui.Options.InputKeys`)・`runCross` (`CrossOptions.InputKeys`)・`peekFunc` の `tui.Options` に渡す。`tui.InputKeyNotes` の文を、最初の画面 (`tui.Run` に渡す `Options` か `runCross` の `CrossOptions`) の `StartNotes` にだけ入れる
- [x] 1.7 文書: `docs/tui.md` に「入力欄のキーの設定 (`[keys]`)」の節 (操作名と既定の表、例 (`ctrl+x` など textarea の使わないキー)、使えないキー、注意が出るとき (`ctrl+g` は全部を選ぶキーなので注意が出る、など)、手放した既定のキーは textarea に渡ること、macOS では Option を Meta にしないと `alt+…` が字として届くこと、`ctrl+数字`・`ctrl+記号` は端末によって届かないこと) を足し、「キー」の表の入力欄の行と「エディター」の節から指す。`docs/en/tui.md` も同じに
- [x] 1.8 テスト: design.md 7 章。`internal/settings`・`cmd/yugao`・`internal/tui` (`-run` で入力欄・頼む画面・ヘルプ・注意・プレビュー)
