## MODIFIED Requirements

### Requirement: GitHub に書くのは承認した送り出しだけ
yugao は、GitHub への書き込み (push・PR の作成・スレッドへの返信・PR へのコメント・スレッドの解決・レビューの再依頼・merge) を送り出しの操作としてだけ行い、送り出しに操作を積むのは人の入口での承認だけにする (MUST)。人の入口は、TUI の確認の画面 (書き手 `user:tui`) と、設定で有効にして本人確認を通った Web の承認 (書き手 `user:web`、spec `web-approval`) の 2 つ。どちらの承認にも承認の鍵の署名を付け、送る前に同じく確かめる。GitHub の書き込みの関数と `git push` を呼ぶのは送り出しの送る部品だけで、archtest で確かめる。
根拠: 実装で書く (ADR 0100・0109・0112、第 1 段階の design 7・9 章、第 2 段階の design 6 章、web-approval の design.md 4 章)

#### Scenario: 承認なしでは何も届かない
- **WHEN** エージェントが CLI と MCP のすべての道具を呼び、ユーザーは確認の画面を開かない
- **THEN** 偽の GitHub に mutation が届かず、push の先の bare リポジトリにブランチができない

#### Scenario: 返信の下書きは承認まで届かない
- **WHEN** エージェントが `draft_reply` で返信を下書きし、ユーザーが対応の画面で `a` を押すが、返信を送る確認の画面で承認しない
- **THEN** 偽の GitHub に `addPullRequestReviewThreadReply` は届かない

#### Scenario: Web の承認を書き足しても送らない
- **WHEN** TUI と `yugao web` を通さずに、store の outbox に `approved_by = user:web` の操作の行を `pending` で書き足し、TUI を起動する
- **THEN** 承認の鍵の署名が合わないので送らず、操作は `held` になる
