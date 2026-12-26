## MODIFIED Requirements

### Requirement: 待っているエージェントを記録する
待つ呼び出し (`wait_for_request`・`wait_for_review`・`list_messages` の `wait_sec` と同じ CLI) は、書き手・リポジトリ・絞りのレーンと変更・時刻 (待ち始め・期限・終わり) と、分かれば端末の画面を state のフォルダの `agent-watch.json` に残さなければならない (MUST)。store には書かない。同じ書き手・待ち方・絞り・画面は 10 秒に 1 回まで、64 件まで。書けなくても待つ呼び出しの答えは変えず、記録は表示と、端末に貼る・worktree を消すのを控える判断だけに使う。`get_status` の `watchers: true` と `yugao status --watchers` は、その記録を状態 (`watching`・`replying`) つきで読むだけで返し、画面は出さない。
根拠: Issue #244 (agent-watch の design-status.md 10 章、決めること Q6・Q8)、#433

#### Scenario: 待っている間の記録
- **WHEN** `yugao mcp` (クライアントの名前 `claude-code`) の agent が `wait_for_request` を `lane: "prj-a"` で呼んでいる間に、`yugao status --watchers --json` を動かす
- **THEN** `writer: "agent:mcp:claude-code"`・`lane: "prj-a"`・`state: "watching"` の行が出て、store の `data_version` は変わっていない

#### Scenario: 壊れた記録のファイル
- **WHEN** `agent-watch.json` が 1 MiB のファイルか、シンボリックリンクになっている
- **THEN** 見張りは無いものとして読み、待つ呼び出しはふつうに答える
