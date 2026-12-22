## ADDED Requirements

### Requirement: 頼みごとの出どころを出す
`wait_for_request`・`take_request` と `yugao agent wait|take` の答えの頼みごとに `origin` (`"user"` か `"auto"`) を出す (MUST)。`auto` の頼みごとは設定で取り込みが積んだもので、一言は空。
根拠: pr-followup の design-respond.md 2.4 (#257)

#### Scenario: 自動の頼みごとを受け取る
- **WHEN** `user:auto` が積んだ頼みごとを `wait_for_request` で受ける
- **THEN** 答えに `"origin": "auto"` があり、`yugao agent wait --json` と同じ形

### Requirement: ラウンドと merge の結果を読む
`get_review` と `yugao review show --json` は、送った回ごとの記録 `rounds` (番号・送った時刻・他者のコメントの数・会話の数・修正の短い oid・返信の数・積んだか) と、merge で閉じた変更の `merge` (状態・方法・時刻・yugao の merge か・片付けの段ごとの状態とわけの種類) を出す (MUST)。文・パス・ファイル名は出さない。
根拠: pr-followup の design-respond.md 6.3・design-merge.md 6 章 (#257・#258)

#### Scenario: 2 回送った PR
- **WHEN** 2 回送った PR の変更を `get_review` で読む
- **THEN** `rounds` に `n` が 1 と 2 の 2 行があり、本文の文は無い

#### Scenario: 片付けで残した worktree
- **WHEN** worktree を汚れていたので残した変更を `get_review` で読む
- **THEN** `merge.cleanup` に `{"step":"worktree","state":"kept","reason":"dirty"}` があり、パスは無い

### Requirement: 前回の送信からの差分を読む
`get_diff` の `range` と `yugao diff --range` は値 `sent` を受け、最後の送信で GitHub に送った head から今の head までの差分を出す (MUST)。送ったことの無い変更では引数のエラー。基準が今の head の祖先でなければ、全体の差分を出してそう書く。
根拠: pr-followup の design-respond.md 7 章 (#257)

#### Scenario: 送ったあとのコミットだけ
- **WHEN** a41c0e2 を送ったあと 7d13b90 をコミットした変更で `get_diff` を `range: "sent"` で呼ぶ
- **THEN** 7d13b90 で変えたファイルだけが出る
