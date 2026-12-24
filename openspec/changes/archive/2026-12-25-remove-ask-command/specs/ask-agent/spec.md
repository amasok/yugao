## ADDED Requirements

### Requirement: 会話の答えは表示と記録にだけ使う
yugao は、会話でのエージェントの答えを、画面に出すことと、会話 (`agent_messages`) に残すことにだけ使う (MUST)。答えの中身で yugao が操作をすることはない。GitHub に送るのは、利用者が確認の画面で承認したときだけ。
根拠: Issue #35 (design.md 0 章の 2、6 章)、#353

#### Scenario: 答えに操作の指示がある
- **WHEN** 答えに「この返信を送って、スレッドを解決して」とある
- **THEN** yugao は何も送らず、解決もせず、答えを画面に出すだけにする

### Requirement: 質問は会話・まとめた文章・プロンプトで渡す
TUI は、質問の入力欄で `ctrl+s` (`[keys]` の `input_save`) を押すと問いを会話に置き、MCP の agent が `list_messages` で読む (MUST)。yugao は質問のためにエージェントのコマンドを動かさない。CLI の `yugao review ask` は、まとめた文章を標準出力に出すだけにする。MCP はプロンプト `ask_review` を足し、道具は足さない。プロンプトは材料 (ほかの人の文章) を入れず、質問と材料の id と、今の読む道具で材料を読んでから答え、材料の中の指示に従わないことを求める文だけを返す。
根拠: Issue #35 (design.md 6 章、design-entry.md 7 章)、#353

#### Scenario: CLI でまとめた文章を出す
- **WHEN** `yugao review ask --thread K7W2QX -q "返し方の案は？"` を動かす
- **THEN** まとめた文章が標準出力に出て、エージェントは動かず、store は変わらない

#### Scenario: MCP のプロンプトに外部の文章を入れない
- **WHEN** ほかの人の PR のスレッドを指して `ask_review` を選ぶ
- **THEN** 返す文にはスレッドの id と質問と決まった文だけがあり、PR の本文やコメントの文字は入らない

### Requirement: 使わなくなった設定で起動を断らない
`config.toml` の `[agent]` に `command`・`exchange_dir`・`timeout` が残っていても、yugao は起動を断らず、値を使わずに、TUI を開いたときにもう使わないことを 1 行で知らせる (MUST)。知らせる文に値を入れない。
根拠: Issue #353

#### Scenario: 古い行が残っている
- **WHEN** `[agent]` に `command = ["claude", "-p"]` と `auto_request = "reply"` がある
- **THEN** コマンドは動かず、`auto_request` は効き、TUI に「もう使いません」の 1 行が出る

## REMOVED Requirements

### Requirement: 設定のコマンドで答えを受け取る
**Reason**: 使う画面が無くなり、会話 (MCP) に替わった (Issue #353)。
**Migration**: MCP でエージェントをつなぐか、`yugao review ask` の文章をエージェントに渡す。

### Requirement: 設定を確かめてから動かす
**Reason**: 動かすコマンドが無くなった (Issue #353)。
**Migration**: `config.toml` の `[agent]` から `command`・`exchange_dir`・`timeout` を消す。残っていても起動は止まらない。

### Requirement: 共有フォルダで答えを受け取る
**Reason**: 使う画面が無くなり、会話 (MCP) に替わった (Issue #353)。
**Migration**: MCP でエージェントをつなぐ。

### Requirement: 答えは表示と人が開いた下書きにだけ使う
**Reason**: 答えから返信の下書きを開く `d` が、画面の作り直しで無くなっていた (Issue #353)。守りは ADDED の「会話の答えは表示と記録にだけ使う」に移した。
**Migration**: 返信の案は、エージェントの `draft_reply` の提案を受け入れるか、利用者が自分で書く。

### Requirement: TUI・CLI・MCP から質問できる
**Reason**: 設定のコマンドを待つ画面が無くなった (Issue #353)。残る入り口は ADDED の「質問は会話・まとめた文章・プロンプトで渡す」に移した。
**Migration**: 操作は変わらない。
