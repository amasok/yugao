# 設計 (CLI と MCP): 全体の登録をそろえて読む・書く (design.md 9 章の 14)

design.md の 4 章の中身。

## 1. そろえ方

| 機能 | TUI | CLI | MCP |
|---|---|---|---|
| 全体の登録を読む | 横断の画面 | `yugao status` (リポジトリの外)・`yugao repos list [--json]` | なし (`get_status` はサーバーのリポジトリだけ。ADR 0111) |
| owner から探す | `a` の GitHub のタブ | `yugao repos search <owner> [--json]` | なし (同上) |
| 登録・外す・場所 | `a`・`x`・`p` | `yugao repos add <owner/name>… [--path <dir>]`・`remove`・`set-worktrees` (端末で `y` を打って確かめる) | なし (エージェントに読ませる先を増やさない) |
| 取ってくる | 確かめて `ghq get` | `yugao repos get <owner/name>` (端末で確かめる) | なし |
| bare の worktree で使う | 画面 | すべてのコマンド | すべての道具 |

- `yugao status` (リポジトリの外): `repos.toml` (無ければ design.md 1.3 で移したもの) のすべてを読む。`mode` は `folder` のまま (読む側を壊さないため。中身は全体)、`folder` には起動したフォルダを出す。「手元にありません」は `repos[].status` の新しい値 `missing`、bare は `repos[].bare: true` を足す。`schema_version` は 1 のまま。`--reviews`・`--planned`・`--repo`・`--author` は cross-organize のまま、`--repo` は登録の鍵か、ほかと重ならない名前。
- `get_status`・`status` (リポジトリの中) の「登録したリポジトリか」(ADR 0111 の 8、`wire.registeredRepo`): 今の「共通ディレクトリが `<フォルダ>/<名前>/.git`」を、「登録のどれかを design.md 1.2 で見つけた共通ディレクトリ (design-bare.md 1 章) と `os.SameFile` で同じ」に変える。bare の worktree の中でも、その bare が登録されていれば `owner/name` の PR を読める。
- `yugao repos add`・`remove`・`set-worktrees`・`get`: 標準入力と標準出力が端末のときだけ動き、変える中身を出して `y` を待つ (`--yes` は作らない)。端末でなければ「端末で動かしてください」(終了コード 2)。エージェントのシェルから登録を増やして、利用者のトークンで読む先を広げさせないため。`list`・`search` は読むだけで、端末でなくても動く (`search` の間隔は design-github.md 2 章)。
- MCP の道具の説明に「登録と取ってくるのは利用者が TUI か yugao repos で行います」と書く。道具は増やさない。


## 2. `yugao repos list --json` と `search --json`

```json
{"schema_version":1,"source":"repos.toml",
 "repos":[{"key":"acme/api","github":"acme/api","name":"api","path":"/home/me/ghq/github.com/acme/api",
           "form":"normal","state":"ok","worktrees":".worktrees","reason":""},
          {"key":"acme/web","github":"acme/web","name":"web","path":"","form":"","state":"missing","reason":""}],
 "skipped":0}
```

- `source`: `repos.toml` か `folders.toml` (design.md 1.3 の移したものを読んでいる間)。`form`: `normal`・`bare1`・`bare2`・`bare3`。`state`: `ok`・`missing` (手元にない)・`unreadable` (`reason` にわけ)。`path` は実体の絶対パス (利用者の端末に出すもので、MCP には出さない)。
- `search --json`: `{"owner":"acme","total":184,"read":184,"more":0,"hidden_archived":7,"repos":[{"github":"acme/api","private":true,"visibility":"PRIVATE","archived":false,"fork":false,"disk_kib":1234,"pushed_at":"…","default_branch":"main","local":"ok","registered":true}]}`。`local` は `ok`・`bare`・`missing`・`unreadable`。`--archived` で archived も出す。
- 文字列はすべて termsafe を通す (`termsafe.Writer`)。終了コード: 読めた 0、引数の誤り・端末でない 2、GitHub の失敗 1。
- `add` は design.md 1.1 の決まりで `owner/name` を確かめ、GitHub は読まない (手元にあるかの印だけ出す)。`--path` は design.md 1.1 の `path` の決まり。
