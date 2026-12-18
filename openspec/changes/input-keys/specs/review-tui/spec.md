## ADDED Requirements

### Requirement: 入力欄のキーの設定
TUI は、`config.toml` の `[keys]` に `input_save`・`input_editor`・`input_preview` を `"キー"` か `["キー", …]` で書くと、入力欄の保存 (と agent に頼む画面の「頼む」)・エディター・整形の確認の既定のキー (`ctrl+s`・`ctrl+e`・`ctrl+p`) をそのキーで置き換え、書かない操作は既定のままにする (MUST)。入力欄のキーの行・整形の確認の見出し・頼む画面のキーの行・`?` のヘルプは、効くキーの 1 つ目で出す。
根拠: 実装で書く (openspec/changes/input-keys design.md 1・4・5 章、Issue #218)

#### Scenario: 保存のキーを変える
- **WHEN** `[keys]` に `input_save = "ctrl+g"` と書いて起動し、差分の行の `c` で開いた入力欄に字を書いて `ctrl+g` を押す
- **THEN** 下書きとして保存され、キーの行は `ctrl+g 下書きとして保存` で始まり、`ctrl+s` を押しても保存されない

#### Scenario: 頼む画面も同じキー
- **WHEN** `input_save = "ctrl+g"` の設定で `@` の頼む画面を開き、`ctrl+g` を押す
- **THEN** 頼みごとが送られ、キーの行に `ctrl+g 頼む` が出る

#### Scenario: 設定が無ければ今のまま
- **WHEN** `[keys]` の無い設定で入力欄を開く
- **THEN** `ctrl+s` で保存、`ctrl+e` でエディター、`ctrl+p` で整形の確認になり、起動時に注意は出ない

### Requirement: 入力欄のキーの設定の誤り
TUI の設定を読む所は、`[keys]` の知らない操作名・文字列でない値・空の並び・キーの書き方の誤り・使えないキー (`esc`・`ctrl+c`・`enter`・`tab`・`backspace`・矢印・`ctrl` か `alt` の無い 1 字) を設定の誤りとして断り、起動を止める (MUST)。
根拠: 実装で書く (openspec/changes/input-keys design.md 2 章)

#### Scenario: 使えないキーで止まる
- **WHEN** `[keys]` に `input_save = "esc"`、`input_save = "g"`、`save = "ctrl+g"`、`input_save = []`、`input_save = "shift+a"` のどれかを書いて `yugao tui` を起動する
- **THEN** 設定の誤り (`keys.input_save` か `keys.save` を名指す) で止まり、画面を開かない

### Requirement: 入力欄のキーの重なりの注意
TUI は、3 つの操作どうしで同じキーになるときと、入力欄がもともと使うキーを `[keys]` に書いたときは、起動を止めず、起動時に下の行で注意を出し、設定を優先する (MUST)。重なりは `input_save`・`input_editor`・`input_preview` の順で先の操作が効く。
根拠: 実装で書く (openspec/changes/input-keys design.md 3 章)

#### Scenario: 重なりは注意を出して先の操作が効く
- **WHEN** `input_save = "ctrl+p"` と書いて起動し、入力欄で `ctrl+p` を押す
- **THEN** 起動時の下の行に `input_save` と `input_preview` が同じキー「ctrl+p」だという注意が出て、`ctrl+p` で保存される

#### Scenario: 入力欄がもともと使うキー
- **WHEN** `input_save = "ctrl+k"` と書いて起動し、入力欄で `ctrl+k` を押す
- **THEN** 起動時の下の行に「ctrl+k」は入力欄がもともと使うキーだという注意が出て、`ctrl+k` で保存され、行末まで消えない
