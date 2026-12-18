# 設計: 入力欄のキーを `[keys]` で変える (`input-keys`)

Issue #218。範囲・形・ぶつかるキー・表示は、Issue のコメントの案 A で質問者と合意済み。形は asagao の `[keys]` (`internal/settings` の `KeyBindings`、`internal/cli/tui.go` の起動時の操作名の検査、`internal/tui/keymap.go` の `withBindings`・`KeyConflicts`、docs/tui.md の「見た目とキーの設定」) にそろえる。

## 1. 設定の形

```toml
[keys]
input_save = "ctrl+x"                 # 1 つ
input_preview = ["ctrl+o", "f2"]      # いくつでも (表示は 5 章)
```

| 操作名 | 既定 | 効く所 |
|---|---|---|
| `input_save` | `ctrl+s` | 入力欄の保存 (下書きとして保存・会話に置く・説明や題の保存)、agent に頼む画面 (`@`) の「頼む」 |
| `input_editor` | `ctrl+e` | 入力欄のエディター |
| `input_preview` | `ctrl+p` | 入力欄の整形の確認 / 入力に戻る |

- 書いた操作は、既定のキーを**置き換える** (足すのではない)。`input_save = "ctrl+x"` なら `ctrl+s` は保存にならず、入力欄 (textarea) にそのまま渡る (textarea は `ctrl+s` を使わないので何も起きない)。`ctrl+e`・`ctrl+p` を手放すと、textarea の行末・前の行に戻る。
- 書かない操作・`[keys]` の無い設定は、今のキーのまま。
- 並びの順 `input_save` → `input_editor` → `input_preview` を、重なったときの効く順にする (3・4 章)。
- 同じ操作の並びに同じキーを 2 回書いたときは 1 つにまとめる。
- 理由: asagao と同じ書き方なら、両方を使う人が迷わない。ask の「送る」を `input_save` に含めるのは合意どおり (どちらも「書いたものを確定する」キーで、prefix とぶつかる人は両方を変えるため)。

## 2. 起動を止めるもの (設定の誤り)

`yugao tui` (と引数つきの `yugao`) の起動 (`cmd/yugao/tui.go`、画面を開く前) で `cfg.KeyBindings()` を呼び、誤りなら画面を開かずに止める。`config.validate` には入れない。

- 理由: `validate` で断ると、`config.toml` を読む MCP (`[mcp] repos` を空として動き続ける)・web・CLI の振る舞いが、TUI のキーの書き間違いで黙って変わる。止めるのは入力欄のある TUI だけにする (asagao も、操作名の検査は TUI の起動でしている)。TOML の形の誤り (読めない) は今までどおり `LoadFile` で止まる。

| 誤り | 例 | エラー (英語。`validate` のほかの文と同じ形) |
|---|---|---|
| 知らない操作名 | `save = "ctrl+x"` | `keys."save": unknown action (want input_save, input_editor or input_preview)` |
| 文字列でも文字列の並びでもない | `input_save = 1`・`["ctrl+x", 2]` | `keys.input_save: want a key or a list of keys` |
| 空の並び | `input_save = []` | `keys.input_save: no key` |
| キーの書き方の誤り | `"Ctrl+X"`・`"ctrl+x+y"`・`"shift+a"` | `keys.input_save: "Ctrl+X" is not a key (like "ctrl+x", "alt+s" or "f2")` |
| 使えないキー | `"esc"`・`"g"`・`"ctrl+m"` | `keys.input_save: "esc" cannot be used (esc, ctrl+c, enter, tab, backspace, the arrows, keys a terminal may send as one of them, and a key without ctrl or alt are kept)` |

- 利用者が書いた名前と値は、termsafe を通してから `%q` で出す (TOML の引用符つきのキー・文字列には制御文字を書ける)。知らない操作名は `%q` のまま出し、操作名として正しいものだけ引用符なしで出す。
- 誤りは、操作名を並べ替えた順 (知らない名前は名前の順のあと) に見て、最初の 1 つを返す (`Keys` は map なので、毎回同じ誤りが出るように)。
- 空の並びを断る理由: その操作をキーで使えなくなる (保存できない入力欄になる)。

### 2.1 キーの書き方

Bubble Tea v2 の `KeyPressMsg.String()` が返す形と同じ文字列だけを受け、そのまま比べる (直さない)。

- 形: `[ctrl+][alt+][shift+]<もと>`。修飾は `ctrl`・`alt`・`shift` の順で、それぞれ 1 回まで、小文字。
- `<もと>`:
  - 1 字: 英小文字・数字・ASCII の記号 (`+` と空白を除く)。
  - 名前: `f1`〜`f12`・`home`・`end`・`pgup`・`pgdown`・`delete`・`insert`・`space`・`esc`・`enter`・`tab`・`backspace`・`up`・`down`・`left`・`right`。
- `shift+` は名前とだけ使える (`shift+a` は端末が `A` として送り、`String()` が `A` になるので、書いても効かない。書き方の誤りとして断る)。大文字の字も断る (`A` は修飾の無い 1 字、`ctrl+A` は効かない形)。
- 理由: 効かない書き方を受けると、設定したのに何も起きない。形を絞って、書いた時点で分かるようにする。

### 2.2 使えないキー

書き方が正しくても、次のキーそのもの (文字列として同じもの) は断る。

| キー | 理由 |
|---|---|
| `esc`・`ctrl+c` | やめる・終わるの抜け道として残す |
| `enter`・`tab`・`backspace`・`up`・`down`・`left`・`right` | 入力欄で改行・字・移動として要る (合意どおり) |
| `ctrl+h`・`ctrl+i`・`ctrl+m`・`ctrl+[` | 拡張キーボードの無い端末では backspace・tab・enter・esc と同じ符号で届く。効かないか、backspace で保存されてしまう |
| 修飾 (`ctrl`・`alt`) の無い 1 字と `space` (`shift+space` も) | 字として入力できなくなる (合意どおり) |

- 修飾の付いた名前のキー (`shift+tab`・`alt+enter`・`ctrl+left`・`shift+up` など) と、`home` などは使える。textarea や頼む画面が使うキーなら 3 章の注意になる。
- 理由 (`ctrl+h` などを足したこと): 合意の「`esc`・`enter`・`tab`・`backspace` は使えない」を、端末の別名ですり抜けさせないため。合意の範囲を広げるのではなく、同じキーを別の書き方で塞ぐだけ。

## 3. 注意だけ出すもの

次のときは起動を止めず、設定を優先し、起動時に下の行で注意を出す (合意どおり。asagao の `KeyConflicts` と同じ形)。

1. **操作どうしの重なり**: 2 つの操作の効くキー (設定か既定) に同じキーがあり、少なくとも一方を設定で書いたとき。先に並ぶ操作だけが効く。
   - 例: `input_save = "ctrl+p"` (`input_preview` は既定の `ctrl+p`) → `[keys] input_save と input_preview が同じキー「ctrl+p」です (先に並ぶ input_save だけが動きます)`
2. **入力欄がもともと使うキー**: 設定で書いたキーが、textarea のキー (`newTextarea()` の `KeyMap` の全部の `key.Binding` のキー。例: `ctrl+a` 行頭・`ctrl+k` 行末まで消す・`ctrl+g` 全部を選ぶ・`home`) か、頼む画面の `shift+tab` (前の欄) のとき。設定の操作が先に効き、もとの働きは使えなくなる。1 に当たるキーは 1 だけを出す。
   - 例: `input_save = "ctrl+k"` → `[keys] input_save の「ctrl+k」は入力欄がもともと使うキーです (設定の input_save が効きます)`
   - textarea のキーは、bubbles の `textarea.DefaultKeyMap` を手で写さず、`newTextarea()` の `KeyMap` から集める (bubbles を上げてキーが増えても、注意がずれない)。既定のキー (`ctrl+e`・`ctrl+p` も textarea のキー) は書いていないので注意にならない。
- 注意は、操作の並びの順・書いたキーの順で作り、毎回同じ順で出す。
- 文は i18n の組 (`tInputKeyConflict`・`tInputKeyTextarea`・`tInputKeyNote`・`tInputKeyNoteJoin`)。キーは 2.1 の形を通ったものだけなので ASCII で、termsafe は要らない。tui の側でも、2.1・2.2 を通らないキー (検査を経ない呼び方、テストなど) は捨てて、この前提を崩さない。

### 3.1 注意の出し方

- `cmd/yugao/tui.go` が `tui.InputKeyNotes(lang, bindings)` で文を作り、最初の画面の分だけ `tui.Options.StartNotes` か `tui.CrossOptions.StartNotes` (`[]string`) に入れる。横断の画面から入ったリポジトリの画面 (`repoOptions` を通るもの) には入れない (繰り返さない)。
- `New` は `LocalBase` の知らせの後ろに、`NewCross` (`Init` の `StartNotice` を出す所) は `StartNotice` の後ろに、`注意: <文>。<文>` を 2 つの空白で続けて下の行に出す。`StartNotice` が無いときは、注意だけで、エラーの色にしない。
- `yugao tui <change>` (`CrossOptions.Start`) や bare (`StartRepo`) のように、横断の画面からすぐにリポジトリの画面に入るときは、横断の画面が持っている注意を、その最初に入った画面の `Options.StartNotes` に移して出す (横断の画面の下の行は見えないため)。
- 長くて 1 行に収まらないときは、ほかの下の行の知らせと同じく幅で切る (全部は文書の注意の表で分かる)。
- 理由: `Run`・`RunCross` は端末を取るので偽のテストから呼べない。`New`・`NewCross` で出せば、偽のテストで確かめられる。

## 4. 押したときの振る舞い

- 入力欄 (`input.go` の `inputKey`): `esc`・`ctrl+c` を今のまま先に見る。次に `input_save` → `input_editor` → `input_preview` の順に、押したキー (`k.String()`) が効くキーに入るかを見る。どれでもなければ今のまま (整形の確認中は何もしない、それ以外は textarea へ)。
- 頼む画面 (`ask_agent.go` の `askView.press`): `esc` を先に見て、次に `input_save` のキーで `submit`、そのあと `tab`・`shift+tab`。`shift+tab` を `input_save` に書いたときは「頼む」が効く (3 章 2 の注意)。
- 効くキーは `Model` が持つ表 `inKeys` (操作ごとのキーの並び。設定で上書きした既定) から引く。`tui.Options.InputKeys`・`CrossOptions.InputKeys` (`map[string][]string`、設定に書いた操作だけ) から `New`・`NewCross` で作る。名前を `inKeys` にするのは、今のメソッド `(*Model) inputKeys()` とぶつけないため。

## 5. 表示

各操作で、**実際に効くキー** (先に並ぶ操作に取られたキーを除いたもの) の 1 つ目で出す。1 つも残らない操作は、キーの行から外す (注意に出ているので)。例: `input_preview = ["ctrl+s", "f2"]` で `input_save` が既定なら、整形の確認は `f2` と出す。固定の文は `%s` でキーを受ける i18n の組にする。

```
入力欄 (input_save = "ctrl+x"、ほかは既定):
 ╭ src/a.go の 12 行 (right) ─────────────────────────────╮
 │ ▏ここは境界を見たほうがよさそう                         │
 ╰────────────────────────────────────────────────────────╯
 ctrl+x 下書きとして保存  ctrl+e $EDITOR  ctrl+p 整形の確認  esc やめる

整形の確認 (input_preview = ["ctrl+o", "f2"]):
 コメントを書く ─ 整形の確認 (ctrl+o で入力に戻る)
 …
 ctrl+o 入力に戻る  ctrl+s 下書きとして保存  esc やめる

頼む画面 (input_save = "ctrl+x"):
 tab 欄  j/k 選ぶ  r/f/v 何を頼むか  space 入れる/外す  ctrl+x 頼む  esc やめる

? のヘルプ:
 入力欄     ctrl+x 保存  ctrl+e $EDITOR  ctrl+p 整形の確認 / 入力に戻る  esc やめる (入力中は H・L・j なども字として入る)

起動時の下の行 (input_save = "ctrl+g"):
 注意: [keys] input_save の「ctrl+g」は入力欄がもともと使うキーです (設定の input_save が効きます)
```

| 場所 | 今 | 組 |
|---|---|---|
| `inputKeys` のキーの行 (3 つの形) | 日本語の決め打ち | 部分ごとの組 `tInputKeySave`・`tInputKeyEditor`・`tInputKeyPreview`・`tInputKeyBack` (`%s` 1 つ) と `tInputKeyCancel` を、今の並びで 2 つの空白でつなぐ (キーの残らない操作の部分は入れない) |
| `renderInput` の見出し | `" ─ 整形の確認 (ctrl+p で入力に戻る)"` | `tInputPreviewHead` (`%s` 1 つ。整形の確認のキーが残らないときは `(esc でやめる)` の組) |
| `tAskKeys` | 組 (キーは決め打ち) | `%s` 1 つを受ける形に |
| `tHelpInput` | 組 (キーは決め打ち) | `%s` 3 つを受ける形に |

- この変更で組にするのは、この表の文だけ。`renderInput` のほかの日本語 (「コメントを書く」など) は今のまま。

## 6. 設定から画面まで

- `internal/settings`: `Config.Keys map[string]any` (`toml:"keys"`)。`keys.go` (新) に操作名 `InputSave`・`InputEditor`・`InputPreview`、その並び `InputKeyActions`、既定 `DefaultInputKeys`、`(Config) KeyBindings() (map[string][]string, error)` (2 章の誤りをすべて見る。書いた操作だけを、重複を除いて返す)、キーの検査 `CheckKey` (2.1・2.2。tui も 3 章の捨てる所で使う)。設定の型の層に置くのは、`cmd/yugao` (止める所) と `tui` (使う所) の両方が同じ名前・既定・検査を使うため。
- `internal/config`: 変えない (2 章の理由)。
- `cmd/yugao/tui.go`: `cfg.KeyBindings()` の誤りで止める。結果を `screenOptions.inputKeys` に入れ、`repoOptions` が `tui.Options.InputKeys`、`runCross` が `CrossOptions.InputKeys`、`peekFunc` の `tui.Options` にも渡す。最初の画面にだけ `StartNotes` (3.1)。
- `internal/tui`: `input_keys.go` (新) に、効くキーの表 (`inKeys`)・押したキーの引き (`inputAction`)・表示に使う実際に効くキー (5 章)・注意 (`InputKeyNotes(l, bindings) []string`)。`dash_peek.go` のこのリポジトリの写し (手で写す `Options`) に `InputKeys` を足す。

## 7. テスト

- `settings`: 2 章の表の誤りそれぞれ (知らない名前・制御文字の入った名前と値が termsafe を通って出る、誤りが毎回同じ順)。2.1 は `shift+a`・`ctrl+A`・`ctrl+x+y` を断り、`alt+shift+f1`・`shift+tab`・`ctrl+left`・`f2` を受ける。2.2 の各キー (`ctrl+h`・`ctrl+[` を含む)。書かない操作が返らない、重複を 1 つにする。
- `cmd/yugao`: `[keys]` の誤りで `yugao tui` が画面を開かずに止まる。`[keys]` の誤りがあっても `yugao mcp`・CLI は今のまま。
- `tui` (偽で): 設定したキーで保存・エディター・整形の確認・頼むが動き、手放した既定のキーは textarea に渡る。重なりは先の操作が効く。キーの行・見出し・頼む画面・`?` が実際に効くキーの 1 つ目で出る (日本語と英語。取られたキーを出さない場合を 1 件)。`InputKeyNotes` の 1・2 の文と順、既定だけのとき注意が無いこと。`StartNotes` が `New`・`NewCross` の下の行に出て、横断の画面から入った画面では出ないこと、Start で直接入った画面には出ること。ダッシュボードのプレビューの入力欄が設定したキーで動くこと (渡し漏れ)。
