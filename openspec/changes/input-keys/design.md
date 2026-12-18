# 設計: 入力欄のキーを `[keys]` で変える (`input-keys`)

Issue #218。範囲・形・ぶつかるキー・表示は、Issue のコメントの案 A で質問者と合意済み。形は asagao の `[keys]` (`internal/settings` の `KeyBindings`、`internal/tui/keymap.go` の `withBindings`・`KeyConflicts`、docs/tui.md の「見た目とキーの設定」) にそろえる。

## 1. 設定の形

```toml
[keys]
input_save = "ctrl+g"                 # 1 つ
input_preview = ["ctrl+o", "f2"]      # いくつでも (表示は 1 つ目)
```

| 操作名 | 既定 | 効く所 |
|---|---|---|
| `input_save` | `ctrl+s` | 入力欄の保存 (下書きとして保存・会話に置く・説明や題の保存)、agent に頼む画面 (`@`) の「頼む」 |
| `input_editor` | `ctrl+e` | 入力欄のエディター |
| `input_preview` | `ctrl+p` | 入力欄の整形の確認 / 入力に戻る |

- 書いた操作は、既定のキーを**置き換える** (足すのではない)。`input_save = "ctrl+g"` なら `ctrl+s` は保存にならず、入力欄 (textarea) にそのまま渡る (textarea は `ctrl+s` を使わないので何も起きない)。`ctrl+e`・`ctrl+p` を手放すと、textarea の行末・前の行に戻る。
- 書かない操作・`[keys]` の無い設定は、今のキーのまま。
- 並びの順 `input_save` → `input_editor` → `input_preview` を、重なったときの効く順にする (4 章)。
- 理由: asagao と同じ書き方なら、両方を使う人が迷わない。ask の「送る」を `input_save` に含めるのは合意どおり (どちらも「書いたものを確定する」キーで、prefix とぶつかる人は両方を変えるため)。

## 2. 起動を止めるもの (設定の誤り)

`config.LoadFile` の `validate` で断る。ほかの設定の誤り (`ui.theme` など) と同じく、`config.toml` を読むすべての入り口 (TUI・CLI・MCP・web) が止まる。

| 誤り | 例 | エラー (英語、`validate` のほかの文と同じ形) |
|---|---|---|
| 知らない操作名 | `save = "ctrl+g"` | `keys.save: unknown action (want input_save, input_editor or input_preview)` |
| 文字列でも文字列の並びでもない | `input_save = 1`・`["ctrl+g", 2]` | `keys.input_save: want a key or a list of keys` |
| 空の並び | `input_save = []` | `keys.input_save: no key` |
| キーの書き方の誤り | `"Ctrl+G"`・`"ctrl+x+y"`・`"shift+a"` | `keys.input_save: "Ctrl+G" is not a key (like "ctrl+g", "alt+s" or "f2")` |
| 使えないキー | `"esc"`・`"g"`・`"up"` | `keys.input_save: "esc" cannot be used (esc, ctrl+c, enter, tab, backspace, the arrows and a key without ctrl or alt are kept)` |

- 値は termsafe を通してから `%q` で出す (ほかの `validate` の文と同じ)。
- 空の並びを断る理由: その操作をキーで使えなくなる (保存できない入力欄になる)。

### 2.1 キーの書き方

Bubble Tea v2 の `KeyPressMsg.String()` が返す形と同じ文字列だけを受け、そのまま比べる (直さない)。

- 形: `[ctrl+][alt+][shift+]<もと>`。修飾は `ctrl`・`alt`・`shift` の順で、それぞれ 1 回まで、小文字。
- `<もと>`: 英小文字 1 字・数字 1 字・ASCII の記号 1 字 (`+` と空白を除く)、または名前 `f1`〜`f12`・`home`・`end`・`pgup`・`pgdown`・`delete`・`insert`・`space`。
- `shift+` は名前のキーとだけ使える (`shift+a` は端末が `A` として送り、`String()` が `A` になるので、書いても効かない。誤りとして断る)。大文字の字も断る (`A` は修飾の無い 1 字、`ctrl+A` は効かない形)。
- 理由: 効かない書き方を受けると、設定したのに何も起きない。形を絞って、書いた時点で分かるようにする。

### 2.2 使えないキー

`esc`・`ctrl+c`・`enter`・`tab`・`backspace`・`up`・`down`・`left`・`right`、修飾 (`ctrl`・`alt`) の無い 1 字 (`<もと>` が字・数字・記号・`space` で、`ctrl+`・`alt+` の無いもの)。

- 理由: `esc` (やめる)・`ctrl+c` (終わる) は抜け道として残す。`enter`・`tab`・`backspace`・矢印と修飾の無い字は、入力欄で字・改行・移動として要る (合意どおり)。
- 修飾の付いた矢印 (`ctrl+left` など)・`home` などは使えるが、textarea が使うので 3 章の注意になる。

## 3. 注意だけ出すもの

次のときは起動を止めず、設定を優先し、起動時に下の行で注意を出す (合意どおり。asagao の `KeyConflicts` と同じ形)。

1. **操作どうしの重なり**: 2 つの操作の効くキー (設定か既定) に同じキーがあり、少なくとも一方を設定で書いたとき。先に並ぶ操作だけが効く。
   - 例: `input_save = "ctrl+p"` (`input_preview` は既定の `ctrl+p`) → `[keys] input_save と input_preview が同じキー「ctrl+p」です (先に並ぶ input_save だけが動きます)`
2. **入力欄がもともと使うキー**: 設定で書いたキーが、textarea のキー (`newTextarea()` の `KeyMap` の全部の `key.Binding` のキー。例: `ctrl+a` 行頭・`ctrl+k` 行末まで消す・`ctrl+g` 全部を選ぶ・`home`) か、頼む画面の `shift+tab` (前の欄) のとき。設定の操作が先に効き、もとの働きは使えなくなる。1 に当たるキーは 1 だけを出す。
   - 例: `input_save = "ctrl+k"` → `[keys] input_save の「ctrl+k」は入力欄がもともと使うキーです (設定の input_save が効きます)`
   - textarea のキーは、bubbles の `textarea.DefaultKeyMap` を手で写さず、`newTextarea()` の `KeyMap` から集める (bubbles を上げてキーが増えても、注意がずれない)。既定のキー (`ctrl+e`・`ctrl+p` も textarea のキー) は書いていないので注意にならない。

- 出し方: `注意: <文>。<文>` を、TUI の最初の画面 (リポジトリの中の `tui.Run`、横断の `tui.RunCross`) の下の行に 1 回出す。横断の画面から入ったリポジトリの画面では繰り返さない。ほかの起動時の知らせ (`Options.LocalBase`)があるときは、その後ろに 2 つの空白で続ける。
- 文は i18n の組 (`tInputKeyConflict`・`tInputKeyTextarea`・`tInputKeyNote`・`tInputKeyNoteJoin`)。キーは 2.1 の形を通ったものだけなので ASCII で、termsafe は要らない。
- 理由: 入力欄のキーをわざと手放す使い方 (例: `ctrl+k` を使わない人) を残す (合意 3 の A)。

## 4. 押したときの振る舞い

- 入力欄 (`input.go` の `inputKey`): `esc`・`ctrl+c` を今のまま先に見る。次に `input_save` → `input_editor` → `input_preview` の順に、押したキー (`k.String()`) が効くキーに入るかを見る。どれでもなければ今のまま (整形の確認中は何もしない、それ以外は textarea へ)。
- 頼む画面 (`ask_agent.go` の `askView.press`): `esc` を先に見て、次に `input_save` のキーで `submit`、そのあと `tab`・`shift+tab`。`shift+tab` を `input_save` に書いたときは「頼む」が効く (3 章 2 の注意)。
- 効くキーは `Model` が持つ `inputKeys` (操作ごとのキーの並び。設定で上書きした既定) から引く。`tui.Options.InputKeys`・`CrossOptions.InputKeys` (`map[string][]string`、設定に書いた操作だけ) から `New`・`NewCross` で作る。

## 5. 表示

効くキーの 1 つ目で出す。固定の文は `%s` でキーを受ける i18n の組にする。

```
入力欄 (input_save = "ctrl+g"、ほかは既定):
 ╭ src/a.go の 12 行 (right) ─────────────────────────────╮
 │ ▏ここは境界を見たほうがよさそう                         │
 ╰────────────────────────────────────────────────────────╯
 ctrl+g 下書きとして保存  ctrl+e $EDITOR  ctrl+p 整形の確認  esc やめる

整形の確認 (input_preview = ["ctrl+o", "f2"]):
 コメントを書く ─ 整形の確認 (ctrl+o で入力に戻る)
 …
 ctrl+o 入力に戻る  ctrl+s 下書きとして保存  esc やめる

頼む画面 (input_save = "ctrl+g"):
 tab 欄  j/k 選ぶ  r/f/v 何を頼むか  space 入れる/外す  ctrl+g 頼む  esc やめる

? のヘルプ:
 入力欄     ctrl+g 保存  ctrl+e $EDITOR  ctrl+p 整形の確認 / 入力に戻る  esc やめる (入力中は H・L・j なども字として入る)

起動時の下の行 (input_save = "ctrl+k"):
 注意: [keys] input_save の「ctrl+k」は入力欄がもともと使うキーです (設定の input_save が効きます)
```

| 場所 | 今 | 組 |
|---|---|---|
| `inputKeys` のキーの行 (3 つの形) | 日本語の決め打ち | `tInputKeysLine`・`tInputKeysEditor`・`tInputKeysPreview` (`%s` 2〜3 つ) |
| `renderInput` の見出し | `" ─ 整形の確認 (ctrl+p で入力に戻る)"` | `tInputPreviewHead` (`%s` 1 つ) |
| `tAskKeys` | 組 (キーは決め打ち) | `%s` 1 つを受ける形に |
| `tHelpInput` | 組 (キーは決め打ち) | `%s` 3 つを受ける形に |

- この変更で組にするのは、この表の文だけ。`renderInput` のほかの日本語 (「コメントを書く」など) は今のまま。

## 6. 設定から画面まで

- `internal/settings`: `Config.Keys map[string]any` (`toml:"keys"`)。`keys.go` (新) に操作名 `InputSave`・`InputEditor`・`InputPreview`、その並び `InputKeyActions`、既定 `DefaultInputKeys`、`(Config) KeyBindings() (map[string][]string, error)` (2 章の誤りをすべて見る。書いた操作だけを返す)、キーの形 `checkKey`。設定の型の層に置くのは、`config` (読む所) と `tui` (使う所) の両方が同じ名前と既定を使うため。
- `internal/config`: `validate` が `c.KeyBindings()` を呼び、誤りを返す。
- `cmd/yugao/tui.go`: `cfg.KeyBindings()` を `screenOptions.inputKeys` に入れ、`repoOptions` が `tui.Options.InputKeys`、`runCross` が `CrossOptions.InputKeys` に渡す。入れ子の画面の作り (`dash_peek.go` のこのリポジトリの写し、`cmd/yugao/tui.go` の `peekFunc` の `tui.Options`) にも渡す。
- `internal/tui`: `input_keys.go` (新) に、効くキーの表 (`inputKeys`)・押したキーの引き (`inputAction`)・注意 (`InputKeyNotes(l, bindings) []string`、`Run`・`RunCross` が下の行に出す)。

## 7. テスト

- `settings`: 2 章の表の誤りそれぞれ、2.1 の受ける形・断る形 (`shift+a`・`ctrl+A`・`alt+shift+f1` を受けるなど)、2.2 の各キー、書かない操作が返らない。
- `config`: `[keys]` の誤りで `LoadFile` が誤りを返す。`[keys]` が無ければ今と同じ。
- `tui` (偽で): 設定したキーで保存・エディター・整形の確認・頼むが動き、手放した既定のキーは textarea に渡る。重なりは先の操作が効く。キーの行・見出し・頼む画面・`?` が 1 つ目のキーで出る (日本語と英語)。`InputKeyNotes` の 1・2 の文と、既定だけのとき注意が無いこと。最初の画面の下の行に出て、横断の画面から入った画面では出ないこと。
