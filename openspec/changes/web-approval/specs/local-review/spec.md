## MODIFIED Requirements

### Requirement: 書き手は入り口が決める
yugao は、書き込みの書き手を入り口で決め、TUI は `user:tui`、本人確認を通った Web の承認 (`yugao web`) は `user:web`、CLI は `agent:cli`、MCP は `agent:mcp:<名前>` として記録する (MUST)。`<名前>` は MCP の initialize の clientInfo.name から `[A-Za-z0-9._-]` だけを残して 64 字までにしたもの。道具の引数・本文・環境変数で書き手を変えられない。`user:web` を名乗れるのは Web の承認の入口だけ、`user:tui` は TUI だけで、archtest で確かめる。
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

### Requirement: 書き手ごとにできる操作
yugao は、エージェントに渡す・取り戻す・解決・開き直す・変更を閉じる・承認・PR を結ぶ・PR から始める・早送り・返信の下書きを送るものに選ぶ・送るときに解決を選ぶ・渡さないを選ぶ を `user:tui` にだけ許し (承認は `user:web` にも)、レビューを頼む・対応済みにするをエージェントにだけ許す (MUST)。取り込みは `user:tui` と `agent:mcp:*` に許し、`agent:cli` には許さない。GitHub で merge された PR を写して閉じるのは書き手に関わらず行う (記録の書き手は `github`)。返信の下書きはどちらも書けるが、エージェントはユーザーが書いた返信の下書きを置き換えられない。許さない書き手から呼ばれたら、何も変えずに断る。
根拠: 実装で書く (ADR 0101 の表、ADR 0108 の表、ADR 0112 の表、第 1 段階の design 10 章と第 2 段階の design 10 章の書き手のテスト、web-approval の design.md 2 章)

#### Scenario: エージェントが解決しようとする
- **WHEN** CLI のユースケースの口から、書き手 `agent:cli` で `Resolve` を呼ぶ
- **THEN** 「この操作はユーザーだけができます」で断り、スレッドの状態は変わらない

#### Scenario: エージェントが送るものを選ぼうとする
- **WHEN** 書き手 `agent:mcp:claude-code` で `PickReply` を呼ぶ
- **THEN** 「この操作はユーザーだけができます」で断り、`picked` は変わらない

## ADDED Requirements

### Requirement: Web の書き手にできるのは承認だけ
yugao は、書き手 `user:web` に承認の 4 つ (PR を出す・返信を送る・merge・ほかの人の PR のレビュー) を本人確認の証を受け取る承認の口 (`ApproveVerified`) からだけ許し、ほかに許すのは確認の画面を作るときの読み直しと送る前の取り込み (承認の用意) だけにする (MUST)。本人確認の証を受け取らない承認の口は `user:web` を断り、本人確認の証を受け取る口は `user:web` 以外を断る。
根拠: 実装で書く (ADR 0112、web-approval の design.md 2 章)

#### Scenario: Web の書き手が承認のほかをする
- **WHEN** 書き手 `user:web` で `Resolve` か `HandOff` を呼ぶ
- **THEN** 断り、スレッドと番は変わらない

#### Scenario: 本人確認の証なしに Web の書き手で承認する
- **WHEN** 書き手 `user:web` で、本人確認の証を受け取らない `Approve` を呼ぶ
- **THEN** 断り、送り出しの行は増えない
