## MODIFIED Requirements

### Requirement: GitHub への返信の下書き
yugao は、GitHub のスレッドと会話のスレッドに、送っていない返信の下書きを 1 つだけ持たせ、`DraftReply` でなければ作り、あれば本文を置き換える (MUST)。本文は 1〜65,000 バイトにする。エージェントが書くと、`open` のスレッドを `addressed` にし、`picked` と「送るときに解決」を外す。ユーザーが書き直したときは外さない。エージェントが書いた下書きは受け入れ待ちの提案で、人が受け入れる (`accepted_at`) まで送るの選びの初めに入らず、受け入れたあとはエージェントが書き換えられない。ユーザーが書いた下書きは初めから送るに入れる (`picked = 1`)。返信できない (GitHub で返信が許されていない・消えた) スレッド、ローカルのスレッド、エージェントに渡していないスレッド (エージェントが書くとき) には作れない。下書きを送る操作が送れていない (`pending`・`sending`・照合待ち) 間は、直すことも消すこともできない。
根拠: 実装で書く (第 2 段階の design 4.4)

#### Scenario: エージェントが返信を下書きする
- **WHEN** エージェントが、渡された `open` の GitHub のスレッドに `draft_reply` で「直しました」を書く
- **THEN** 返信の下書きができ、スレッドは `addressed` になり、偽の GitHub には何も届かない

#### Scenario: ユーザーが書いた下書きは置き換えない
- **WHEN** ユーザーが TUI で書き直した返信の下書きに、エージェントが `draft_reply` を呼ぶ
- **THEN** 「ユーザーが書いた返信の下書きがあります」で断り、本文は変わらない

#### Scenario: 選んだあとにエージェントが書き換えた
- **WHEN** ユーザーが `a` で送るに入れ `x` で解決も選んだ返信の下書きを、エージェントが `draft_reply` で書き換える
- **THEN** `picked` と「送るときに解決」が両方外れる

#### Scenario: ユーザーが直しても選びは残る
- **WHEN** ユーザーが送るに入れた返信の下書きを、対応の画面の `e` で直して保存する
- **THEN** `picked` は外れない

#### Scenario: 送っている途中
- **WHEN** 返信の操作が照合待ち (`pending` と `verify`) の間に、エージェントがその下書きに `draft_reply` を呼ぶ
- **THEN** 「送っている途中です」で断り、本文は変わらない

#### Scenario: ローカルのスレッドには作れない
- **WHEN** エージェントが `origin = local` のスレッドに `draft_reply` を呼ぶ
- **THEN** 「GitHub のスレッドではありません」で断る

## ADDED Requirements

### Requirement: PR のある変更では書いたものをすべて下書きにする
yugao は、PR のある変更 (`theirs` と、`mine` の `published`) で人が書く行のコメント・スレッドへの返事・レビュー全体のコメント・会話のコメントを、すべて GitHub に送る下書き (`gh_replies`) として持ち、人が書いた下書きを初めから送るに入れる (MUST)。送る前の確認で外して承認した下書きはローカルのメモ (`memo = 1`) として消さずに残し、次の確認で入れ直せるようにする。PR の前の自分の変更のコメントは今のままローカルのコメントにする。自分の PR の差分の新しい行のコメントは、送れないのでローカルのメモとして作る。
根拠: 実装で書く (tui-redesign の design-send.md 1 章)

#### Scenario: 外して承認するとメモになる
- **WHEN** 下書き 3 つのうち 1 つを送る前の確認で外して `y` で承認する
- **THEN** 偽の GitHub には 2 つだけが届き、外した 1 つは store にローカルのメモとして残る

#### Scenario: メモを入れ直す
- **WHEN** 次の送る前の確認で、そのメモを `space` で入れて承認する
- **THEN** そのメモが送られ、メモの印が外れる

### Requirement: agent の提案は人が受け入れるまで送らない
yugao は、agent が置いた行のコメント・スレッドへの返事・レビュー全体のコメントを受け入れ待ちの提案 (`picked = 0`、`accepted_at` なし) として持ち、人 (書き手 `user:*`) が受け入れる・直して受け入れる・捨てるを選べるようにする (MUST)。受け入れても書き手の記録 (agent) は残し、直して受け入れたときは書き手を人にする。捨てた提案は送らず、会話の記録として残す。agent は受け入れ・捨てるを行えず、受け入れた下書きを書き換えられない。
根拠: 実装で書く (design-agent.md 2 章)

#### Scenario: agent が自分の提案を受け入れようとする
- **WHEN** MCP の agent が、自分の置いた提案を受け入れる操作を呼ぼうとする
- **THEN** そのような道具は無く、CLI の `agent:cli` からも受け入れられない

#### Scenario: 受け入れた下書きを agent が書き換える
- **WHEN** 人が受け入れた返信案に、agent が `draft_reply` を呼ぶ
- **THEN** 「受け入れた下書きは書き換えられません」で断り、文は変わらない

### Requirement: agent との会話を store に残す
yugao は、変更ごとの agent との会話を `agent_messages` に持ち、書き手を入り口が決め (人・MCP の agent・CLI の agent・設定のコマンドの答え)、1 つの発言を 1〜65,536 バイト、1 つの変更に 2,000 件までにし、行を指す発言は差分の中の行だけを受け付ける (MUST)。会話は GitHub に送らない。agent が読む会話には、人が渡していない他者の文を含めない。
根拠: 実装で書く (design-agent.md 1 章、design.md 7.3)

#### Scenario: 差分の外の行を指す
- **WHEN** agent が `post_message` で差分の hunk の外の行を指す
- **THEN** 「差分の中の行だけを指せます」で断る

#### Scenario: 相談の答えが残る
- **WHEN** 差分の横の agent の欄で聞き、答えを受け取ってから画面を閉じて開き直す
- **THEN** 問いと答えが agent のタブの会話に残っている

### Requirement: agent に頼みごとをする
yugao は、人が自分の PR では返信案 (`reply`)・指摘を直す (`fix`)、他人の PR では PR 全体のレビュー (`review`) を、対象のスレッドと 2 KiB までの一言を添えて頼めるようにし、`agent_requests` に積む (MUST)。頼めるのは書き手 `user:*` だけで、1 つの変更に開いた頼みごと (`queued`・`taken`) は 3 つまで。対象のスレッドは agent に渡したことにする。agent は頼みごとを受け取り (`taken`)、終えたこと (`done`・`failed`・取り下げた `withdrawn`) と 4 KiB までの申告を書けるが、頼みごとを作れない。結果の文は agent の申告として出す。
根拠: 実装で書く (design-agent.md 3・4 章)

#### Scenario: 返信案を頼んで受け取る
- **WHEN** 人が自分の PR で `@r` を選び、未返信のスレッド 2 つと一言を添えて頼み、MCP の agent が `take_request` のあとに `draft_reply` を 2 つ置いて `finish_request` を呼ぶ
- **THEN** ダッシュボードの承認待ちに返信案が 2 つ受け入れ待ちで出て、偽の GitHub には何も届いていない

#### Scenario: agent が頼みごとを作ろうとする
- **WHEN** CLI の `agent:cli` が頼みごとを作る操作を試みる
- **THEN** そのような命令は無く、`agent_requests` に行は増えない

### Requirement: 指摘を直す worktree
yugao は、`fix` の頼みごとで、自分の PR (head のリポジトリが同じもの) の今の head から、メインの作業ツリーの下の `.worktrees/yugao-fix-<owner>-<name>-<PR>` にブランチ `yugao/fix-<PR>` の worktree を、フックを動かさず、global・system・リポジトリ・worktree の設定のどこかに外のコマンドを動かす設定 (filter・fsmonitor など) があれば作らずに断って作る (MUST)。作ったあとにその worktree で git を動かすとき (書きかけの確かめ) は、毎回その設定を確かめ直し、消すときは worktree の中で git を動かさない。yugao が作った印のない worktree・シンボリックリンクは使わず、消さない。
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
yugao は、`fix` の頼みごとを agent が終えたとき、ブランチの先が頼んだときの head の子孫で、コミットが 20 まで、差分が 200 ファイル・2 MiB までであることを、メインの共通ディレクトリの git のオブジェクトで確かめてから結果にし、合わなければ `failed` にする (MUST)。
根拠: 実装で書く (design-agent.md 5.2)

#### Scenario: 子孫でないコミット
- **WHEN** agent が、頼んだときの head の子孫でないコミットで `finish_request` を呼ぶ
- **THEN** 頼みごとは `failed` になり、そのコミットは送る前の確認に出ない
