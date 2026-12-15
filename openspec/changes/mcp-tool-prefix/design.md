# 設計: MCP の道具名の接頭辞 (`mcp-tool-prefix`)

proposal.md の「何を変えるか」の詳しい形。段と触るファイルは 7 章。

## 1. フラグと形

```
yugao mcp [--tool-prefix <文字列>]
```

- 形: 正規表現 `^[a-z0-9_]{1,16}$`。空 (`""`) は付けないのと同じ (決めること 1)。末尾の `_` は要らない (付けるかは利用者が決める。例では `yugao_`)。
- 確かめる場所: `internal/mcpserver/prefix.go` (新) の `ParseToolPrefix(s string) (string, error)`。`cmd/yugao/mcp.go` の `mcpCommand` の `RunE` で、リポジトリや store を開く前 (`openMCP` の前) に呼ぶ。形が違えば、何も開かずに終わる (終了コード 1)。
- 断るときの文 (i18n の組 `tBadToolPrefix`、値は `termsafe` を通して `%q`。asagao#258 とそろえる):

```
$ yugao mcp --tool-prefix 'Yugao '
Error: --tool-prefix は a-z・0-9・_ だけの 16 文字までにしてください (渡した値: "Yugao ")
$ YUGAO_LANG=en yugao mcp --tool-prefix toolongprefix_abcd
Error: --tool-prefix must be up to 16 characters of a-z, 0-9 and _ (got "toolongprefix_abcd")
```

- 道具名の長さ: いちばん長い `open_approval_page` (18) + 16 = 34 文字。MCP の名前の決まり (1〜128 文字、`[A-Za-z0-9_.-]`) と、Claude Code の `mcp__<サーバー>__<道具>` の 64 文字の中に収まる (サーバー名が 24 文字までなら)。docs/mcp.md に書く。

## 2. 名前の置き換え

名前の表は 1 つ: `mcpserver.ToolNamesFor(true)` (19 の道具) と `mcpserver.PromptNames` (新、`[]string{"ask_review"}`)。`mcpserver.Names()` がこれをつないだものを返す (検査とテストが使う)。

### 2.1 経路 A: mcpserver が持つ日本語だけの固定の文

対象 (どれも日本語だけで、外から来た値を含まない):

| 文 | 置き換える場所 |
|---|---|
| 道具の `Description` | `addTool` (`server.go`) で `mcp.AddTool` に渡す前 |
| 入力の schema の各欄の `description` (jsonschema のタグ。`RepoArg` の「list_repos で見る」など) | `addTool` で `t.InputSchema` を作ったあと、`Properties` を下までたどって |
| `instructions` の const (`server.go`) | `Server.instructions()` |
| prompt の `Description` と引数の `Description`、本文の固定の部分 `askPromptHow` | `addPrompts`・`askPromptTextIn` (`prompt.go`) |

置き換えは `prefix.go` の `rewriteNames(s, prefix string) string`: 文を「`[A-Za-z0-9_]` の続き」(語) に分け、語が名前の表にちょうど一致するときだけ `prefix+語` にする。`yugao_start_review` は `start_review` と別の語なので二重に付かない。`reply_draft`・`needs_agent` は表に無いので変わらない。

- 日本語だけの文なので、ASCII の語は識別子か値に限られ、`reply` が英語の単語として混ざらない。値として道具と同じ語を書く文 (例: `"kind": "reply"`) は経路 A の文に書かない (4.2 の検査で見つかる)。
- **エージェントや GitHub から来た値には当てない**: prompt の本文では、`question`・`repo`・`path` を差し込む前の固定の部分 (`askPromptHow` と見出しの行) だけを置き換える。結果の JSON (`readmodel` の型) には当てない。
- 接頭辞が空なら何もしない (付けないときの出力は今とちょうど同じ)。

### 2.2 経路 B: i18n の組の中の道具名

`next_action`・エラー・`instructions` に足す `tReposNote` のように、組 (`i18n.New`) の文は英語にもなり、英語の文には単語の `reply` (「draft reply」「Do not push or reply on GitHub」) が混ざる。語の置き換えでは区別できないので、組の中の道具名は引数で書く。

- `internal/i18n/tool.go` (新):
  - `type Tool string` — 文が名指しする MCP の道具か prompt の名前。`String()` は `ToolPrefix() + string(t)`。
  - `SetToolPrefix(p string)` — プロセスで 1 度。呼んでよいのは `cmd/yugao/mcp.go` の `mcpCommand` だけ (`SetDefault` と同じく archtest が呼び出し元を固定する)。`ToolPrefix() string`、テスト用の `SetToolPrefixForTests(tb, p)` (`serialTests` に入れる)。
  - 形は確かめない (確かめるのは `ParseToolPrefix`。i18n は標準ライブラリだけのまま)。
- 組の書き方: 道具名を `%s` にし、使う所で `i18n.Tool("wait_for_review")` を渡す。

```go
// readmodel/text.go
tNextUser = i18n.New("ユーザーがレビューしています。%s で待ってください。…", "The user is reviewing. Wait with %s. …")
// readmodel/readmodel.go の NextAction
return tNextUser.F(l, i18n.Tool("wait_for_review"))
```

- 引数の数と種類は、日本語と英語で同じでなければならない (今の `i18n.Problems` が見る)。名前をいくつも持つ文は `%[1]s` の番号つきで書いてよい。
- CLI と TUI のプロセスでは `ToolPrefix()` が空なので、出る文は今と同じ (`tLinkPRChanged` の「start_review をやり直して」は TUI にも出る。素の名前のまま)。
- プロセスで 1 つにする理由: `next_action` は `app` の中 (`wait.go`・`query.go`) でも作られ、言語も `i18n.Default()` で決めている。呼び出しの道筋に名前の表を通すと、層をまたいで多くの関数の形が変わる。`yugao mcp` のプロセスは MCP だけを出すので、プロセスで 1 つで足りる。

移す組 (段 a。4.1 の検査が残りを見つける):

| ファイル | 組・文 |
|---|---|
| `internal/readmodel/text.go` | `tNextPublishedUser`・`tNextPublishedAgent`・`tNextAgent`・`tNextUser`・`tSendNote`・`tProposeNote`・`tNextTheirsUser`・`tNextTheirsAgent`・`tFFDiverged` (CLI の `…CLI` の組は CLI のコマンドなので移さない) |
| `internal/domain/review/text.go` | `tUserReply`・`tEditNotRead`・`tLinkPRChanged` |
| `internal/wire/text.go` | `tRepoNotAllowed`・`tRepoNoData` |
| `internal/mcpserver/text.go` | `tRepoRequired`・`tReposNote` |
| `internal/mcpserver` の `errors.New` (日本語だけ) | `errTooManyWaits`・`errTooManyDiffs` (`server.go`)・`errNotWaiting` (`openpage.go`)・`tooLargeText` の 3 つ (`server.go`)・`fitWait` の前置き (`tools.go`) を組にする (`text.go` に置く) |

### 2.3 置き換えないもの

- 中の名前: `ToolNames`・`busy.enter` の種類・`outputLimit`・`tooLargeText` の引数・`homeOnly` の `t.Name != "list_repos"`。`addTool` は中の名前の `t` を最後まで使い、SDK に渡すときだけ写しの名前を変える (3 章)。
- 書き手 (`agent:mcp:<クライアントの名前>`)・store・監査・承認の記録。道具名は書かない (今も書いていない)。
- 結果の JSON のキーと値、引数名 (`repo`・`change` など)。
- SDK が自分で書くエラー (知らない道具の `unknown tool "start_review"`) は、エージェントの入力を引くだけなので、そのまま。

## 3. 登録

- `Server` に `ToolPrefix string` を足す。`New()` は始めに `s.ToolPrefix == i18n.ToolPrefix()` を確かめ、違えば panic (経路 A と経路 B がずれたサーバーを作らない)。
- `addTool`: 中の名前 `t.Name` で schema・`homeOnly`・`outputLimit` を決めたあと、`reg := *t; reg.Name = s.ToolPrefix + t.Name; reg.Description = rewriteNames(...)`、schema の説明も置き換えて `mcp.AddTool(srv, &reg, …)`。ハンドラーの中で使う名前は中の名前のまま。
- `addPrompts`: `Name: s.ToolPrefix + askPromptName`。
- `cmd/yugao/mcp.go`: フラグ `--tool-prefix` (`cmd.Flags().String`)。`ParseToolPrefix` → `i18n.SetToolPrefix(p)` → `srv.ToolPrefix = p`。この順は `openMCP` より前 (`wire` のエラーの文 (`tRepoNotAllowed`) も接頭辞つきになるように)。

`tools/list` の例 (`--tool-prefix yugao_`、抜粋):

```json
{"name":"yugao_start_review","description":"… 返った change.id を以降の呼び出しに渡す。… 案がある間は change.link_proposal が出て、yugao_sync_reviews と PR を出す画面は使えません。", …}
{"name":"yugao_list_approvals","description":"… 中身を確かめるときは yugao_get_approval に change_id を渡す。…", …}
```

`prompts/list`: `{"name":"yugao_ask_review","description":"… 道具 (yugao_get_review・yugao_list_threads・yugao_get_diff) で読ませる。…"}`。

## 4. 漏れの確かめ

道具を足す人は `ToolNames` に名前を足す (今の `server_test.go` が `tools/list` と `ToolNames` の一致を確かめている)。下の検査はどれも `mcpserver.Names()` から名前を取るので、足した道具は自動で検査に入る。

### 4.1 静的な検査 (`internal/archtest/toolnames_test.go`、新。段 a)

1. **組の日本語の側**: `i18n` に `Each(func(ja, en string))` (新。登録した組を順に渡す) を足し、すべての組の日本語の文を語に分けて、`Names()` の名前がちょうど現れたら失敗。日本語の文には英単語の `reply` が無いので、`reply` を含めてすべての名前を見られる。英語の側は、`_` を含む名前だけを見る (`reply` は単語と区別できないが、日本語の側と引数の数が同じことを `i18n.Problems` が見るので、日本語の側で `%s` にした所は英語の側も `%s` になる)。
   - CLI のコマンドの中の語 (`yugao thread reply`) は除く: 直前が `yugao <語> ` の語は数えない。
2. **組でない文字列**: `internal/` と `cmd/` の本番の `.go` の文字列リテラル (AST の `BasicLit`) のうち、日本語を含むものに名前の語が現れたら失敗。ただし経路 A の場所 (`internal/mcpserver` の `Description:` の値・`instructions`・`trustNote`・`askPromptHow`・`addPrompts` の引数の説明) は除く (表で持つ)。日本語を含まない文字列は、文字列の全体が名前にちょうど一致するもの (`busy.enter("get_diff")` などの中の名前) を除き、`_` を含む名前の語が現れたら失敗。
3. **`i18n.Tool("…")` の値**: AST で `i18n.Tool(` の引数の文字列を集め、どれも `Names()` にあること (名前の書き間違い・道具の名前の変更で古い名前が残るのを見つける)。
4. **`SetToolPrefix` を呼ぶ所**: `cmd/yugao/mcp.go` だけ (今の `SetDefault` の検査と同じ形)。

### 4.2 動かす検査 (`internal/mcpserver/prefix_test.go`、新。段 b)

接頭辞 `zz_` のサーバーを、`[mcp] repos` ありとなし、日本語と英語で作り、次の文をすべて集めて語に分け、`Names()` の素の名前が 1 つも無いこと、そして名指しされた `zz_` の名前がどれも `tools/list`・`prompts/list` にあることを確かめる。

- `initialize` の `instructions`、`tools/list` の全部 (名前・説明・入力と出力の schema の説明を下までたどる)、`prompts/list`、`prompts/get` の本文 (質問には名前を入れない)。
- `next_action` のすべての場合: `readmodel.NextAction` の状態 × 番の表と、ほかの人の PR・取り込みの案・`fitWait` の前置きを、表で回す。
- 名前を含む組のエラー: 4.1 の 1 で `i18n.Tool` を持つ組を、`i18n.Each` から引数つきで作って `toolError` を通す (組を足すと自動で入る)。

あわせて:

- 素の名前で `tools/call`・`prompts/get` を呼ぶと断られ、何も書かない。`zz_` の名前では動く (全部の道具を 1 回ずつ、今の `server_test.go` の呼び方で)。
- 書き込みの回数・同時の数は、名前を変えても同じ種類で数える (`zz_wait_for_review` を 5 つ同時に呼ぶと 5 つ目が断られる)。

### 4.3 付けないときは今と同じ (段 a の初めのコミット)

段 a の前の `main` で、`[mcp] repos` ありとなしの `tools/list`・`prompts/list`・`instructions` (日本語と英語)・`next_action` の表を `internal/mcpserver/testdata/names_off.golden.json` に書き出しておき、段 a・b の後も一致することを確かめる (今の `repos_off.golden.json` は入力の schema だけなので、説明と文を足す)。

## 5. フックと許可の仕組みとの関係 (Issue の問い 1)

- **yugao の守りは道具名に頼っていない。** 承認・送り出しの道具を出さないこと、書き手をサーバーが決めること、承認の署名、書き込みの回数は、どれもサーバーの中で決まり、道具名を変えても同じ (中の名前で数える)。このリポジトリの `.claude/settings.json` のフックも `Edit`・`Write`・`Bash` を見るだけで、MCP の道具名を見ない。
- **Claude Code の許可とフック**: 名前で決まる所は 2 つ。
  - `permissions` の `mcp__<サーバー>` (サーバーの道具すべて) は、接頭辞で変わらない。docs/agents.md が勧めているのはこの形なので、勧めどおりの人は守りを失わない。
  - 道具ごとの `mcp__<サーバー>__<道具>` (`allow`・`ask`・`deny`) と、フックの `matcher` は、接頭辞を付けると当たらなくなる。`allow` が外れると確認が増えるだけ (安全な側) だが、`deny`・`ask`・`PreToolUse` のフックが外れると黙って効かなくなる。
- **黙って失わないための手当て**:
  1. 起動のときの 1 行 (標準エラー。MCP のクライアントのログに出る。sbx では `sbx mcp logs` などで見える):

     ```
     yugao mcp: 道具名に接頭辞 "yugao_" を付けています (例: yugao_start_review)。許可 (permissions) やフックで道具名を書いているなら、付けた名前に合わせてください
     ```

  2. docs/agents.md の「許可の設定」に、道具ごとに書いた `deny`・`ask`・フックの `matcher` は付けた名前に直すこと、`mcp__<サーバー>` の形を勧めることを書く。sbx の節に、gateway を通すとサーバー名も gateway のものになりうるので、許可は sandbox の中の Claude Code の名前で確かめることを書く。
  3. 両方の名前で呼べるようにはしない (Issue の決め。ぶつかりを避けるためのフラグなので)。
- yugao からはクライアントの設定を読めないので、合わせ忘れを検出はしない (決めること 2)。

## 6. 周りへの影響 (Issue の問い 3)

| 所 | 影響 |
|---|---|
| `yugao mcp` のほかのフラグ | 無い (`--lang` などの全体のフラグは、経路 B の文の言語を決めるだけで、接頭辞と独立)。`--help` の `Long` に `--tool-prefix` と sbx の例を足す |
| `[mcp] repos` | `list_repos` も接頭辞つき。`repo` の引数名は変えない。`tReposNote`・`tRepoRequired`・`wire` の 2 つの文は経路 B で付けた名前になる |
| doctor | yugao には `doctor` が無い。足さない (asagao#258 の `doctor` に当たるものは、yugao では起動のときの 1 行だけ) |
| CLI・TUI・`yugao web` | 変わらない (別のプロセスで `ToolPrefix()` は空)。TUI に出る `tLinkPRChanged` などは素の名前 |
| `yugao web` の `open_approval_page` のソケット | 道具名を運ばないので変わらない |
| エージェント向けの文書 | `docs/agents.md` の「CLAUDE.md に貼るブロック」は素の名前で書いてある。接頭辞を付けたときは、エージェントには付けた名前が見えること、ブロックの名前を読み替えるか書き換えることを注記する。`docs/mcp.md` に「道具名の接頭辞」の節 (形・例・中の名前は変わらない・許可) を足す。英語版も |
| `CLAUDE.md` | `internal/mcpserver` の行に `--tool-prefix` (`ToolPrefix`・経路 A と B)、`internal/i18n` の行に `Tool`・`SetToolPrefix` |
| 監査・store | 変わらない (道具名を書かない) |

## 7. 段 (触るファイルと関数)

ブランチは段ごとに `fix-189-a`・`fix-189-b`・`fix-189-c`。3 つで 1 つの PR。

### 段 a: 文の道具名を引数にする (出力は変わらない)

1. `internal/mcpserver/testdata/names_off.golden.json` と、それを作り・比べるテスト `internal/mcpserver/names_golden_test.go` (4.3)。最初のコミットで、今の出力のまま作る。
2. `internal/i18n/tool.go` (新): `Tool`・`SetToolPrefix`・`ToolPrefix`・`SetToolPrefixForTests`。`internal/i18n/i18n.go`: `Each`。
3. 2.2 の表の組を `%s` と `i18n.Tool` にする: `internal/readmodel/text.go`・`readmodel.go` (`NextAction`・`NextActionOf`)・`fastforward.go` (`tFFDiverged`)、`internal/domain/review/text.go` と使う所、`internal/wire/text.go` と使う所、`internal/mcpserver/text.go`・`server.go` (`errTooManyWaits`・`errTooManyDiffs`・`tooLargeText`)・`openpage.go` (`errNotWaiting`)・`tools.go` (`fitWait`)。
4. `internal/mcpserver/prefix.go` (新): `PromptNames`・`Names()` (`askPromptName` は `prompt.go` から使う)。
5. `internal/archtest/toolnames_test.go` (新): 4.1 の 1〜4。`internal/archtest` の `serialTests` に `SetToolPrefixForTests` を使うテスト。
6. 確かめ: `names_off.golden.json` が一致する。`go test -race ./internal/i18n/... ./internal/readmodel/... ./internal/domain/review/... ./internal/wire/... ./internal/mcpserver/... ./internal/archtest/...`。

### 段 b: フラグと登録

1. `internal/mcpserver/prefix.go`: `ParseToolPrefix`・`rewriteNames`・schema の説明をたどる `rewriteSchema`。組 `tBadToolPrefix` は `text.go`。
2. `internal/mcpserver/server.go`: `Server.ToolPrefix`、`New` の確かめ、`addTool` の写しの名前と説明、`instructions()`。`prompt.go`: `addPrompts`・`askPromptTextIn` の固定の部分。`openpage.go` の `addOpenPage` (説明は `addTool` を通るので変えない予定。通らなければ合わせる)。
3. `cmd/yugao/mcp.go`: `mcpCommand` のフラグ、`ParseToolPrefix`・`i18n.SetToolPrefix`・`srv.ToolPrefix`、起動のときの 1 行 (組は `cmd/yugao` の文の置き場所に)、`Long`。
4. テスト: 4.2 の全部 (`internal/mcpserver/prefix_test.go`、`prefix_attack_test.go`)、`cmd/yugao/mcp_test.go` に形の違う値 (空白・大文字・17 文字・`-`・`.`・全角・制御文字・空) で何も開かずに終わること、`names_off.golden.json` がまだ一致すること。

### 段 c: 文書

`docs/mcp.md`・`docs/agents.md`・`docs/en/mcp.md`・`docs/en/agents.md` (6 章)、`CLAUDE.md` の 2 行。

## 8. 決めること

1. **`--tool-prefix ""` (空を渡す)**: A) 付けないのと同じ (おすすめ。sbx の登録の引数を消さずに切り替えられる)。B) 形の違うものとして断る。
2. **許可・フックの合わせ忘れ**: A) 起動のときの 1 行と文書だけ (おすすめ。yugao はクライアントの設定を読めない・読むべきでない)。B) 加えて、`yugao mcp` に `--tool-prefix` を付けたときは `initialize` の `instructions` の先頭にも同じ注意を書く (エージェントが利用者に伝えられるが、毎回の文が長くなる)。
3. **asagao とそろえる点** (リーダーへ): 形 (`[a-z0-9_]{1,16}`、空は付けないのと同じ)、エラーの文 (1 章)、起動のときの 1 行の形。asagao#258 の設計と違えば、どちらかに寄せる。

## 9. テスト (受け入れ条件との対応)

| 受け入れ条件 | テスト |
|---|---|
| 付けないと `tools/list` と `prompts/list` が今と同じ | 4.3 の golden (段 a・b) |
| `--tool-prefix yugao_` で全部が付いて出て、その名前で呼べる。付けない名前では呼べない | 4.2 の「素の名前で断る・付けた名前で動く」 |
| 案内の文の中の道具名も付いた名前になる | 4.1 (静的) と 4.2 (動かす) |
| 形の違う接頭辞は起動のときに断る | 段 b の 4 の `cmd/yugao/mcp_test.go` と `ParseToolPrefix` の表 |
