# 設計: `yugao mcp --tool-prefix` (Issue #189)

asagao#258 の設計 (asagao の `openspec/changes/mcp-tool-prefix/design.md`) とそろえ、章の並びも同じにしてある。違うのは、yugao にフックと `--allow-write` が無いこと (4 章)、1 語の名前が `reply` であること、結果の案内の欄の名前 (3.3)。

## 0. 言葉

- **中の名前**: 今の道具・prompt の名前 (`start_review`、`ask_review`)。コードの表 (`ToolNames`)・書き込みの回数と同時の数の種類 (`busy.enter("get_diff")`)・結果の上限 (`outputLimit`)・`homeOnly`・書き手・監査・承認が使う。
- **見える名前**: クライアントに見せて呼ばせる名前。接頭辞 P があれば `P` + 中の名前、無ければ中の名前と同じ。
- **名前の一覧**: yugao が登録しうる道具・prompt の中の名前のすべて。`ToolNamesFor(true)` (`[mcp] repos` が空で出ない `list_repos` も含む 19) と `PromptNames` (新、`ask_review`)。

## 1. フラグと、断る値

```
yugao mcp --tool-prefix yugao_
```

- 型は文字列、既定は空。空 (付けない・`--tool-prefix ""`) なら今とちょうど同じ (2 章の middleware も入れない)。設定ファイル・環境変数では指定できない。
- 形: `^[a-z0-9_]{1,16}$`。最後の `_` は求めない。MCP の名前の上限 (128 文字) には、一番長い中の名前 (`open_approval_page`、18 文字) + 16 = 34 文字で収まる。Claude Code の `mcp__<サーバー>__<道具>` の 64 文字にも、サーバー名が 23 文字までなら収まる (64 − `mcp__` 5 − `__` 2 − 34。docs/mcp.md に書く)。docs では `yugao_` のように、英小文字で始まり `_` で終わる形を勧める (`__` や先頭の `_` は形としては通るが、`mcp__yugao____start_review` のように読みにくくなる。断るかは asagao とそろえて決めるので、今は勧めるだけ)。
- **別の道具になる値を断る**: P + (名前の一覧のどれか) が、名前の一覧の別の名前と同じになる P は断る。今の一覧では `draft_` が当たる (`draft_` + `reply` = `draft_reply`)。道具が足されたときのために、テストではなく起動のときに一覧から確かめる。
- 確かめるのは `internal/mcpserver/toolnames.go` (新) の `ParseToolPrefix(s string) (ToolPrefix, error)` の 1 か所。
- 断るのは `cmd/yugao/mcp.go` の `RunE` で、`openMCP` (リポジトリ・store・`[mcp] repos` を開く) より前。`.git/yugao` も作らない。終了コードは今の起動の誤りと同じ (1)。

エラーの文 (i18n の組 `tBadToolPrefix`・`tToolPrefixCollides`、`internal/mcpserver/text.go`。値は termsafe を通して `%q`。英語は asagao とちょうど同じ):

```
$ yugao mcp --tool-prefix 'Yugao-'
Error: --tool-prefix "Yugao-": use only a-z, 0-9 and _, at most 16 characters
エラー: --tool-prefix "Yugao-": 使えるのは a-z・0-9・_ だけで、16 文字までです

$ yugao mcp --tool-prefix draft_
Error: --tool-prefix "draft_": draft_reply would also be the name of draft_ + reply; choose another prefix
エラー: --tool-prefix "draft_": draft_ + reply が別の道具の名前 (draft_reply) になります。別の接頭辞にしてください
```

付けたときは、起動のときに標準エラーに 1 行だけ出す (i18n の組 `tToolPrefixNotice`。例の名前は渡された P で作る。MCP のクライアントのログに残る。sbx では `sbx mcp logs` などで見える):

```
yugao mcp: tool names are <P><tool> (e.g. <P>start_review). Rewrite the permission rules (allow, deny, ask) and the hooks' matchers for them.
yugao mcp: 道具名は <P><道具> です (例: <P>start_review)。許可 (allow・deny・ask) とフックの matcher を、この名前に書き直してください。
```

## 2. 名前の付け外し (1 か所でする)

`internal/mcpserver/toolnames.go` (新) に置く。

```go
type ToolPrefix struct{ p string }                       // 空なら何もしない
func ParseToolPrefix(s string) (ToolPrefix, error)
func (p ToolPrefix) Public(name string) string           // 中 → 見える
func (p ToolPrefix) Internal(name string) (string, bool) // 見える → 中。P で始まらなければ false
func (p ToolPrefix) Text(s string) string                // 3 章
var PromptNames = []string{askPromptName}
func names() []string                                    // ToolNamesFor(true) + PromptNames
```

`Server` に `ToolPrefix ToolPrefix` を足す。`New` は P があるときだけ、middleware `s.publicNames` を **一番外** に入れる。go-sdk v1.8.0 の `AddReceivingMiddleware` は、呼んだ後のものほど外に包む (1 回の呼び出しの中では最初のものが外) ので、今の `srv.AddReceivingMiddleware(safeErrors)` の **後に** 別に呼ぶ。

`s.publicNames` がすること:

| メソッド | 来たとき | 返すとき |
|---|---|---|
| `tools/list` | そのまま | 各 `*mcp.Tool` を、`addTool` が先に作っておいた見える形の `*mcp.Tool` に差し替える (下の「見える形は登録のときに作る」) |
| `tools/call` | `Params.Name` を `Internal` で戻す。P で始まらない・戻した名前が登録した道具に無いなら、SDK と同じ `jsonrpc.Error{Code: CodeInvalidParams, Message: "unknown tool %q"}` を **来た名前で** 返す (`Text` に通さない。`safeError` を通して制御文字を除く) | 結果が `IsError` なら `Content` の `TextContent` を `Text` に通す。JSON-RPC の誤りの `Message` も通す。成功なら 3.3 の案内の欄 |
| `prompts/list` | そのまま | 各 `*mcp.Prompt` を、`addPrompts` が先に作った見える形に差し替える |
| `prompts/get` | `tools/call` と同じ: `Internal` で戻し、P で始まらない・戻した名前が登録した prompt に無いなら、SDK と同じ `unknown prompt %q` を **来た名前で** 返す (`Text` に通さない。`safeError` を通す) | 誤りの文を `Text` に通す。`askReview` の誤りは `*jsonrpc.Error` でないので、`wrappedSafe` と同じ形の包み (`errors.Is` を保ち、`Error()` が `Text` を通した文を返す) にする。本文は 3.2 |
| ほか | そのまま | そのまま |

- **見える形は登録のときに作る**: P は `New` の前に決まっているので、`addTool` が登録する `*mcp.Tool` の浅いコピーを作り、`Name` を見える名前に、`Description` と `InputSchema`・`OutputSchema` の中の `description` を `Text` に通したものを `s.publicTools[中の名前]` に置く (schema は JSON に直し、`description` の文字列だけを置き換えた `json.RawMessage`)。prompt も `addPrompts` で同じ。SDK は登録した構造体をそのまま返すので、登録したものは書き換えない。middleware は `New` の後は読むだけなので、要求が並行しても (`wait_for_review` が待つ間のほかの呼び出し) 競合しない。
- これで `addTool` の中 (`homeOnly`・`outputLimit`・`busy.enter`・書き込みの回数)・書き手・監査・承認は、今と同じく中の名前だけを見る。`req.Params.Name` を戻すのは、ほかの middleware より前。
- 登録した道具・prompt の名前は、`addTool`・`addPrompts` で覚える (`[mcp] repos` が空なら `list_repos` は無いので、`zz_list_repos` は `unknown tool "zz_list_repos"`。`zz_foo` は `unknown prompt "zz_foo"` で、外した名前を見せない)。
- `instructions` は `New` の中で、組み上げた全文 (`instructions` と `tReposNote`) を `Text` に通してから `mcp.NewServer` に渡す。
- `tools/list` のページ分けの順は中の名前の順のまま (同じ P が付くので、見える名前の順とも同じ)。
- 道具の `title`・`serverInfo` (`yugao`) には付けない。`completion/complete` は yugao が持たないので、そのまま (SDK が断る)。

## 3. 案内の文の置き換え

### 3.1 置き換えの決まり (`ToolPrefix.Text`)

asagao と同じ決まり。

- **`_` を含む名前** (今は `reply` のほかすべて): その名前にちょうど当たる **語** を、見える名前に替える。語の前後は `[A-Za-z0-9_]` でない文字か、文字列の端。長い名前から当てる (1 回の走査。替えた後の文字列はもう見ない。`get_` のような P でも二重に付かない)。日本語の文の中 (`list_repos で選べます`) も当たる。
- **`_` を含まない名前** (今は道具の `reply`): ふつうの語 ("draft reply"・"Do not push or reply on GitHub") と区別できないので、バッククォートで囲んだ所 (`` `reply` ``) だけを替える。道具の `reply` を名指ししている今の決まった文は、段 b でバッククォートで書き直す: `instructions` の 3 か所 (`server.go` の「mark_addressed か reply をして」「reply でユーザーに知らせて」「reply でユーザーに伝えて」)、`draft_reply` の説明 (`tools.go`)、`tNextPublishedAgent`・`tNextAgent` (`readmodel/text.go`、日本語と英語)、`tUserReply` (`domain/review/text.go`、日本語と英語)。CLI 向けの組 (`…CLI`) の `yugao thread reply` は道具ではないので書き直さない。
- **替えないもの** (利用者の値と CLI の言葉):
  - 直前が `yugao ` (例: `yugao thread draft-reply`・`yugao web`)。
  - 直前が `/`・`\`・`~`・`.`・`-`・`"`・`=` のどれか、または直後が `/`・`\`・`-`・`"`・`=` のどれか (パス、`%q` で引用した値、欄の名前)。
  - 「」の中。
- 利用者の値を埋め込んだ文は、なるべく **書式の側** で通す (3.2)。上の「替えないもの」は、全文に通すしかない所 (エラーの文、案内の欄) の守り。今の決まった文で、道具名がこの位置に来る所は無い (3.4-2・3 が、除く位置を設けずに確かめる)。

### 3.2 どこで通すか

| 文 | 通す所 |
|---|---|
| 道具の説明・入力と出力の schema の説明 | 2 章の `tools/list` の返り (`RepoArg` の「list_repos で…」・`open_approval_page` の説明の `list_approvals`・`wait_for_review` も) |
| instructions | `New`。組み上げた全文 |
| prompt の説明・引数の説明 | 2 章の `prompts/list` の返り (`get_review・list_threads・get_diff` を名指しする説明) |
| prompt の本文 (`ask_review`) | `askPromptTextIn` で、固定の部分 (見出しの行と `askPromptHow`) だけを `Text` に通してから、質問・`repo`・パス・ids を差し込む。`askPromptTextIn` を `Server` のメソッドにするか P を渡す。返した全文には通さない |
| 道具のエラー | 2 章の `tools/call` の返り (`toolError` の文・`safeErrors` が通した SDK の誤り・`wire`・`domain/review` の組など、どの層の文も) |
| 案内の欄 | 2 章の `tools/call` の返り。3.3 |

これで readmodel・domain・wire の文の組は、`reply` のバッククォートのほかは書き換えない。CLI・TUI のプロセスは P を持たないので、同じ組が今のまま出る。

### 3.3 案内の欄

- **通す欄は型と欄で決める** (キーの名前だけでは決めない。`reason` には案内の文 (`approval.go` の `Reason`) も、エージェントが書いた理由 (`reviewproposal.go:23` の `ReviewProposalItem.Reason`・`reviewsend.go` の `ReviewProposalView.Reason`) も、決まった値 (`fastforward.go:50` の `FFGuide.Reason`、`outbox.FFReason`) もあるため)。`toolnames.go` に、通す欄の表 `guideFields` (例: `readmodel.ResultX.NextAction`・`FFGuide.Text`・`ApprovalView.Reason`・`…Warnings`) と、通さない欄の表 `keepFields` (エージェント・GitHub の値と決まった値。例: `ReviewProposalItem.Reason`・`ReviewProposalView.Reason`・`FFGuide.Reason`・コメントの `Text`・`Body`・コミットの `Message`) を `(型, Go の欄の名前)` で持つ。表の中身は段 b で 3.4-5 の検査を通しながら確定する。
- `addTool` は登録のときに `Out` の型を reflect で歩き、`guideFields` に当たる欄の **JSON の道筋** (`next_action`・`fast_forward.guide.text`・`items[].warnings[]` のような、キーと配列の並び) の集まりを道具ごとに作って覚える。middleware は成功の結果の JSON を歩き、その道筋の文字列 (と文字列の配列の要素) だけを `Text` に通す。
- **書き直しで termsafe の守りを外さない**: `result()` の最後の `termsafe.JSON` は、DEL・C1 制御文字・向きを変える文字を値を変えずに `\uXXXX` で書いている。`encoding/json` で読み直して書き戻すと生の文字に戻り、数 (2^53 を超える整数) や `<>&` も変わる。なので、`json.Decoder` (`UseNumber`) で歩きながら `InputOffset` で元のバイトの位置を取り、**置き換えない値は元のバイトをそのまま写し**、`Text` で変わった文字列だけを書く (`SetEscapeHTML(false)`)。最後に書き直した全体を、もう一度 `termsafe.JSON` と `json.Compact` に通す。`StructuredContent` を書き直した `json.RawMessage` にし、`Content` のうち元の JSON と同じ文の `TextContent` を同じバイトで置き換える。文字列が 1 つも変わらなければ、元のバイトをそのまま返す。
- 案内の欄の文に埋め込まれた外の文字列 (エラーに含まれたブランチ名・パスなど) は、3.1 の「替えないもの」(引用符・パス) で多くは守られる。それでも `_` を含む道具名とちょうど同じ語が裸で入れば替わる。これは spec に例外として書いて受け入れる (asagao と同じ)。エージェント・GitHub の値だけを持つ欄 (`keepFields`) は替えない。
- 結果の大きさ: P は 16 文字までで、案内の欄の道具名は数えるほどなので、`outputLimit` (512 KiB) の確かめは今のまま中で済ませる。

### 3.4 テスト (`internal/mcpserver/toolnames_test.go`・`toolnames_text_test.go`)

漏れを確かめるのは 2・4・5。3 は置き換えの決まりの確かめ。

1. **名前の一覧**: `[mcp] repos` ありとなしの Server を作り、登録された道具と prompt の名前の和が `names()` とちょうど同じこと。道具を足して一覧に足し忘れると落ちる。`ParseToolPrefix("draft_")` が断り、一覧から作った衝突の検査が `draft_` だけを見つけること。
2. **見えるすべての文**: P = `zz_` で、言語 (ja・en) × `[mcp] repos` (ありとなし) × `OpenPage` (ありとなし) の Server につなぎ、instructions・`tools/list` (説明と schema の全文)・`prompts/list`・`prompts/get` の本文 (質問に名前を入れない) を集める。テストの値には道具名を入れないので、**除く位置を設けずに** 調べる。(a) `_` を含む中の名前の語が、`zz_` の付かない形でどこにも無いこと。(b) `` `reply` `` が `zz_` 無しで無いこと。(b2) 裸の語 `reply` の出現が、道具でない用法の許可リスト ("Do not push or reply on GitHub" など、文ごとに書く) とちょうど同じこと (書き直し忘れの裸の `reply` を捕まえる)。(c) 名指しされた `zz_` の名前がどれも `tools/list`・`prompts/list` にあること。
3. **文言の組のすべて**: `i18n` に、登録した組の文を順に渡す `Each(func(ja string, en ...string))` を足す (テストからだけ使う。`NewN` の英語は 2 つの形の両方)。すべての組を `Text` に通し、2 の (a)・(b)・(b2) が除く位置なしで成り立つこと。CLI・TUI だけの組で道具名が `yugao <語>` などの位置に残るもの (`tNoSyncFromCLI` は替わるので当たらない) は、組の名前ごとの許可リストで明示する。
4. **通り道**: P = `zz_` で、(a) 引数の誤り (`safeErrors` を通る SDK の誤り)、(b) 道具が返す組の誤り (`repo` の誤り・`tUserReply`・`tEditNotRead`・同時の数の誤り)、(c) `readmodel.NextAction` の状態 × 番の表のすべての `next_action` (ほかの人の PR・取り込みの案も)、(d) `fitWait` の前置き、(e) prompt の誤り、のそれぞれで中の名前が残らないこと。
5. **案内の欄の取りこぼし**: `addTool` で登録した `Out` の型を `s.outTypes` に覚え、すべての型を reflect で歩く。JSON の名前に `note`・`warning`・`reason`・`hint`・`message`・`advice`・`error`・`next`・`guide`・`text` を含む欄は、3.3 の `guideFields` か `keepFields` のどちらかに `(型, 欄)` で入っていること。
5b. **書き直しの守り**: 3.3 の書き直しの関数に `{"note":"\u009b get_diff","text":"\u202e","n":9007199254740993,"h":"<a&b>"}` (`note` を通す欄とする) を渡し、エスケープが残ること・生の C1 と U+202E が無いこと・数と `h` のバイトが変わらないこと。
6. **利用者の値を替えない**: P = `zz_` で、`ask_review` の質問 `get_diff を読んで` と `repo`、`get_diff` を含む理由で呼んだ `propose_review` の結果の `reason`、コメントの本文に `get_diff` を書いたスレッドの `list_threads`、`get_diff` という段のあるパスの worktree の早送りの `guide`、のそれぞれで値が変わらないこと。
7. **付けないとき**: 空の P で `Text`・`Public`・`Internal` が入力をそのまま返すこと (3 の全部の文で)、`New` が middleware を入れないこと (`tools/list` の `*mcp.Tool` が登録したものと同じポインタ)、`testdata/names_off.golden.json` (段 a の初めに今の `tools/list`・`prompts/list`・instructions を ja・en × repos ありとなしで書き出したもの) と一致すること。

あわせて (受け入れ条件):

- 付けない名前 `start_review` の `tools/call` と `ask_review` の `prompts/get` は `unknown tool "start_review"`・`unknown prompt "ask_review"` で断られ、store に何も書かない。制御文字を含む名前は termsafe を通って返る。
- `zz_` の名前で全部の道具を 1 回ずつ呼べる (今の `server_test.go` の呼び方で)。書き手は `agent:mcp:<クライアントの名前>` のまま。
- 書き込みの回数・同時の数は中の名前で数える (`zz_wait_for_review` を 5 つ同時に呼ぶと 5 つ目が断られる)。
- `tools/list` を 2 回呼んでも名前が二重に付かない (登録を書き換えていない)。`tools/list`・`prompts/list` と道具の呼び出しを同時にたくさん送って `-race` で回す。
- `cmd/yugao`: 空白・大文字・17 文字・`-`・`.`・全角・制御文字・`draft_` で、何も開かずに (`.git/yugao` を作らずに) 終わる。空は付けないのと同じ。

## 4. フックと許可との関係

### 4.1 yugao のフック

- yugao には、手元への書き込みを確認なしで通すフック (asagao の `hook allow-local-only` に当たるもの) が無い。なので、フックに `--tool-prefix` を足す所は無い。足すときは asagao の 4.2 と同じ形 (`mcp__<server>__<P>` を外した残りで引き、P で始まらない名前は許さない) にする。
- yugao の守り (承認・送り出しの道具を出さないこと、書き手をサーバーが決めること、承認の署名、書き込みの回数) はサーバーの中で中の名前で決まり、P で変わらない。

### 4.2 黙って守りを失わないこと (Claude Code の許可)

| 場合 | どうなるか |
|---|---|
| `permissions` の `mcp__<サーバー>` (サーバーの道具すべて) | P で変わらない。docs/agents.md が勧めているのはこの形 |
| 道具ごとの `allow` | 当たらなくなり、聞かれるようになるだけ (安全な側) |
| 道具ごとの `deny`・`ask`、`PreToolUse` のフックの `matcher` | **黙って効かなくなる**。yugao はクライアントの設定を読まないので、docs/mcp.md の節の最初に書き、1 章の起動の 1 行でも知らせる。書き直す順は deny を先に |
| 付けない名前で書いた deny が、P を付けた別の道具に当たる | 1 章が「P + 名前 = 別の名前」になる P を断るので起きない (`deny mcp__yugao__draft_reply` が `draft_` + `reply` に当たることは無い) |

sbx では gateway を通すと Claude Code に見えるサーバー名も gateway のものになりうるので、許可は sandbox の中の Claude Code に見える名前で書くことを docs に書く。

## 5. 周りへの影響

| もの | 影響 |
|---|---|
| `[mcp] repos` | `list_repos` も P つき。引数 `repo` の名前は変えない。`tReposNote`・`tRepoRequired`・`wire` の 2 つの文は 3 章で見える名前になる |
| `yugao mcp` のほかのフラグ・全体の `--lang` | 独立。`Text` は言語に依らない |
| 書き手・store・監査・承認の記録 | 変わらない (道具名を書いていない) |
| `open_approval_page` のソケット・`yugao web` | 道具名を運ばないので変わらない |
| CLI・TUI | 変わらない (P を持たない)。TUI の概要で写す文 (`overview.go` の `` `wait_for_review` ``) と `tLinkPRChanged` は中の名前のまま。P を付けた利用者は読み替える (docs に 1 文。エージェントが中の名前で呼んでも `unknown tool` で断られ、sbx では gateway が先に断ることも書く) |
| `reply` のバッククォート | 付けないときも、`instructions`・`draft_reply` の説明・`next_action`・`tUserReply` の `reply` がバッククォートで囲まれる (決めること 1)。CLI に出る `tUserReply` も同じ |
| `yugao doctor` | yugao には無い。影響なし |
| docs/mcp.md・docs/en/mcp.md | 節「道具名に接頭辞を付ける (`--tool-prefix`)」: 使う場面 (sbx)、形と断る値、中の名前のまま のもの (書き手・回数・記録)、permissions の書き直し (deny を先に。`mcp__<サーバー>` の形を勧める)、案内の文も替わること、名前の長さ。冒頭の `claude mcp add` の例に 1 行。instructions の写しがあれば `reply` のバッククォートを合わせる |
| docs/agents.md・docs/en/agents.md | 「許可の設定」に 4.2 の表の要点、「sbx で使う」に `--tool-prefix yugao_` の例、「CLAUDE.md に貼るブロック」に「サーバーを `--tool-prefix` で起動したときは、道具と prompt の名前がその接頭辞で始まる」の 1 文 (ブロックの名前は替えない) |
| `CLAUDE.md` | `internal/mcpserver` の行に `--tool-prefix` (`ToolPrefix`・`publicNames` が一番外で付け外し、中は中の名前) |
| `yugao mcp --help` | `Long` に 1 段落と、`Example` に sbx の例 |

## 6. 段 (触るファイルと関数)

ブランチは段ごとに `fix-189-a`・`fix-189-b`・`fix-189-c`。3 つで 1 つの PR (段 a だけでは案内の文が中の名前のまま)。

- **段 a (フラグと名前の付け外し)**: `toolnames.go` の `ToolPrefix`・`ParseToolPrefix`・`Public`・`Internal`・`PromptNames`・`names()`、見える形を登録のときに作ること (`Text` は段 b で中身を入れる)、`publicNames` の名前の付け外し、`Server.ToolPrefix`・`New`・`s.registered`、`cmd/yugao/mcp.go`、エラーと起動の 1 行の組。`names_off.golden.json` は最初のコミットで今の出力のまま作る。テストは 3.4 の 1・7 と「あわせて」。
- **段 b (案内の文)**: `Text`、`reply` のバッククォート (3.1 の場所。golden はこの差だけ直す)、`publicNames` の説明・schema・誤り・案内の欄、instructions、`askPromptTextIn`、`i18n.Each`、`s.outTypes`。テストは 3.4 の 2〜6。
- **段 c (文書)**: 5 章の docs・`CLAUDE.md`・`--help`。

## 7. 決めること

1. **`reply` のバッククォート**: A) 道具の `reply` を名指しする決まった文をバッククォートで囲む。付けないときも `tools/list` の `draft_reply` の説明・instructions・`next_action` の `reply` が `` `reply` `` になる。Issue の受け入れ条件「付けないと `tools/list` と `prompts/list` が今と同じ」を、「名前と引数が今と同じ (説明の `reply` のバッククォートだけ変わる)」にゆるめることになる (おすすめ。asagao の `sync` と同じ決まりで、名指しかどうかが文の側で分かる)。B) 文は変えず、`reply` を替える所を表で持つ (付けないときの出力は今とちょうど同じだが、文を足すたびに表を直す必要があり、asagao と決まりがずれる)。
2. **`--tool-prefix ""`**: 付けないのと同じ (asagao と同じ。sbx の登録の引数を消さずに切り替えられる)。決めてある。
