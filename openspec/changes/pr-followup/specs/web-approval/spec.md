## ADDED Requirements

### Requirement: Web の merge の承認で片付けを選ぶ
`yugao web` の merge の承認の画面は、TUI の `M` と同じ片付けの段 (GitHub のブランチ・base の早送り・worktree・ローカルのブランチ・`@f` の worktree) を出し、選びは画面の `rev` に結んだサーバーのメモリの選びとして持ち、承認したときに merge の操作の payload に入れて署名する (MUST)。片付けは送った web のプロセスが TUI と同じ確かめで行う。
根拠: pr-followup の design-merge.md 2 章・tasks 5.4 (#258)

#### Scenario: 選びを変えると challenge を捨てる
- **WHEN** Web の merge の承認の画面で worktree の片付けを外してから、前の challenge で承認する
- **THEN** 承認は断られ、merge の操作は積まれない
