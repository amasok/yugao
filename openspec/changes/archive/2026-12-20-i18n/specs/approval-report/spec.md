## MODIFIED Requirements

### Requirement: 承認の中身を読むだけのコマンドと道具
yugao は `yugao approval show [<change>] [--json]` と MCP の道具 `get_approval` (引数 `change`) を持ち、起動したリポジトリの変更 1 つについて、TUI が今開ける確認の画面ごとの送る操作の一覧・題と本文・返信とレビューの本文・宛先 (リポジトリ・PR)・push 先と head・base・コミット・push のときに動くもの・注意と、記録された最後の承認の操作の状態と指紋を出す (MUST)。CLI の `--json` と MCP は同じ型を返す。書き手を持たず、どの入り口から呼んでも、同じ store・git・設定・表示の言語からは同じ結果 (`read_at` を除く) になる。
根拠: 実装で書く (design.md 1・3 章、design-output.md 1 章)。言語は Issue #46 (i18n の design.md 4.3、design-github.md 2 章)

#### Scenario: PR を出す前の中身
- **WHEN** ユーザーの番の `open` の変更 `feat/login` で `yugao approval show feat/login --json` を動かす
- **THEN** `screens[0].kind` が `publish_pr`、`opens` が真で、`sends` に `push_branch` と、変更の題と本文を持つ `create_pr` が出て、`push.head_oid` が `refs/heads/feat/login` の oid になる

#### Scenario: CLI と MCP で同じ
- **WHEN** 同じ変更について、同じ表示の言語で、MCP の `get_approval` と `yugao approval show --json` を呼ぶ
- **THEN** 2 つの出力は `read_at` のほかは同じキーと同じ値を持つ

#### Scenario: 開けない画面
- **WHEN** エージェントの番の変更で `yugao approval show --json` を動かす
- **THEN** `screens[0].opens` が偽で、`why_not` が同じ言語の TUI と同じ文の配列になり、`sends` は出ない

#### Scenario: 言語の違う 2 つのプロセス
- **WHEN** 同じ変更について、日本語と英語で `yugao approval show --json` を動かす
- **THEN** 2 つの出力は、人向けの文の項目と送る本文の案の見出しと `read_at` のほかは、同じキーと同じ値を持ち、`recorded` の指紋は同じ
