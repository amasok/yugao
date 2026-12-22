## ADDED Requirements

### Requirement: merge で閉じた変更の出来事
変更が merge で閉じたとき (yugao の merge の承認で送れたときと、取り込みで yugao の外の merge を知ったとき)、store に `kind = 'merged'` の出来事を 1 行書く (MUST)。行には変更の id と時刻と、yugao の merge なら `approval = 'merge_pr'` を持ち、片付けの結果・手元のパス・PR の題は持たない。`yugao events` と `list_events` は今の行と同じ形で出す。
根拠: pr-followup の design-merge.md 6 章 (#258)

#### Scenario: yugao の merge
- **WHEN** merge の承認を送り、GitHub で merge できた
- **THEN** `kind: "merged"`・`approval: "merge_pr"` の行が 1 つ出て、パスの欄は無い

#### Scenario: 外の merge
- **WHEN** ブラウザで merge された PR を取り込む
- **THEN** 変更が閉じ、`kind: "merged"` の行が `approval` なしで 1 つ出る

#### Scenario: 作り直しで行とカーソルが残る
- **WHEN** 今の最後の版の store (出来事が 5 行) をこの変更の版に上げる
- **THEN** 5 行の seq と中身が変わらず、上げる前のカーソルで続きが読める
