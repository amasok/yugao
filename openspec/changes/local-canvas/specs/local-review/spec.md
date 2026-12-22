## MODIFIED Requirements

### Requirement: agent に頼みごとをする
yugao は、人が自分の PR では返信案 (`reply`) と指摘を直す (`fix`)、PR の前の自分の変更では `fix` とレビュー (`review`)、他人の PR では `review`、どの変更でも `ask` を、対象のスレッドと 2 KiB までの一言を添えて頼めるようにし、`agent_requests` に積む (MUST)。頼めるのは書き手 `user:*` だけで、1 つの変更に開いた頼みごと (`queued`・`taken`) は 3 つまで。対象は agent に渡したことにする。agent は受け取り (`taken`)、終えたこと (`done`・`failed`・`withdrawn`) と 4 KiB までの申告を書け、理由を添えて `queued` に戻せるが、頼みごとを作れない。結果の文と戻した理由は申告として出す。
根拠: design-agent.md 3・4 章、#242・#243 (agent-watch の design-wait.md・design-ask.md)、#262 (local-canvas の design-ask.md)

#### Scenario: 返信案を頼んで受け取る
- **WHEN** 人が自分の PR で `@r` を選び、未返信のスレッド 2 つと一言を添えて頼み、MCP の agent が `take_request` のあとに `draft_reply` を 2 つ置いて `finish_request` を呼ぶ
- **THEN** ダッシュボードの承認待ちに返信案が 2 つ受け入れ待ちで出て、偽の GitHub には何も届いていない

#### Scenario: agent が頼みごとを作ろうとする
- **WHEN** CLI の `agent:cli` が頼みごとを作る操作を試みる
- **THEN** そのような命令は無く、`agent_requests` に行は増えない

#### Scenario: 戻された頼みごと
- **WHEN** agent が頼みごとを `release`・`note: "prj-b の担当です"` で戻す
- **THEN** 4 承認待ちの頼みごとの行に「戻されました (agent の申告: prj-b の担当です)」と出る

### Requirement: 指摘を直す worktree
yugao は、PR のある変更の `fix` の頼みごとで、自分の PR (head のリポジトリが同じもの) の今の head から、メインの作業ツリーの下の `.worktrees/yugao-fix-<owner>-<name>-<PR>` にブランチ `yugao/fix-<PR>` の worktree を、フックを動かさず、global・system・リポジトリ・worktree の設定のどこかに外のコマンドを動かす設定 (filter・fsmonitor など) があれば作らずに断って作る (MUST)。作ったあとにその worktree で git を動かすとき (書きかけの確かめ) は、毎回その設定を確かめ直し、消すときは worktree の中で git を動かさない。yugao が作った印のない worktree・シンボリックリンクは使わず、消さない。PR の前の変更の `fix` では worktree もブランチも作らない。
根拠: 実装で書く (design-agent.md 5 章、design.md 7.4)

#### Scenario: fork の PR
- **WHEN** head のリポジトリが fork の自分の PR で `@f` を頼む
- **THEN** 「fork の PR は直せません」で断り、worktree を作らない

#### Scenario: 作ったあとに worktree の設定を足す
- **WHEN** agent が worktree の `config.worktree` に `filter.x.clean` を足したあとで、人が受け入れる
- **THEN** yugao はその worktree で git を動かさず、「worktree の設定が変わりました」と出す

#### Scenario: フィルターの設定がある
- **WHEN** リポジトリの設定に `filter.lfs.smudge` がある状態で `@f` を頼む
- **THEN** worktree を作らずに断り、わけを出す

### Requirement: 指摘を直した結果を確かめる
yugao は、worktree を作った `fix` の頼みごとを agent が終えたとき、ブランチの先が頼んだときの head の子孫で、コミットが 20 まで、差分が 200 ファイル・2 MiB までであることを、メインの共通ディレクトリの git のオブジェクトで確かめてから結果にし、合わなければ `failed` にする (MUST)。
根拠: 実装で書く (design-agent.md 5.2)

#### Scenario: 子孫でないコミット
- **WHEN** agent が、頼んだときの head の子孫でないコミットで `finish_request` を呼ぶ
- **THEN** 頼みごとは `failed` になり、そのコミットは送る前の確認に出ない

## ADDED Requirements

### Requirement: PR の前の変更で直すを頼む
yugao は、PR の前の自分の変更の `fix` を、その変更の解決していないローカルのスレッド 1〜50 を対象に積み、worktree を作らず、受け取った agent に変更のブランチの名前を渡す (MUST)。agent は変更のブランチに直接コミットし、コミットは `Yugao-Thread` の行で対象のスレッドに結ぶ。この `fix` を commit を付けて終えることは断り、人が受け入れる結果は作らない。別の変更のスレッド・GitHub のスレッド・解決したスレッドは対象にできない。渡していない下書きのあるスレッドは、人に確かめてから下書きも渡す。
根拠: #262 (カンプ 2)、local-canvas の design-ask.md 4 章

#### Scenario: 未解決のスレッドを直す
- **WHEN** 人が PR の前の変更で `@` の `f` を選んで未解決のスレッド 2 つを頼み、agent が受け取って、それぞれに `Yugao-Thread` の行を書いた 2 つのコミットを変更のブランチに積んで終える
- **THEN** 2 つのスレッドに修正コミットが結ばれ、`.worktrees/` にもブランチにも yugao が作ったものは無く、GitHub には何も届いていない

#### Scenario: commit を付けて終える
- **WHEN** agent が PR の前の `fix` を `commit` を付けて `finish_request` で終えようとする
- **THEN** 断られ、頼みごとは作業中のままで、commit なしで終えられる

#### Scenario: 頼む間に PR が結ばれる
- **WHEN** PR の前の変更で `fix` を積む間に、その変更に PR が結ばれる
- **THEN** 頼みごとは積まれず、変更が変わったことが出る

### Requirement: PR の前の変更でレビューを頼む
yugao は、PR の前の自分の変更に、スレッドを取らない `review` の頼みごとを積めるようにし、agent が見つけたことは agent が立てるローカルのスレッドとして出す (MUST)。PR を出したあとの自分の変更の `review` と、PR の前の変更の `reply` は断る。
根拠: #262 (カンプ 2)、local-canvas の design-ask.md 3 章

#### Scenario: 出す前にレビューを頼む
- **WHEN** 人が PR の前の変更で `@` の `r` を選んで頼み、agent が受け取って `add_comment` で行のスレッドを 1 つ立てて終える
- **THEN** 差分のその行の下に agent の書いたスレッドが未解決で出て、ダッシュボードのその変更の行に `●1` が出て、`…` は出ず、そのスレッドを開くと「未解決 1」に替わる

#### Scenario: PR の前の返信案
- **WHEN** PR の前の変更に `reply` の頼みごとを積もうとする
- **THEN** 「返信案は PR を出したあとに頼めます」で断り、行は増えない
