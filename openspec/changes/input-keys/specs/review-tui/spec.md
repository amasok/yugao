## ADDED Requirements

### Requirement: 入力欄のキーの設定
TUI は、`config.toml` の `[keys]` に `input_save`・`input_editor`・`input_preview` を `"キー"` か `["キー", …]` で書くと、入力欄の保存 (と agent に頼む画面の「頼む」)・エディター・整形の確認の既定のキー (`ctrl+s`・`ctrl+e`・`ctrl+p`) をそのキーで置き換え、書かない操作は既定のままにする (MUST)。入力欄のキーの行・整形の確認の見出し・頼む画面のキーの行・`?` のヘルプは、効くキーの 1 つ目で出す。
根拠: 実装で書く (openspec/changes/input-keys design.md 1・4・5 章、Issue #218)

#### Scenario: 保存のキーを変える
- **WHEN** `[keys]` に `input_save = "ctrl+x"` と書いて起動し、差分の行の `c` で開いた入力欄に字を書いて `ctrl+x` を押す
- **THEN** 下書きとして保存され、キーの行は `ctrl+x 下書きとして保存` で始まり、`ctrl+s` を押しても保存されない

#### Scenario: 頼む画面も同じキー
- **WHEN** `input_save = "ctrl+x"` の設定で `@` の頼む画面を開き、`ctrl+x` を押す
- **THEN** 頼みごとが送られ、キーの行に `ctrl+x 頼む` が出る

#### Scenario: 設定が無ければ今のまま
- **WHEN** `[keys]` の無い設定で入力欄を開く
- **THEN** `ctrl+s` で保存、`ctrl+e` でエディター、`ctrl+p` で整形の確認になり、起動時に注意は出ない

### Requirement: 入力欄のキーの設定の誤り
TUI の起動は、`[keys]` の知らない操作名・文字列でない値・空の並び・キーの書き方の誤り・使えないキー (`esc`・`ctrl+c`・`enter`・`tab`・`backspace`・矢印・`ctrl` か `alt` の無い 1 字) を設定の誤りとして断り、画面を開かずに止まる (MUST)。端末によって `backspace`・`tab`・`enter`・`esc` と同じ符号で届く `ctrl+h`・`ctrl+i`・`ctrl+m`・`ctrl+[` も使えないキーとする。`[keys]` の誤りで、MCP・CLI・web の振る舞いは変えない。
根拠: 実装で書く (openspec/changes/input-keys design.md 2 章)

#### Scenario: 使えないキーで止まる
- **WHEN** `[keys]` に `input_save = "esc"`、`input_save = "g"`、`save = "ctrl+x"`、`input_save = []`、`input_save = "shift+a"`、`input_save = "ctrl+m"` のどれかを書いて `yugao tui` を起動する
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

#### Scenario: MCP は止まらない
- **WHEN** `[keys]` に `input_save = "esc"` を書いた設定で `yugao mcp` を起動する
- **THEN** `[keys]` の無いときと同じ道具を出して動く
