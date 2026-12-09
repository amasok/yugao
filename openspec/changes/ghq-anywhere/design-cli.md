# 設計 (CLI と MCP): 全体の登録をそろえて読む・書く (design.md 9 章の 14)

design.md の 4 章の中身。

## 1. そろえ方

| 機能 | TUI | CLI | MCP |
|---|---|---|---|
| 全体の登録を読む | 横断の画面 | `yugao status` (リポジトリの外)・`yugao repos list [--json]` | なし (`get_status` はサーバーのリポジトリだけ。ADR 0111) |
| owner から探す | `a` の GitHub のタブ | `yugao repos search <owner> [--json]` | なし (同上) |
| 登録・外す・場所 | `a`・`x`・`p`・`P` | `yugao repos add <owner/name>… [--path <dir>]`・`remove`・`set-worktrees` (端末で確かめる) | なし |
| 取ってくる | 確かめて `ghq get` | `yugao repos get <owner/name>` (端末で確かめる) | なし |
| bare の worktree で使う | 画面 | すべてのコマンド | すべての道具 |

### 1.1 なぜ MCP だけ絞り、CLI は端末で確かめるのか

- 境界は ADR 0100 の前提のまま: sbx の sandbox の中のエージェントは、ホストの `$XDG_CONFIG_HOME` を書けず、利用者のトークンも持たない。sandbox の中で `yugao repos add` を動かしても `repos.toml` は書けず、`search` は GitHub を読めない。sandbox の外で動くプロセスは、もともと `repos.toml` を直接書けるので境界ではない。
- MCP の道具は、sandbox の外のホストで動く MCP サーバーから sandbox の中のエージェントに出ることがある (サーバーはホストの設定とトークンを持つ)。そこから登録を増やす・探す・取ってくると、境界を越えて利用者のトークンで読む先を広げられる。このため MCP にはこれらを出さず、`get_status` は今までどおりサーバーのリポジトリだけを読む (ADR 0111 の 8)。
- CLI の書く操作の端末の確かめは、境界でなく、**誤って動かさないため** (エージェントのシェルが打ち間違えて登録を変える・大きなものを取ってくる)。擬似端末で抜けられることは承知のうえ。`list`・`search` は読むだけなので端末でなくても動く。`search` は利用者のトークンで GitHub を読むので、`status --reviews` と同じくエージェントの GitHub の読みの回数 (1 時間 30 回、問い合わせ 1 回を 1) に数え、`repos-read.json` で同じ owner は 60 秒あける。

### 1.2 決まり

- `yugao status` (リポジトリの外): `repos.toml` (無ければ design.md 1.3 で移したもの) のすべてを読む。`mode` は `folder` のまま (読む側を壊さないため)。`folder` のキーは「起動したフォルダ」で、中身は全体の登録 (docs に書く)。手元にない登録は、今の `readmodel.CrossMissing` (`status` の値 `missing`) を使い、bare のリポジトリには `repos[].bare: true` を足す。`schema_version` は 1 のまま。`--reviews`・`--planned`・`--repo`・`--author` は cross-organize のまま、`--repo` は登録の鍵 (design.md 1.1) か、ほかと重ならない名前。`--reviews` の上限は design.md 7 章。
- `get_status`・`status` (リポジトリの中) と `start_review` の「登録したリポジトリか」(ADR 0111 の 8、`wire.registeredRepo`): 今の「共通ディレクトリが `<フォルダ>/<名前>/.git`」を、「登録のどれかの `path` を design-bare.md 1 章で確かめた共通ディレクトリと `os.SameFile` で同じ」に変える。ghq と環境は読まない (design.md 1.2)。合う項目が 2 つ (同じ共通ディレクトリ) なら断る。bare の worktree の中でも、その bare が登録されていれば `owner/name` の PR を読める。
- `yugao repos add`・`remove`・`set-worktrees`・`get`: 標準入力と標準出力が端末のときだけ動き、変える中身 (と design.md 1.3 で移せないもの) を出して `y` を待つ (`--yes` は作らない)。端末でなければ「端末で動かしてください」(終了コード 2)。`add` は design.md 1.2 で ghq を引いて `path` を書く (2 か所なら `--path` で選ぶよう断る)。
- MCP の道具 (`get_status`) の説明に「登録と取ってくるのは利用者が行います」とだけ書く (CLI の名前は出さない。エージェントに試させないため)。道具は増やさない。

## 2. `yugao repos list --json` と `search --json`

```json
{"schema_version":1,"source":"repos.toml",
 "repos":[{"key":"/home/me/ghq/github.com/acme/api","github":"acme/api","name":"api",
           "path":"/home/me/ghq/github.com/acme/api","status":"ok","bare":false,"form":"normal","worktrees":".worktrees","reason":""},
          {"key":"acme/web","github":"acme/web","name":"web","path":"","status":"missing","bare":false,"form":"","reason":""}],
 "skipped":0}
```

- `status` と `bare` は `yugao status --json` の `repos[]` と同じキーと値 (`ok`・`nodata`・`older`・`newer`・`missing`・`unreadable`)。`form` は足すだけ (`normal`・`bare1`・`bare2`・`bare3`)。`source`: `repos.toml` か `folders.toml` (design.md 1.3 の移したものを読んでいる間)。`path` は実体の絶対パス (利用者の端末に出すもので、MCP には出さない)。
- `search --json`: `{"owner":"acme","total":184,"read":184,"more":0,"hidden_archived":7,"repos":[{"github":"acme/api","private":true,"visibility":"PRIVATE","archived":false,"fork":false,"disk_kib":1234,"pushed_at":"…","default_branch":"main","local":"ok","registered":true}]}`。`local` は `ok`・`bare`・`missing`・`unreadable` (`search` は手元を design.md 1.2 で引く)。`--archived` で archived も出す。
- 文字列はすべて termsafe を通す (`termsafe.Writer`)。終了コード: 読めた 0、引数の誤り・端末でない 2、GitHub の失敗 1。
- `add` は design.md 1.1 の決まりで `owner/name` を確かめ、GitHub は読まない。`--path` は design.md 1.1 の `path` の決まり。
