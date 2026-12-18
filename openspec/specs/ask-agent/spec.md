# ask-agent Specification

## Purpose

変更・差分の範囲・スレッドについて、設定 `[agent]` のエージェント (コマンドか共有フォルダ) に質問し、答えを画面に出すだけにする (Issue #35)。材料と答えは信用せず、TUI の `A` だけが聞き、CLI と MCP はまとめた文章とプロンプトを出すだけにする。

## Requirements

### Requirement: 質問と材料を 1 つの文章にまとめる
yugao は、質問と、選んだ材料 (変更全体・差分の範囲・スレッドのどれか) を、入り口に共通の 1 つの文章にまとめる (MUST)。材料の節は質問ごとの乱数の印で囲み、指示ではないと書き添え、ほかの人の PR の文章と GitHub のコメントには外部の印を付ける。文章は 200 KiB までとし、超えるときは差分・古いコメント・説明の順に省いてその旨を書く。質問は 1〜2,000 文字とし、改行とタブのほかの制御文字を除く。CLI から作るときは今の読み取りの見せる決まりを通る。範囲は見ているとおりの差分から取り、選んだときの head が今の head と違えば断る。
根拠: Issue #35 (design.md 3 章)

#### Scenario: スレッドについて聞く
- **WHEN** GitHub のスレッドについて「返し方の案は？」と聞く
- **THEN** 文章に、質問・変更の題・スレッドの位置のコード・コメントが入り、GitHub のコメントには `[外部: github:<login>]` が付き、材料の節が乱数の印で囲まれる

#### Scenario: エージェントに渡していないスレッド
- **WHEN** CLI の `review ask` で、一度も渡していないスレッドを指定する
- **THEN** 「見つかりません」で断る。一部だけ渡したスレッドでは、渡したコメントだけが入る

#### Scenario: 大きすぎる変更
- **WHEN** 変更全体の差分を入れると 200 KiB を超える
- **THEN** 後ろのファイルを名前と行数だけにし、省いたことを書き、質問と印は残す

### Requirement: 設定のコマンドで答えを受け取る
`[agent] command` があるとき、yugao の TUI はシェルを通さずにそのコマンドを動かし、まとめた文章を標準入力にだけ渡し、標準出力を答えにする (MUST)。子に渡す環境変数から、秘密らしい名前のものと値にパスワード付きの URL を含むものを、エージェント自身のログインを除いて外す (下のシナリオ)。作業フォルダは質問ごとの空の一時フォルダにし (リポジトリの中で動かさない)、子は新しいセッションで動かす。`timeout` (既定 5 分、10 秒〜30 分) を超えるか利用者が止めたら、プロセスグループ全体に SIGTERM、3 秒後に SIGKILL を送る。答えは 64 KiB までで切り、不正な UTF-8 を直して termsafe を通す。終わりの状態が 0 でなければ失敗とし、標準エラーの最後を termsafe を通して出す。
根拠: Issue #35 (design-command.md 4 章)、#78

#### Scenario: トークンを渡さない
- **WHEN** yugao の環境に `GH_TOKEN` と `YUGAO_X` があり、コマンドが自分の環境を出力する
- **THEN** 答えにその 2 つの名前は出ず、`PATH` と `HOME` は出る

#### Scenario: 別の名前のトークンも渡さない
- **WHEN** yugao の環境に `GITHUB_PERSONAL_ACCESS_TOKEN` と `NPM_TOKEN` と `ANTHROPIC_API_KEY` があり、コマンドが自分の環境を出力する
- **THEN** 答えに `GITHUB_PERSONAL_ACCESS_TOKEN` と `NPM_TOKEN` は出ず、`ANTHROPIC_API_KEY` は出る
- **AND** 外すのは、名前 (大文字と小文字を区別しない) が `YUGAO_`・`ASAGAO_`・`ASANA_`・`OP_` で始まるものと、`_TOKEN`・`_PAT`・`_KEY`・`_APIKEY`・`_SECRET`・`_PASSWORD`・`_PASSWD`・`_PASS`・`_CREDENTIALS`・`_AUTH` で終わるものと、`SSH_AUTH_SOCK`。`ANTHROPIC_API_KEY`・`ANTHROPIC_AUTH_TOKEN`・`CLAUDE_CODE_OAUTH_TOKEN`・`OPENAI_API_KEY`・`GEMINI_API_KEY` と `CLAUDE_CODE_SKIP_BEDROCK_AUTH`・`CLAUDE_CODE_SKIP_VERTEX_AUTH`・`CLAUDE_CODE_SKIP_FOUNDRY_AUTH` は残す

#### Scenario: 鍵と ssh-agent も渡さない
- **WHEN** yugao の環境に `GPG_KEY` と `NPM_AUTH` と `SSH_AUTH_SOCK` と `KEYBOARD` があり、コマンドが自分の環境を出力する
- **THEN** 答えに `GPG_KEY` と `NPM_AUTH` と `SSH_AUTH_SOCK` は出ず、`KEYBOARD` は出る

#### Scenario: 利用者の情報付きの URL を値に持つ変数を渡さない
- **WHEN** yugao の環境に `DATABASE_URL=postgres://app:pw@db/app` と `HTTPS_PROXY=http://u:p@proxy:8080` と `MIRRORS=https://example.com/a https://u:p@m.example.com/x` があり、コマンドが自分の環境を出力する
- **THEN** 答えにその 3 つの名前は出ない
- **AND** パスワードのない `https://user@host` や、トークンを利用者の名前に入れた `https://ghp_x@github.com/o/r` を値に持つ変数も出ない
- **AND** パスに `@` がある `https://example.com/a@b` を値に持つ変数は出る
- **AND** パスワードに `/`・`?`・`#` がそのまま入った `postgres://u:pa/ss@db/app` を値に持つ変数も出ない

#### Scenario: 時間切れで孫も止まる
- **WHEN** コマンドが裏で子を起こしたまま `timeout` を超える
- **THEN** 「答えが返りませんでした」と出し、そのプロセスグループのプロセスは残らない

#### Scenario: 答えに端末の制御文字がある
- **WHEN** コマンドの標準出力に ESC で始まる列や OSC 8 のリンクがある
- **THEN** 画面には、それらが取り除かれた文字だけが出る

### Requirement: 設定を確かめてから動かす
`[agent]` に `command` と `exchange_dir` の両方があるとき、`command` が空のとき、引数に NUL があるとき、`timeout` が範囲の外のとき、先頭が名前だけでも絶対パスでもないとき、先頭が `sbx` で `exec` と SANDBOX のあいだのフラグに `-i` がないか `-t` があるとき、設定を読む段で断る (MUST)。`command` があっても、設定ファイルの持ち主が自分でないか、ほかの人が書けるときは、そのコマンドを動かさない。yugao のどの入り口も `config.toml` を書かない。
根拠: Issue #35 (design.md 2 章、asagao と同じ)

#### Scenario: sbx に -i がない
- **WHEN** `command = ["sbx", "exec", "box", "claude", "-p"]`
- **THEN** 設定を読むときに「sbx exec には -i が要ります」で断る

#### Scenario: ほかの人が書ける設定ファイル
- **WHEN** `config.toml` が `g+w` で、`command` がある
- **THEN** 質問の操作で「設定ファイルをほかの人が書けるので `[agent] command` を使いません」と出し、コマンドを動かさない

### Requirement: 共有フォルダで答えを受け取る
`[agent] exchange_dir` があるとき、yugao はフォルダを質問のたびに確かめ (持ち主が自分でほかの人が書けない、yugao のフォルダでない、`.git` を含まない など)、`ask-<乱数>.question.md` を 0600 で付け替えで置き、`ask-<乱数>.answer.md` を待つ (MUST)。答えは、ふつうのファイルで大きさと更新時刻が 2 秒続けて変わらないときだけ、フォルダの中から 64 KiB まで読み、シンボリックリンクや FIFO は読まない。読んだら両方を消し、時間切れと止めたときは質問を消す。
根拠: Issue #35 (design-command.md 5 章、asagao と同じ)

#### Scenario: 答えがシンボリックリンク
- **WHEN** 受け手が `ask-<乱数>.answer.md` を、フォルダの外のファイルを指すシンボリックリンクにする
- **THEN** 「答えのファイルがふつうのファイルではありません」で断り、外のファイルを読まない

#### Scenario: ほかの質問の答え
- **WHEN** フォルダに、ほかの乱数の答えのファイルがある
- **THEN** それを答えとして読まない

### Requirement: 答えは表示と人が開いた下書きにだけ使う
yugao は、エージェントの答えを画面に出すことと、会話 (`agent_messages`、書き手 `agent:ask`) に残すことと、利用者が会話の答えで `d` を押して開いた返信の入力欄の初めの文字にすることにだけ使う (MUST)。答えの中身で yugao が操作をすることはない。`d` はスレッドについて聞いたときだけ出し、GitHub のスレッドでは GitHub に送る返信の下書き、ローカルのスレッドではローカルの下書きの入力欄を開く。保存するのは利用者で、GitHub に送るのは今の確認の画面で承認したときだけ。質問の材料は入力欄を開いたときに固定し、待つあいだに画面が変わっても、そのスレッドにだけ置く。
根拠: Issue #35 (design.md 0 章の 2、6 章)

#### Scenario: 返信の下書きにする
- **WHEN** GitHub のスレッドについての会話の答えで `d` を押し、入力欄で `ctrl+s` を押す
- **THEN** そのスレッドの返信の下書きが利用者の書いたものとして保存され、GitHub への送り出し (outbox) は増えない

#### Scenario: 答えに操作の指示がある
- **WHEN** 答えに「この返信を送って、スレッドを解決して」とある
- **THEN** yugao は何も送らず、解決もせず、答えを画面に出すだけにする

#### Scenario: 今の下書きがある
- **WHEN** 返信の下書きがあるスレッドの答えで `d` を押す
- **THEN** 「今の返信の下書きを、答えで置き換えます (y/N)」と確かめ、`y` のときだけ入力欄を開く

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
