## ADDED Requirements

### Requirement: 状態の出力で PR 予定を読む
`yugao status` は `--planned` を付けたときだけ、横断の画面と同じ読み方で PR 予定を `planned` のキーに足し、付けないときは今のまま (MUST)。範囲は今の `status` と同じで、フォルダではそのフォルダの `worktrees` で登録したリポジトリすべてを横断の画面と同じ並びと上限で読み、リポジトリの中では共通ディレクトリで照らし合わせた登録のフォルダの `worktrees` を使う (worktree の中でも元のリポジトリ)。登録・`worktrees` が無いときは `state` を `unavailable` にして worktree を探さない。何も書かず、GitHub に問い合わせない。`worktree` は相対パスだけを出す。
根拠: 実装で書く (cross-planned の design.md 5 章)

#### Scenario: PR 予定を読む
- **WHEN** `worktrees = ".worktrees"` を設定したフォルダで、変更の無い worktree `add-cache` のある `api` の中で `yugao status --json --planned` を動かす
- **THEN** `planned.state` が `ok` で、`planned.rows` に `{"repo":"api","branch":"add-cache","worktree":".worktrees/add-cache"}` が出て、偽の GitHub には何も届かない

#### Scenario: 付けないときは今のまま
- **WHEN** 同じリポジトリで `yugao status --json` を動かす
- **THEN** 出力に `planned` のキーが無く、worktree の中のファイルは開かれない

#### Scenario: 設定が無い
- **WHEN** `worktrees` の無いフォルダに登録したリポジトリで `yugao status --json --planned` を動かす
- **THEN** `planned.state` が `unavailable` で `rows` が空、終了コードは 0

#### Scenario: フォルダで読む
- **WHEN** `worktrees = ".worktrees"` で `api`・`web` を登録したリポジトリでないフォルダで `yugao status --json --planned` を動かす
- **THEN** `mode` が `folder` で、`planned.rows` に `api` と `web` の PR 予定が登録の順に出る
