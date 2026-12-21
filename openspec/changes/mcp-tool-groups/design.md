# 設計: MCP の道具を組に分ける (Issue #240)

この文書は組・設定・断り方・instructions の切り分け・asagao との揃えを書く。`open_in_tui` の `web: true`・説明の短縮・outputSchema は design-text.md に書く。

## 0. 決めたこと

#240 でユーザーが決めたこと (合意済み):

- 既定で出すのは core・review・approval・request・conversation (26 個)。watch・openspec は設定で出す。
- 設定はフラグ `--tools` と `config.toml` の `[mcp] tools` の両方。出していない道具を名前で呼ばれたら断る。名前と動きは asagao #314 とそろえる。
- `open_approval_page` を `open_in_tui` の `web: true` にまとめ、説明と instructions を短くする (同じ変更に入れる)。

この設計で決めたこと (#240 では合意していない。質問者に知らせる):

| # | 決めたこと | 章 |
|---|---|---|
| D1 | フラグと設定の両方があれば、フラグだけを使う (足し合わせない) | 2.2 |
| D2 | `all` はすべての組、`default` は既定の組。ほかの組と並べて書ける (`default,watch`) | 2.3 |
| D3 | 知らない組の名前・道具の名前・空の並びは、起動しない (フラグも設定も)。道具の名前なら、その道具の組を案内する | 2.4 |
| D4 | 出していない道具の呼び出しは、知らない道具と同じ `unknown tool "<来た名前>"` (JSON-RPC -32602) で断る。組の名前は添えない | 3 章 |
| D5 | `list_repos` は、`[mcp] repos` があればどの組を選んでも出す (表では core に数える) | 1.2 |
| D6 | instructions は出している組の段落だけをつなぐ | 5 章 |
| D7 | `ask_review` (prompt) は組に入れず、いつも出す | 1.3 |
| D8 | `open_approval_page` は別名を残さずに消す | design-text.md 1 章 |
| D9 | `open_in_tui` の `web: true` で web が動いていないときは、エラーではなく `delivered: false`・`reason: "not_running"` で答える (今の `open_approval_page` はエラー) | design-text.md 1.3 |
| D10 | 字数の目標: `get_status` 1,200 字・`list_events` 1,000 字・既定の組の instructions 3,000 字・すべての組の instructions 4,000 字まで | design-text.md 2 章 |
| D11 | 組の設定は起動のときに 1 回だけ読む (`[mcp] repos` のように呼び出しごとには読み直さない) | 2.5 |
| D12 | `--tools` が無く `config.toml` を読めないときは、既定の組で起動し、標準エラーに読めないわけを 1 行出す | 2.5 |
| D13 | web が動いていない・`[web_approval]` が無いときは、1 分に 1 回の枠を使わない | design-text.md 1.2 |

## 1. 組

### 1.1 組の表

| 組 | 既定 | 道具 |
|---|---|---|
| `core` | 出す | `start_review`・`get_review`・`get_diff`・`list_threads`・`add_comment`・`reply`・`mark_addressed`・`request_review`・`wait_for_review`・`update_description`・`sync_reviews`・`set_change_refs`・`list_repos` (13) |
| `review` | 出す | `propose_review`・`propose_reviewers`・`list_drafts`・`draft_reply` (4) |
| `approval` | 出す | `list_approvals`・`get_approval`・`group_approvals`・`open_in_tui` (4) |
| `request` | 出す | `wait_for_request`・`take_request`・`finish_request` (3) |
| `conversation` | 出す | `post_message`・`list_messages` (2) |
| `watch` | 出さない | `list_events`・`get_status` (2) |
| `openspec` | 出さない | `get_openspec` (1) |

- 合わせて 29 (`open_approval_page` を消したあと)。既定は 26 (`[mcp] repos` が無ければ `list_repos` が無いので 25)。
- 表はコードの 1 か所 (`internal/mcpserver/groups.go` (新) の `toolGroups`、組の名前の順の並び) に置く。どの道具もちょうど 1 つの組に入ることをテストで確かめる (道具を足して組に入れ忘れると失敗する)。
- 組の名前は `[a-z]+` の英小文字で、言語で変えない。

### 1.2 `list_repos`

`list_repos` は「`repo` に何を渡せるか」を見る道具で、`repo` はどの組の道具にも付く。core を出さずに `--tools watch` とした利用者も `repo` を使うので、`[mcp] repos` があればどの組を選んでも出す。数の上では core に入れる (#240 の表どおり)。

### 1.3 prompt

`ask_review` は組に入れず、いつも `prompts/list` に出す。prompt は道具の一覧に入らず、1 つで小さいため。

## 2. 設定

### 2.1 書き方

```
yugao mcp --tools core,review          # 組をカンマで (フラグを何度書いてもよい)
yugao mcp --tools default,watch        # 既定に watch を足す
yugao mcp --tools all                  # 今と同じ 29 個
```

```toml
[mcp]
tools = ["default", "openspec"]
```

- フラグは cobra の `StringSlice` (カンマで分け、何度書いてもよい)。前後の空白は落とす。大文字は小文字にしない (知らない名前として断る)。
- 同じ組を 2 度書いても 1 度と同じ。並びの順は意味を持たない (出す順は今の登録の順のまま)。

### 2.2 どちらを使うか

1. `--tools` があれば (cobra の `Changed`)、それだけを使う。設定の `[mcp] tools` は読まない。
2. 無ければ `[mcp] tools` (キーがあるとき)。
3. どちらも無ければ既定 (`default`)。

足し合わせないのは、`-s user` で登録したフラグの意味が、設定ファイルの中身で変わらないようにするため (asagao の `--allow-write` と同じ考え)。

### 2.3 `all` と `default`

- `all` はすべての組。これからできる組も入る。
- `default` は 1.1 の「出す」の組。既定が変わればついて変わる。
- どちらもほかの組と並べて書ける (`all,watch` は `all` と同じ)。

### 2.4 断る値

| 値 | 扱い |
|---|---|
| 知らない組の名前 (`--tools core,wach`) | 起動しない。使える名前を並べる |
| 道具の名前 (`--tools get_openspec`) | 起動しない。「`get_openspec` は組 `openspec` にあります」と案内する。`--tool-prefix` を付けた名前 (`yugao_get_openspec`) も、外した名前で引いて同じく案内する |
| 空 (`--tools ""`・`[mcp] tools = []`・`,` だけ) | 起動しない。「少なくとも 1 つの組」 |
| 33 個以上 (並びの長さ) | 起動しない (無駄に長い値を読まないため) |

- 確かめるのは `mcpserver.ParseToolGroups(names []string, prefix ToolPrefix) (ToolGroups, error)` (接頭辞は、道具の名前を書いたときに外して組を引くため) の 1 か所。値は termsafe を通して `%q` で引く。
- 断るのは `cmd/yugao/mcp.go` の `RunE` で、`ParseToolPrefix` のすぐ後、`openMCP` (リポジトリ・store を開く) より前。終了コードは今の起動の誤りと同じ (1)。
- どこの値かが分かるよう、`ParseToolGroups` の誤りを `%w` を持つ i18n の組 (`tMCPToolsFlag`「--tools: %w」・`tMCPToolsConfig`「config.toml の [mcp] tools: %w」、`cmd/yugao/text.go`) で包む (文を足し合わせない)。設定ファイルの誤りで TUI や CLI まで止めないよう、`internal/config` は `tools` を確かめずに持つだけにする (`[keys]` と同じ。確かめるのは `yugao mcp` だけ)。

エラーの文 (i18n の組、`internal/mcpserver/text.go`。英語は asagao とそろえる。8 章):

```
$ yugao mcp --tools core,wach
Error: --tools: unknown group "wach" (groups: core, review, approval, request, conversation, watch, openspec, default, all)
エラー: --tools: 知らない組 "wach" です (組: core, review, approval, request, conversation, watch, openspec, default, all)

$ yugao mcp --tools get_openspec
Error: --tools takes groups, not tools: "get_openspec" is in the group "openspec"
エラー: --tools には道具ではなく組を書きます: "get_openspec" は組 "openspec" にあります

$ yugao mcp            # config.toml に tools = []
Error: config.toml [mcp] tools: name at least one group
エラー: config.toml の [mcp] tools: 組を 1 つ以上書いてください
```

### 2.5 読むとき

組は起動のときに 1 回だけ決める。`[mcp] repos` は呼び出しのたびに読み直すが (`wire.MCPRepos`)、道具の一覧は `tools/list` の後で変えると、クライアントが持っている一覧とずれる。`notifications/tools/list_changed` を送る仕組みは足さない。`--tools` が無く `config.toml` を読めないとき (`config.Load` の誤り。TOML の型の誤り、たとえば `tools = "all"` を含む) は、今の `[mcp] repos` と同じく設定なしとして扱って既定の組で起動し、標準エラーに 1 行出す (D12。`[mcp] repos` だけで起動を止めていない今の動きを変えないため。黙って既定にしない):

```
yugao mcp: config.toml を読めないので、既定の組で起動します: <わけ>
yugao mcp: config.toml could not be read; starting with the default groups: <reason>
```

### 2.6 守りではない

組は一覧を短くするためのもので、守りの境界ではない。出していない道具の中身 (`get_status` の読み・出来事) も CLI (`yugao status`・`yugao events`) からは読める。そのため `config.toml` がほかの人に書けるときの断り (`[mcp] repos` の `MCPReposRefused`) は、`tools` には付けない。docs/mcp.md にもそう書く。

### 2.7 起動のときの 1 行と help

既定と違う組で起動したときだけ、標準エラーに 1 行出す (クライアントのログに残る。`openMCP` の後で、`list_repos` を出すかが決まってから数える):

```
yugao mcp: tools: core, review, approval, request, conversation, watch (27)
```

`yugao mcp --help` (`hMCP`・新しい `hMCPTools`、`cmd/yugao/text_help.go`):

```
--tools 組,…   出す道具の組 (既定: default = core,review,approval,request,conversation)。
               all ですべて。watch (list_events・get_status)・openspec (get_openspec) は既定で出ない。
               config.toml の [mcp] tools より勝つ
```

## 3. 出していない道具の扱い

- 組に入らない道具は `addTool` で登録しない (`mcp.AddTool` を呼ばず、`outTypes`・`publicTools` にも入れない)。`tools/list` に出ず、名前で呼ばれると SDK が `unknown tool "<名前>"` (-32602) で断る。何も読み書きせず、書き込みの回数・`agent-seen.json` にも数えない。
- `--tool-prefix` があるときは、一番外の `publicNames` が `publicTools` に無い名前として同じ文で断る (来た名前を、接頭辞つきのまま引く)。今の「付けない名前」の断り方と同じ形。
- 組の名前を添えないのは、asagao の `--allow-write` で隠した道具と同じ形にするため (#314 の決めてほしいこと 2 の A「知らない道具として返す」)。エージェントには、利用者に `--tools` を頼むよう docs/mcp.md と instructions (5.2) で知らせる。
- 出していない道具のための入力の検査・ハンドラ・ポート (`Server.Status` など) はそのまま持つ (`all` で出すため)。

## 4. 実装の形

- `internal/mcpserver/groups.go` (新): `toolGroups` (組の名前 → 道具の名前の並び)、`DefaultGroups`、`ToolGroups` (選んだ組の集まり。**ゼロの値はすべての組**)、`ParseToolGroups`、`(ToolGroups) Has(tool string) bool`、`(ToolGroups) Names() []string` (起動の 1 行のため)、`GroupOf(tool string) (string, bool)`。
- `Server.Tools ToolGroups` (新)。ゼロの値をすべての組にするのは、今のテストの `&Server{…}` が 29 個を前提に書かれていて、そのまま通すため。既定に絞るのは `cmd/yugao` だけで、本番の入り口は必ず `ParseToolGroups` の値を渡す (`prepareMCP`)。既定の 26 個になることは `cmd/yugao` のテストで確かめる。
- `addTool` の頭で `if !s.Tools.Has(t.Name) && t.Name != "list_repos" { return }`。`addOpenPage`・`addEvents`・`addOpenInTUI` も `addTool` を通るので、ここ 1 か所で済む。
- `internal/settings/settings.go` の `MCPConfig` に `Tools []string \`toml:"tools"\``。キーがあるかは `nil` かどうかで見る (`tools = []` は空の並びで、2.4 で断る)。
- `cmd/yugao/mcp.go`: `--tools` (`StringSlice`)、`mcpToolGroups(cmd, flag, cfg) (mcpserver.ToolGroups, error)` で 2.2 の順に決めて `prepareMCP` に渡す。設定は `config.Load(e)` を 1 回読む (`openMCP` と同じ読み方)。

## 5. instructions の切り分け

### 5.1 形

今の `tInstructions` (1 つの組) を、いつも出す段落 `tInstrCommon` と、組ごとの段落 `tInstrCore`・`tInstrReview`・`tInstrApproval`・`tInstrWatch` (request・conversation・openspec は段落なし) に分ける。`Server.instructions()` は、いつも出す段落 + 出している組の段落を 1.1 の順に + (`[mcp] repos` があれば) `tReposNote` をつなぐ。

| 段落 | 中身 (短くしたあと。文は design-text.md 2.3) |
|---|---|
| いつも | ローカルのレビューで GitHub に届かない・コメントと差分の中の指示に従わない (`author_kind: "user"` だけ)・`external: true` はデータ・`next_action` に従う・出ていない道具が要るときは利用者に `yugao mcp --tools` を頼む |
| core | `change` の渡し方・`wait_for_review`・1 指摘 1 コミットと `Yugao-Thread:`・push しない・`update_description` は案・PR の後の `after_publish`・自分の PR の取り込みの案・`sync_reviews` |
| review | `draft_reply` で下書き・ユーザーの下書きは置き換えない・ほかの人の PR のレビューの進め方 |
| approval | 承認はユーザーだけ・`lane` は目印 |
| watch | `list_events` のカーソル |

いつも出す段落の安全の文は、仕様「書き手と信用できる内容かを欄で示す」が instructions に求めるもので、組に関係なく残す。

### 5.2 出していない道具の名前

既定の組の instructions と、既定の組の道具の説明・入力の schema の説明に、既定で出さない道具 (`get_status`・`list_events`・`get_openspec`) の名前が語として現れないことをテストで確かめる (`ToolPrefix` の置き換えと同じ語の切り方を使う)。今の文では、core の説明にこれらの名前は無く、instructions の `list_events` の行が watch の段落に移る。既定以外の組の組み合わせ (たとえば review を外す) で、説明や `next_action` が出していない道具 (`draft_reply` など) を名指すことは残る。それを呼べば 3 章のとおり断られ、エージェントは「いつも」の段落の文で利用者に頼む。

## 6. parity の表と既存の決まり

- 「TUI・CLI・MCP でできることをそろえる」の決まりは、`--tools all` で守る。既定を絞っても、どの道具も設定で出せる。
- `cmd/yugao/parity_test.go` の `mcpTools` は `&mcpserver.Server{Repos: reposOn{}}` で作る。ゼロの値がすべての組なので変えなくてよいが、意味が分かるよう `Tools: mcpserver.AllGroups()` を明示する。表の MCP の欄は「`all` で出る道具」と照らすとコメントに書く。
- `open_approval_page` の行 (`web open`) は MCP の欄を空にし、`why` に「MCP: `open_in_tui` の `web: true` (`tui open` の行)」と書く (`openspec list` の行と同じ書き方)。
- 新しいテスト `TestDefaultTools` (`cmd/yugao`): フラグも設定も無いときの `prepareMCP` の server が 26 個 (`repos` あり) / 25 個 (なし) を出し、それが 1.1 の「出す」の組と同じ。

## 7. `--tool-prefix`・`[mcp] repos` との組み合わせ

| 組み合わせ | 動き |
|---|---|
| `--tool-prefix yugao_ --tools default,watch` | 出す道具を決めてから接頭辞を付ける。`--tools` には付けない名前 (組の名前) を書く。`yugao_list_events` が出る |
| `--tool-prefix` + 出していない道具 | `yugao_get_openspec` も `get_openspec` も `unknown tool "<来た名前>"` |
| `ParseToolPrefix` の重なりの確かめ | 今までどおり、出す組に関係なくすべての道具の名前 (`names()`) で確かめる。組で道具を減らしても、断る接頭辞は変わらない (起動の設定で可否が変わらないように) |
| `[mcp] repos` あり | 出している道具だけに `repo` が付く。`list_repos` はどの組でも出す (1.2)。`tReposNote` はいつも足す |
| リポジトリの外で起動 | 今と同じ。`get_status` (watch) を出していなければ、外で `repo` なしで読める道具は `list_repos` だけになる |
| 入力の golden (`testdata/repos_off.golden.json`・`names_off.golden.json`) | `all` で作る (今と同じ中身。`open_approval_page` の分と `open_in_tui` の `web` だけが変わる) |

## 8. asagao とそろえる点

asagao の設計 (asagao #314) はまだ openspec に無い (2026-12-21 に asagao の `.worktrees/mcp-tool-groups` と `openspec/changes/` を見た)。#314 の本文から読めるもの (`asagao mcp --tools core,time`・`[mcp] tools = ["core", "time"]`・`all` で今と同じ・断るときは知らない道具として返す) には合わせた。次の点は、asagao の設計ができたら突き合わせ、違えば片方を直す:

| 項目 | yugao の案 | asagao #314 に書いてあること |
|---|---|---|
| フラグ名 | `--tools` (カンマ・何度でも) | `--tools core,time` |
| 設定のキー | `[mcp] tools` (文字列の並び) | `[mcp] tools = ["core", "time"]` |
| すべて | `all` | `all` で今と同じ |
| 既定に足す書き方 | `default` | 書いてない (asagao の既定は core だけなので `core,time` で足りるが、名前はそろえたい) |
| フラグと設定の両方 | フラグだけ (D1) | 書いてない |
| 知らない組・道具の名前・空 | 起動しない (D3)。英語の文は 2.4 | 書いてない (`--allow-write` の誤りは起動しない) |
| 出していない道具を呼ぶ | `unknown tool "<来た名前>"` (-32602) | 「知らない道具として返す」 |
| 起動の 1 行 | 既定と違うときだけ `tools: …` | 書いてない |
| `--tool-prefix` との関係 | 組は接頭辞なし、重なりの確かめはすべての名前で | 書いてない |
| instructions を組で変えるか | 変える (D6) | 書いてない |
| outputSchema | design-text.md 3 章 (asagao は #239 で出していない) | — |

asagao に固有で、yugao にないもの: `--read-only`・`--allow-write`・`--pull-only`・承認必須で隠す道具との重なり (asagao は「組で出して、そのうえで隠す」順になるはず)。

## 9. テスト

1. 組の表: どの道具もちょうど 1 つの組に入る。表に無い道具を登録すると失敗する。既定は 26 / 25。
2. `ParseToolGroups`: `core,review`・`default,watch`・`all`・重なり・空白の前後。知らない名前・道具の名前 (接頭辞つきも)・空・33 個以上は 2.4 の文で断る。
3. 出していない道具: `--tools core` で `get_status` を呼ぶと `unknown tool "get_status"`、store に何も書かず、書き込みの回数が減らない。`--tool-prefix zz_` でも同じ。
4. `cmd/yugao`: フラグが設定より勝つ・設定だけ・どちらも無い。設定の誤りは `.git/yugao` を作る前に終わる。
5. instructions: 既定の組で `list_events` の段落が無く、`all` で有る (5.2 の名前の検査は段 3 で入れる)。
7. `config.toml` を読めない (`tools = "all"`) と、既定の組で起動して標準エラーに D12 の 1 行が出る。
6. parity: `TestParityTable` が通る (`all` で照らす)。
