## ADDED Requirements

### Requirement: merge の承認に片付けを入れて署名する
merge の確認の画面で選んだ片付け (worktree・ローカルのブランチ・`@f` の worktree・base の早送り・GitHub のブランチ) は、`merge_pr` の操作の payload に入れて指紋と署名に含める (MUST)。片付けを行う前に merge の操作の署名を確かめ直し、何を消すかは署名した payload からだけ読む。store の `merge_cleanups` は結果だけを持ち、パスを持たない。
根拠: pr-followup の design-merge.md 3.1 (#258)

#### Scenario: store に書き足しても消す先は増えない
- **WHEN** merge を worktree の片付けなしで承認したあと、store に別の worktree の片付けの行を書き足してから送る
- **THEN** merge のあとに worktree は 1 つも消えない

#### Scenario: 選びを変えると指紋が変わる
- **WHEN** 同じ head と方法で、worktree の片付けを入れた承認と外した承認の指紋を比べる
- **THEN** 指紋が違う

### Requirement: 片付けは merge を確かめてから、消してよいものだけを消す
片付けは merge の操作が `done` になったあとに、TUI か Web のプロセスで行い、MCP と CLI のプロセスでは行わない (MUST)。worktree は、リンクした worktree で・シンボリックリンクでなく・登録の置き場所の下で・payload のパスと同じで・HEAD が payload のブランチで merge した head と同じで・変更と未追跡のファイルが無く・(承認で入れていなければ) 無視されたファイルも無く・lock されておらず・この変更の頼みごとが作業中でなく・2 分以内の見張りの記録が無く・リポジトリの中にコマンドを動かす設定が無いときだけ、フックなしの `git worktree remove` (force なし) で消す。ローカルのブランチは merge した head にあるときだけ条件付きで消す。外れたら消さずに段を `kept` にしてわけの種類を書き、merge は戻さない。merge が失敗・保留したら何も消さない。
根拠: pr-followup の design-merge.md 3.2〜3.7 (#258)

#### Scenario: 未コミットの変更がある worktree
- **WHEN** worktree に未コミットの変更がある状態で、片付けを入れた merge を送る
- **THEN** merge はでき、worktree とローカルのブランチは残り、`merge_cleanups` の worktree の行は `kept`・`dirty`

#### Scenario: merge に失敗したら何も消さない
- **WHEN** GitHub が merge を断る
- **THEN** worktree・ブランチは残り、`merge_cleanups` に行は無い

#### Scenario: シンボリックリンクの worktree
- **WHEN** payload の worktree のパスが、消す直前にほかのフォルダを指すシンボリックリンクに替わっている
- **THEN** 何も消さず、`outside` で残す

#### Scenario: 止まったあとのやり直しは人のプロセスだけ
- **WHEN** `pending` の片付けが残った store を、MCP の道具と TUI で順に開く
- **THEN** MCP では何も消さず、TUI で開いたときに確かめ直して消す

### Requirement: merge のあとに GitHub のブランチを消す
片付けで GitHub のブランチを選んだとき、merge の承認の 2 つ目の操作 `delete_branch` を、merge の操作が `done` になってから送る (MUST)。PR の head が同じリポジトリで、ブランチが base とリポジトリの既定のブランチでなく、今の oid が merge した head と同じで、そのブランチを base にする開いた PR が無いときだけ消す。もう無ければ `done`、ほかは消さずにわけを書き、merge は戻さない。リポジトリの `deleteBranchOnMerge` が真なら操作を積まない。
根拠: pr-followup の design-merge.md 4 章 (#258)

#### Scenario: ほかの PR の base になっているブランチ
- **WHEN** merge したブランチを base にする開いた PR がある
- **THEN** ブランチは消えず、`gh_branch` の行は `kept`・`other_pr_base`

#### Scenario: merge のあとに push されたブランチ
- **WHEN** merge のあと、消す前にそのブランチへ別のコミットが push されている
- **THEN** ブランチは消えず、`moved` で残る
