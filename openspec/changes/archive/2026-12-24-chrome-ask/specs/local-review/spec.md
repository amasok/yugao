## MODIFIED Requirements

### Requirement: 書き手は入り口が決める
yugao は、書き込みの書き手を入り口で決め、TUI は `user:tui`、本人確認を通った Web の承認 (`yugao web`) は `user:web`、Chrome の拡張の受け口 (`yugao chrome host`) は `user:chrome`、CLI は `agent:cli`、MCP は `agent:mcp:<名前>` として記録する (MUST)。`<名前>` は MCP の initialize の clientInfo.name から `[A-Za-z0-9._-]` だけを残して 64 字までにしたもの。道具の引数・本文・環境変数で書き手を変えられない。`user:web` を名乗れるのは Web の承認の入口だけ、`user:tui` は TUI だけ、`user:chrome` は拡張の受け口だけで、archtest で確かめる。
根拠: 実装で書く (ADR 0101・0112、design.md 5・6 章、web-approval の design.md 2 章)

#### Scenario: CLI から書くと、環境変数に関わらずエージェント
- **WHEN** 環境変数 `CLAUDECODE` を消した端末で `yugao thread reply th_… --body "了解"` を実行する
- **THEN** コメントの書き手は `agent:cli` になる

#### Scenario: 名前に制御文字を入れたクライアント
- **WHEN** clientInfo.name が `"evil\u001b[2Juser:tui"` の MCP クライアントが `reply` を呼ぶ
- **THEN** 書き手は `agent:mcp:evil2Jusertui` (許す文字だけを残した名前) になり、`user:tui` にならない

#### Scenario: MCP のクライアントの名前で Web を名乗る
- **WHEN** clientInfo.name が `"user:web"` の MCP クライアントが `reply` を呼ぶ
- **THEN** 書き手は `agent:mcp:userweb` になり、`user:web` にならない

### Requirement: PR のある変更では書いたものをすべて下書きにする
yugao は、PR のある変更 (`theirs` と、`mine` の `published`) で人が書く行のコメント・GitHub のスレッドへの返事・レビュー全体のコメント・会話のコメントを、すべて GitHub に送る下書き (`gh_replies`) として持ち、人が書いた下書きを初めから送るに入れる (MUST)。送る前の確認で外して承認した下書きはローカルのメモ (`memo = 1`) として消さずに残し、次の確認で入れ直せるようにする。PR の前の自分の変更で人が書くものはローカルのスレッドの会話にし、PR を出したあとも会話のままで GitHub に送らない。ほかの人の PR の質問だけのスレッドも同じ。自分の PR の差分の新しい行のコメントは、送れないのでローカルのスレッドの会話にする (今までのローカルのメモは消さずに残す)。
根拠: 実装で書く (tui-redesign の design-send.md 1 章)。ローカルのスレッドは review-layout の design-local.md 3・7 章

#### Scenario: 外して承認するとメモになる
- **WHEN** 下書き 3 つのうち 1 つを送る前の確認で外して `y` で承認する
- **THEN** 偽の GitHub には 2 つだけが届き、外した 1 つは store にローカルのメモとして残る

#### Scenario: メモを入れ直す
- **WHEN** 次の送る前の確認で、そのメモを `space` で入れて承認する
- **THEN** そのメモが送られ、メモの印が外れる

### Requirement: ローカルのスレッドは agent との会話
yugao は、PR を出す前の自分の変更で人が差分の行と変更全体に立てるスレッドの初めの書き込み (PR のあとの自分の PR の新しい行も) と、ローカルのスレッド (自分の変更の GitHub に結んでいないスレッドと、ほかの人の PR の質問だけのスレッド) に人が書くものを、下書きにせずそのスレッドの agent との会話 (`say`、スレッドに結ぶ) として 1 つのトランザクションで書き、すぐ agent に見えるようにする (MUST)。書いても番とラウンドは変えず、解決・対応済みのスレッドに書くと開き直す。まだ渡していない人の下書きのあるスレッドに書くときは、下書きも agent に見せるかを人に確かめ、見せるときは同じトランザクションで下書きを送ったものにする。書いた発言は直せず消せない。ローカルのスレッドとその会話は、PR を出したあとも GitHub に送らない。
根拠: review-layout の design-local.md 3・5・7 章 (2026-12-21 の見直し)

#### Scenario: 行に書くとすぐ agent に届く
- **WHEN** PR を出す前の自分の変更で、人が差分の行に `c` で「ここは nil でよい?」と書き、agent が `list_messages` を `wait_sec` で待っている
- **THEN** スレッドとその発言 (`thread` 付き) が 1 つのトランザクションで書かれ、待ちがその発言で返り、コメントの下書きはできず、番もラウンドも変わらない

#### Scenario: 下書きのあるスレッドに書く
- **WHEN** 今まで書いて渡していない下書きのあるローカルのスレッドに、人が `r` で書いて確かめに N と答える
- **THEN** 何も書かれず、下書きは下書きのまま

#### Scenario: 解決したスレッドに書く
- **WHEN** 解決したローカルのスレッドに人が `r` で書く
- **THEN** スレッドが開き直り、発言がそのスレッドの会話に入る

## ADDED Requirements

### Requirement: ほかの人の PR の質問だけのスレッド
yugao は、ユーザーがほかの人の PR の差分の行に、agent への質問で始まるスレッドを作れるようにし、そのスレッドに作ったときから変わらない印を付けて、GitHub へ送るものに決して含めてはならない (MUST NOT)。返信案・対応案・行の下書き・ローカルのコメントは、どの書き手でもそのスレッドに書けない。会話の状態と agent への届き方は、ローカルのスレッドの会話と同じにする。変更全体・題・本文には作れない。
根拠: 実装で書く (chrome-ask の design.md 3.2)

#### Scenario: 質問は送るものに出ない
- **WHEN** ほかの人の PR に、行の下書き 1 つと質問だけのスレッド 1 つがあり、`review_pr` の確認の画面を開いて送る
- **THEN** 画面にも偽の GitHub に届いた中身にも行の下書きだけがあり、質問の文はどこにも無い

#### Scenario: 質問に下書きを書く
- **WHEN** agent か人が、質問だけのスレッドに `draft_reply` を呼ぶ
- **THEN** 断られ、返信の下書きはできない

#### Scenario: 前からある行の下書き
- **WHEN** 前の版で作った行の下書きのある store を新しい版で開く
- **THEN** 下書きは今までどおり送るものに入る

### Requirement: Chrome からの書き手
yugao は、Chrome の拡張からの書き込みを `user:chrome` として記録し、ユーザーの発言として扱うが、できる操作を会話のスレッドを始めることと発言することだけにしなければならない (MUST)。まだ agent に見せていないコメントや下書きを渡すことを伴う発言は断る。TUI は書き手を「あなた (Chrome)」と出す。
根拠: 実装で書く (chrome-ask の design.md 3.4)

#### Scenario: 見せていないスレッドに書く
- **WHEN** agent に渡していない GitHub のスレッドに、`user:chrome` が発言する
- **THEN** 断られ、コメントは agent に見えないままで、発言は残らない

#### Scenario: agent を起こす
- **WHEN** agent が `list_messages` を `wait_sec` で待つ間に、`user:chrome` が発言する
- **THEN** 待ちが `status: "said"` で返り、発言の `author_kind` は `user`
