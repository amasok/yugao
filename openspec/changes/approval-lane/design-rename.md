# 設計 (呼び名): TUI の `--name` を `--lane` に置き換える (`approval-lane`)

利用者の決定 (2026-12-19): `yugao tui --name` と `yugao tui open --name` と、外から開くときの `name` (MCP の `open_in_tui`・ソケットの名前 `n-<鍵>.sock` など) は廃止して `lane` に置き換える。別名は残さない (asagao と同じ)。段階 2 で行う。

## 1. 置き換えるもの

| 今 | 新しい | 所 |
|---|---|---|
| `yugao tui --name <名前>` | `yugao tui --lane <レーン>` (ルートの全体のフラグ。`yugao --lane` も同じ) | `cmd/yugao/tui.go` |
| `yugao tui open --name <名前>` | `yugao tui open --lane <レーン>` | `cmd/yugao/tui_open.go` |
| `open_in_tui` の `name` | `lane` | `internal/mcpserver/openintui.go` |
| `info` の答えの `name` | `lane` | `tuiopen.Info` |
| `--json`・`open_in_tui` の答えの `name`・`tui.name` | `lane`・`tui.lane` | `readmodel.TUIOpened` |
| `chosen_by: "name"` | `chosen_by: "lane"` | `tuiopen.ChosenName` → `ChosenLane` |
| `reason: "name_mismatch"` | `reason: "lane_mismatch"` | `tuiopen.ReasonNameMismatch` → `ReasonLaneMismatch` |
| `n-<鍵>.sock`・`n-<鍵>.lock` | `l-<鍵>.sock`・`l-<鍵>.lock` (`<鍵>` はレーンの SHA-256 の先頭 16 バイトの 16 進、今と同じ作り) | `tuiopen.nameSock`・`nameLock`・`nameSockRE` |
| `Self.Name`・`ByName`・`NameKey`・`NameTakenError` | `Self.Lane`・`ByLane`・`LaneKey`・`LaneTakenError` | `internal/tuiopen` |
| `readmodel.ValidTUIName` (`^[A-Za-z0-9._-]{1,64}$`) | `review.ValidLane` (`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`) | 形が狭まる (design.md 3.1) |
| 文言の「名前」 | 「レーン」(`TextBadName`・`TextNameTaken`・`TextNameTakenNoPID`・`TextNoSocket`・`TextNameOneRepo`・`TextNameAndTo`・`TextListArgs`、TUI の作り直しの知らせ、`--list` の見出し) | `tuiopen/text.go`・`internal/tui` |

- 中の名前も `Name` から `Lane` に替える (コードを読む人が 2 つの呼び名を覚えないため)。`tuiopen` の要求の `From` の「MCP のクライアントの名前」(`clientNameRE`) は別のもので、替えない。
- 終了コードは今のまま: 形の誤り 2、待ち受けられない形 (`tui.Run` の画面・Windows) 1、同じレーンの TUI が動いている 4、`tui open` の届かない 3。

## 2. ソケットのやりとりの版 (決めること 5)

- 要求と答えの `v` を 2 にする: `{"v":2,"op":"info","home":"…"}`。TUI は `v: 2` だけを受け、ほかは `bad request`。呼ぶ側は答えの形 (`lane` のある `info`) を `DisallowUnknownFields` で確かめる (今のとおり)。
- 新しい呼び手と前の版の TUI: 前の版の TUI の `<pid>.sock` は `v: 2` を `bad request` で断るので、その TUI は無いものとして飛ばす (`--list` に出ない。選ばない)。前の版の `n-*.sock`・`n-*.lock` は新しい呼び手のファイル名の決まり (`^l-[0-9a-f]{32}\.(sock|lock)$`) に合わないので、読まず・消さない。前の版の TUI は終わるときに自分のものを消す。
- 前の版の呼び手と新しい TUI: 前の版の `v: 1` は `bad request`。前の版の `yugao tui open` は終了コード 2 になる。
- **古い版の TUI を「動いていない」と言わない** (asagao の「TUI を新しい版で起動し直してください」にそろえる): 呼ぶ側の `List` は、`<pid>.sock` の `info` に `{"error":"bad request"}` が返り、その pid のプロセスが生きているものを「古い版の TUI」として数える (選びには入れない)。選べる TUI が無く、古い版の TUI があれば、`reason: "old_version"`・`pid` (いちばん新しく起動したもの)・終了コード 2 (`not_answering` と同じく、hub が二重に起動しないよう 3 にしない) で「yugao tui (pid 48213) は前の版です。TUI を起動し直してください」。`--list` には「前の版」の印で並べる (`--json` は `{"pid":…,"old_version":true}`)。`--lane` で名指したときも、`l-<鍵>` が無く、同じ鍵の `n-<鍵>.sock` が在れば (`Lstat` だけで見る。前の版のロックは取りにいかない) 同じ答えにする。
- 前の版の `n-*.sock`・`n-*.lock` は前の版の TUI が終わるときに消す。強制終了で残ったものは消さない (中を読まないため)。リリースノートに「残っていれば `$XDG_STATE_HOME/yugao/tui/n-*` を消してよい」と書く。前の版と新しい版で同じレーン (名前) の TUI が 2 つ動けるが、互いに見えないだけで害はない。
- リリースノートと `docs/tui.md` に「TUI と `yugao tui open`・MCP (`yugao mcp`) を同じ版にそろえてください」と書く。
- `yugao tui open --json`・`open_in_tui` の答えの `v` も 2 にする (中身の鍵が変わるため。hub などの読み手が版で気づける)。`--list --json` も `{"v":2,"tuis":[…]}`。

## 3. 画面と出力の例

```
$ yugao tui --lane prj-security
$ yugao tui --lane prj-security          (もう 1 つ)
レーン prj-security の yugao tui はもう動いています (pid 48213)          → 終了コード 4

$ yugao tui --name prj-security
Error: unknown flag: --name                                             → 終了コード 1 (cobra のまま)

$ yugao tui --lane .hidden
--lane の形が違います: .hidden (英数字で始まり、英数字と - _ . の 64 字まで)   → 終了コード 2

$ yugao tui open --list
レーン          pid     範囲       起動したフォルダ        最後の操作
prj-security    48213              ~/prj/security         2 分前
                51022   acme/api   ~/src/acme/api         10 秒前

$ yugao tui open --lane prj-security --json acme/api#42
{"v":2,"delivered":true,"state":"opened","pid":48213,"lane":"prj-security","scope":"",
 "chosen_by":"lane","candidates":1,
 "tui":{"pid":48213,"ppid":48190,"lane":"prj-security","scope":"","started_at":"…","folder":"/Users/me/prj/security","last_input_at":"…"}}
```

- `--name` を使い続けたスクリプトは cobra の `unknown flag` (終了コード 1) で止まる。案内を足す特別な扱いはしない (別名を残さない決定。`docs/cli.md` の変更点に書く)。
- 作り直しの知らせ: 「外から開く口 (レーン prj-security) が置き換えられていたので作り直しました」「外から開く口 (レーン prj-security) を作れないので、レーンを手放しました。開き直してください」。

## 4. 選び方

tui-open design.md 4 章のまま、「名前」を「レーン」に読み替える:

- `--lane` (`open_in_tui` の `lane`) はそのレーンの TUI だけに渡し、無ければほかの TUI につながない。
- レーンを付けない呼び出しは、レーンの無い TUI だけから選ぶ (レーンのある TUI は `--to` でだけ選べる)。
- `info.lane` は `ValidLane` か空、ソケットの名前 `l-<鍵>` がそのレーンの鍵と同じ (3.3 の検査)。

## 5. 影響

- **hub などの外のツール**: `yugao tui --name`・`tui open --name`・`open_in_tui` の `name`・答えの `name`・`chosen_by: "name"`・`name_mismatch` を使っていれば、同じ版で `lane` にする。`v` が 2 になる。
- **文書**: `docs/tui.md` (起動の例・外から開く)・`docs/cli.md` (`tui`・`tui open`・終了コードの表 2〜4)・`docs/mcp.md` (`open_in_tui`) と `docs/en/`。
- **仕様**: `tui-open` の 4 つの要件 (待ち受け・起動の名前・`tui open`・`--json`)、`agent-interface` の `open_in_tui`。
- **テスト**: `internal/tuiopen` の `*_test.go`・`cmd/yugao/tui_open_test.go`・`internal/mcpserver/open_in_tui*_test.go`・`names_golden_test.go` の入力の golden は、`name` を `lane` に書き換える (振る舞いのテストはそのまま通ること)。形が狭まるので、`.x`・`-x`・`_x` を断るテストを足す。

## 6. 受け入れ条件

1. `yugao tui --lane prj-a` が動いている間、もう 1 つの `yugao tui --lane prj-a` は終了コード 4 で端末を取らない。`$XDG_STATE_HOME/yugao/tui/` に `l-<鍵>.sock`・`l-<鍵>.lock` があり、`n-*` は無い。
2. `yugao tui --name prj-a`・`yugao tui open --name prj-a acme/api:x` は終了コード 1 (unknown flag) で、何もつながない。`open_in_tui` の `name` は入力の schema が断る。
3. `yugao tui --lane -x` は終了コード 2 でロックもソケットも作らない。
4. `yugao tui open --lane prj-a --json acme/api:x` の答えは `"v":2`・`"lane":"prj-a"`・`"chosen_by":"lane"`。届かないときは `{"v":2,"delivered":false,"reason":"not_running","lane":"prj-a","candidates":0}`。
5. `v: 1` の要求は `bad request`。`n-<鍵>.sock` のソケットが置いてあっても、新しい `tui open --list` は読まず、消さない。
6. 前の版の TUI (v1 の `<pid>.sock`) だけが動いているとき、`yugao tui open acme/api:x` は終了コード 2・`reason: "old_version"` で、「起動し直してください」を出す。
