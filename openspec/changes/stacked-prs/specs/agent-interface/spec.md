## ADDED Requirements

### Requirement: CLI と MCP が重なりを TUI と同じ形で返す
CLI (`--json`) と MCP は、重なりに入っている変更について、位置・段の一覧・「次にすること」・base が変わったこと・積み直しが要ることを、TUI と同じ型で返す (MUST)。重なりに入っていない変更では欄を出さず、今の JSON を変えない (MUST)。文字列は termsafe を通す (MUST)。
根拠: stacked-prs の design.md 3.2・3.3

#### Scenario: 状態を読む
- **WHEN** agent が 3 枚の重なりの 2 枚目の状態を読む
- **THEN** 結果に位置 2・枚数 3・3 つの段・「次」の種類が入っている

#### Scenario: 重なりの無い変更
- **WHEN** agent が重なりに入っていない変更の状態を読む
- **THEN** 結果に重なりの欄は無い

### Requirement: 始めるときに base の候補を返す
`review start` と `start_review` は、`base` を渡さなければ今までどおり既定のブランチで始め、結果に、head の履歴の途中にあるブランチを base の候補として近い順に返す (MUST)。PR を出す前の変更は base を変えられ、PR を出したあとは変えられない (MUST)。
根拠: stacked-prs の design-local.md 2 章

#### Scenario: もっと近い候補がある
- **WHEN** 別の変更のブランチの上に積んだブランチを、`base` を渡さずに始める
- **THEN** 既定のブランチで始まり、結果の候補に下のブランチが入っている

#### Scenario: PR を出したあとは変えられない
- **WHEN** PR を出した変更の base を変えようとする
- **THEN** 断られる
