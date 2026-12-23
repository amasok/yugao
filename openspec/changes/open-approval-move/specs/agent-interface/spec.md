## MODIFIED Requirements

### Requirement: TUI に開く先を届ける道具
MCP の `open_in_tui` は、動いている `yugao tui` に開く先 (`target` の `<owner/name>:<change>` か `<owner/name>#<番号>`、または `approvals: true` の 4 承認待ち) を届けるだけにする (MUST)。選び方は `yugao tui open` と同じで、`lane` はそのレーンの TUI だけに渡す (起動のレーンは選び方に使わない)。`target` がサーバーの扱ってよいリポジトリの外なら、どの TUI にもつながずに断る。届いた TUI は表示を移さず、人が `ctrl+o` で移る。答えは `yugao tui open --json` と同じ形で、`held_reason` だけは出さない。承認・書き込み・送り出しをしない (`web: true` は別の要件)。
根拠: Issue #217 (tui-open の design.md 6 章)・#221 (approval-lane の design-ui.md 2.2)・#240・#305

#### Scenario: 名前の TUI に届ける
- **WHEN** `prj-security` の TUI がダッシュボードを見ているときに、エージェントが `open_in_tui` を `lane: "prj-security"`・`target: "acme/api:add-limiter"` で呼ぶ
- **THEN** TUI の表示は移らず、下の行の右に印が出て、結果は `delivered: true`・`state: "held"`・`chosen_by: "lane"`

#### Scenario: 名前の TUI が無い
- **WHEN** レーンの無い TUI だけが動いているときに、`open_in_tui` を `lane: "prj-security"` で呼ぶ
- **THEN** どの TUI にも届けず、結果は `delivered: false`・`reason: "not_running"`

#### Scenario: 扱ってよいリポジトリの外
- **WHEN** `acme/api` の中で起動した MCP サーバー (`[mcp]` なし) で、`open_in_tui` を `target: "acme/web#42"` で呼ぶ
- **THEN** どのソケットにもつながず、結果は `delivered: false`・`reason: "refused"`

#### Scenario: 承認まで届かない
- **WHEN** エージェントが `approval: true` で `open_in_tui` を呼び、人は `ctrl+o` を押さない
- **THEN** 確認の画面は開かず、store に承認も送り出しも書かれない

#### Scenario: 承認待ちを起動のレーンで
- **WHEN** `yugao mcp --lane prj-a` の MCP で `open_in_tui` を `approvals: true` で呼び、人が `ctrl+o` を押す
- **THEN** TUI は 4 承認待ちを `lane:prj-a` で絞って開く

#### Scenario: 範囲の外の TUI の答え
- **WHEN** `acme/api` の中で起動した MCP サーバー (`[mcp]` なし) で `open_in_tui` を `approvals: true` で呼び、選ばれた TUI が `acme/web` の中で起動したものだった
- **THEN** 答えは `delivered`・`state`・`pid`・`lane` (と届かなかったわけ) だけで、`scope`・`tui`・`chosen_by`・`candidates` を載せない

#### Scenario: 覚えるだけになったわけは出ない
- **WHEN** 人が返信を書いている TUI に、エージェントが `open_in_tui` で開く先を届ける
- **THEN** 答えは `state: "held"` で、`held_reason` は無い

### Requirement: MCP と CLI の出力の形をそろえる
yugao は、CLI の `--json` の出力を、同じ操作の MCP の道具の出力と同じ JSON の型にする (MUST)。例外は `yugao tui open --json` の `held_reason` で、`open_in_tui` は出さない。道具の `change` (CLI の `<change>`) には、変更の id か、ブランチの名前 (その head の開いた・`published` の変更) を渡せる。省いたときは、起動したディレクトリのリポジトリの、今のブランチの開いた・`published` の変更を使い、なければ「このブランチのレビューがありません」で断る。
根拠: 実装で書く (第 1 段階の design 5・6 章、第 2 段階の design 4.6)、Issue #305

#### Scenario: 同じスレッドを 2 つの入り口で読む
- **WHEN** 同じ変更について、MCP の `list_threads` と `yugao thread list --json` を呼ぶ
- **THEN** 2 つの出力の `threads` は同じキーと同じ値を持つ

#### Scenario: ルートで起動した新しいセッション
- **WHEN** main のディレクトリで起動した MCP サーバーで、`change: "feat/x"` を付けて `wait_for_review` を呼ぶ
- **THEN** `feat/x` の `published` の変更を待つ
