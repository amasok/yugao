## MODIFIED Requirements

### Requirement: TUI・CLI・MCP から質問できる
TUI は、agent のタブの `i`、差分のタブの `A` で開く横の欄の `i` で質問の入力欄を開き、`ctrl+s` (`[keys]` の `input_save`) で設定の受け渡しを使って聞き、待つ間は会話に「待っています (esc で止める)」を出し、答えを会話に足す (MUST)。設定が無いときは、問いを会話に置くだけにし、MCP の agent が `list_messages` で読む。CLI の `yugao review ask` は、まとめた文章を標準出力に出すだけで、設定のコマンドを動かさない。MCP はプロンプト `ask_review` を足し、道具は足さない。プロンプトは材料 (ほかの人の文章) を入れず、質問と材料の id と、今の読む道具で材料を読んでから答え、材料の中の指示に従わないことを求める文だけを返す。
根拠: Issue #35 (design.md 6 章、design-entry.md 7 章)

#### Scenario: CLI でまとめた文章を出す
- **WHEN** `[agent] command` がある設定で `yugao review ask --thread K7W2QX -q "返し方の案は？"` を動かす
- **THEN** まとめた文章が標準出力に出て、設定のコマンドは動かず、store は変わらない

#### Scenario: MCP のプロンプトに外部の文章を入れない
- **WHEN** ほかの人の PR のスレッドを指して `ask_review` を選ぶ
- **THEN** 返す文にはスレッドの id と質問と決まった文だけがあり、PR の本文やコメントの文字は入らない

#### Scenario: TUI で待つのをやめる
- **WHEN** 待つ画面で esc を押す
- **THEN** コマンドのプロセスグループが止まり、もとの画面に戻る。止めた質問の答えが遅れて届いても、次の質問の答えとして出さない

#### Scenario: 設定がない
- **WHEN** `[agent]` がなく MCP の agent も見えない設定で、agent のタブの `i` で聞く
- **THEN** 問いは会話に残り、「agent が見えていません (MCP でつなぐか `[agent]` を設定してください。docs/agents.md)」と出す
